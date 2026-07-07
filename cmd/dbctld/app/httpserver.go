package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/tlsutil"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/team"
)

// runHTTPServer is the HTTP SERVER component wiring.
// It starts: PostgreSQL, auth, credentials, audit, job manager, and HTTP API server.
// It does NOT start the scheduler or analyzer — those run as separate processes.
func runHTTPServer(ctx context.Context, cfg *config.Config, log *logger.Logger) error {
	if cfg.Server.APIKey == "" {
		return fmt.Errorf("server.api_key is required and must be non-empty; " +
			"set it in config.yaml or via DBCTL_SERVER_API_KEY")
	}

	log.Info().
		Str("listen", cfg.Server.Listen).
		Bool("vault", cfg.Vault.Enabled).
		Str("cred_backend", cfg.Credentials.Backend).
		Msg("httpserver starting")

	dbCfg := cfg.Database.ToStoreConfig()
	dsn, err := dbCfg.DSN()
	if err != nil {
		return fmt.Errorf("building PostgreSQL DSN: %w", err)
	}
	log.Info().Str("host", cfg.Database.Host).Int("port", cfg.Database.Port).Str("db", cfg.Database.Name).Msg("connecting to PostgreSQL")

	pool, err := store.NewPool(ctx, dsn, dbCfg.MaxConns, dbCfg.MinConns)
	if err != nil {
		return fmt.Errorf("PostgreSQL: %w", err)
	}
	defer pool.Close()
	log.Info().Msg("PostgreSQL connected")

	log.Info().Msg("running schema migrations…")
	if err := store.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("schema migration: %w", err)
	}
	log.Info().Msg("schema migrations complete")

	tsRes, err := store.MigrateTimescale(ctx, pool, cfg.Collector.RetentionDays)
	if err != nil {
		return fmt.Errorf("timescaledb migration: %w", err)
	}
	if tsRes.Enabled {
		log.Info().Int("warnings", len(tsRes.Warnings)).Msg("TimescaleDB hypertables ready")
	} else {
		log.Info().Msg("timescaledb extension not available — using flat tables")
	}

	var vc *vaultpkg.Client
	if cfg.Vault.Enabled && cfg.Vault.HasCredentials() {
		log.Info().Str("address", cfg.Vault.Address).Msg("connecting to Vault")
		vc, err = vaultpkg.NewClient(cfg.Vault.ToVaultConfig())
		if err != nil {
			log.Warn().Err(err).Msg("Vault auth failed — vault_db_engine clusters unavailable")
			err = nil
		} else {
			log.Info().Msg("Vault authenticated")
		}
	} else if cfg.Vault.Enabled {
		log.Info().Msg("vault.enabled=true but no credentials in env — skipping Vault connection (set VAULT_ROLE_ID+VAULT_SECRET_ID or VAULT_TOKEN to enable)")
	}

	repo := store.NewClusterRepo(pool)
	credProvider, err := credentials.New(credentials.Config{
		Backend:          cfg.Credentials.Backend,
		EncryptionKey:    cfg.Credentials.EncryptionKey,
		EncryptionKeyEnv: cfg.Credentials.EncryptionKeyEnv,
	}, repo, vc)
	if err != nil {
		return fmt.Errorf("credential provider: %w", err)
	}

	clientOpts := buildMySQLClientOptions(cfg)
	var factory *mysqlclient.NodeClientFactory
	if cfg.Credentials.Backend == "vault_db_engine" {
		factory = mysqlclient.NewNodeClientFactory(clientOpts)
		log.Info().Msg("MySQL client: per-request connections (vault dynamic creds)")
	} else {
		factory = mysqlclient.NewCachingNodeClientFactory(clientOpts)
		defer factory.Close()
		log.Info().Int("max_open_conns", clientOpts.MaxOpenConns).Msg("MySQL client: pooled connections (cached)")
	}

	if cfg.Server.TLSEnabled && (cfg.Server.TLSCertFile == "" || cfg.Server.TLSKeyFile == "") {
		autoCertDir := cfg.Server.TLSAutoCertDir
		if autoCertDir == "" {
			autoCertDir = "./tls"
		}
		certFile, keyFile, isNew, tlsErr := tlsutil.EnsureSelfSigned(autoCertDir)
		if tlsErr != nil {
			return fmt.Errorf("TLS auto-cert: %w", tlsErr)
		}
		if isNew {
			log.Warn().Str("cert", certFile).Str("key", keyFile).Msg("generated self-signed TLS certificate")
		}
		cfg.Server.TLSCertFile = certFile
		cfg.Server.TLSKeyFile = keyFile
	}

	srvCfg := api.DefaultServerConfig()
	srvCfg.ListenAddr = cfg.Server.Listen
	srvCfg.APIKey = cfg.Server.APIKey
	srvCfg.APIKeyRole = cfg.Server.APIKeyRole
	srvCfg.APIKeyClusters = cfg.Server.APIKeyClusters
	if cfg.Server.APIKeyRole == "" || cfg.Server.APIKeyRole == "admin" {
		log.Warn().Msg("server.api_key_role is admin — the X-API-Key grants full cluster control; " +
			"scope it down (e.g. api_key_role: viewer) if the key is only used for read/monitoring")
	}
	srvCfg.TLSCertFile = cfg.Server.TLSCertFile
	srvCfg.TLSKeyFile = cfg.Server.TLSKeyFile
	srvCfg.AllowedOrigins = cfg.Server.AllowedOrigins
	srvCfg.RateLimitRPS = cfg.Server.RateLimitRPS
	srvCfg.RateLimitBurst = cfg.Server.RateLimitBurst
	srvCfg.WriteMode = cfg.Server.WriteMode
	srvCfg.Features = api.FeatureFlags{
		Observability: cfg.Observability.Enabled,
		Alerting:      cfg.Alerting.Enabled,
		Incidents:     cfg.Incidents.Enabled,
		Proxy:         cfg.Proxy.Enabled,
		Backups:       cfg.Backups.Enabled,
		NodeLifecycle: cfg.NodeLifecycle.Enabled,
		Agent:         cfg.Agent.Enabled,
		Governance:    cfg.Governance.Enabled,
	}

	cipher := loadCipher(cfg.Credentials.EncryptionKey, cfg.Credentials.EncryptionKeyEnv, log)

	jwtSecret, ephemeral := resolveJWTSecret(cfg.Server.JWTSecret)
	if ephemeral {
		log.Warn().Msg("server.jwt_secret not set — generated an ephemeral signing key; sessions will not survive a restart")
	}
	// Session idle timeout (refresh-token TTL). Validated in config; parse here
	// and fall back to the default on any empty/bad value.
	sessionIdleTTL, perr := time.ParseDuration(cfg.Server.SessionIdleTimeout)
	if perr != nil || sessionIdleTTL <= 0 {
		sessionIdleTTL = auth.DefaultRefreshTokenTTL
	}
	authSvc := auth.NewService(auth.NewStore(pool.Pool), jwtSecret, sessionIdleTTL)

	var oidcProvider *auth.OIDCProvider
	if cfg.OIDC.Enabled {
		oidcProvider = auth.NewOIDCProvider(auth.OIDCConfig{
			Enabled:         true,
			Issuer:          cfg.OIDC.Issuer,
			ClientID:        cfg.OIDC.ClientID,
			ClientSecret:    cfg.OIDC.ClientSecret,
			ClientSecretEnv: cfg.OIDC.ClientSecretEnv,
			RedirectURI:     cfg.OIDC.RedirectURI,
			Scopes:          cfg.OIDC.Scopes,
			RoleMappings:    cfg.OIDC.RoleMappings,
			DefaultRole:     cfg.OIDC.DefaultRole,
			AutoProvision:   cfg.OIDC.AutoProvision,
		})
		if err := oidcProvider.Initialize(ctx); err != nil {
			log.Warn().Err(err).Str("issuer", cfg.OIDC.Issuer).Msg("OIDC provider init failed — SSO login disabled")
			oidcProvider = nil // degrade gracefully; local login still works
		} else {
			log.Info().Str("issuer", cfg.OIDC.Issuer).Msg("OIDC provider ready")
		}
	}

	bootstrapUser := cfg.Server.BootstrapAdminUsername
	if bootstrapUser == "" {
		bootstrapUser = "admin"
	}
	initialPwd, err := authSvc.BootstrapAdmin(ctx, bootstrapUser)
	if err != nil {
		return fmt.Errorf("bootstrapping initial admin: %w", err)
	}
	if initialPwd != "" {
		log.Warn().Str("username", bootstrapUser).Str("password", initialPwd).
			Msg("════ INITIAL ADMIN CREATED ════ log in with this one-time password, then change it immediately")
	}

	auditLogger := audit.NewLogger(10000, pool.Pool, log)
	if cfg.Audit.RetentionDays > 0 {
		go func() {
			ticker := time.NewTicker(24 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := auditLogger.Cleanup(cfg.Audit.RetentionDays); err != nil {
						log.Warn().Err(err).Msg("audit retention cleanup failed")
					}
				}
			}
		}()
	}

	teamSvc := team.NewService(team.NewStore(pool.Pool))

	// Smart Performance Advisor (phase 2). Optional: when ai.enabled is false (or
	// the client fails to build) aiAdvisor stays nil and the AI routes are not
	// mounted — the rest of the server is unaffected.
	aiAdvisor := buildAIAdvisor(cfg, repo, log)
	alertEngine := alerting.NewEngine(repo, cipher, alerting.SMTPConfig{
		Host:            cfg.Alerting.SMTPHost,
		Port:            cfg.Alerting.SMTPPort,
		Username:        cfg.Alerting.SMTPUsername,
		UsernameEnv:     cfg.Alerting.SMTPUsernameEnv,
		PasswordEnv:     cfg.Alerting.SMTPPasswordEnv,
		From:            cfg.Alerting.SMTPFrom,
		TLSSkipVerify:   cfg.Alerting.SMTPTLSSkipVerify,
		DeliveryTimeout: 10 * time.Second,
	}, log)

	deps := &api.Dependencies{
		Repo:              repo,
		Pool:              pool,
		Factory:           factory,
		Creds:             credProvider,
		Vault:             vc,
		Jobs:              jobs.NewManagerWithStore(jobs.NewStorePersister(store.NewJobStore(pool), log)),
		Log:               log,
		AuditLog:          auditLogger,
		AuditConfig:       cfg.Audit,
		Executor:          query.NewExecutor(),
		Cipher:            cipher,
		Auth:              authSvc,
		OIDC:              oidcProvider,
		OIDCAutoProvision: cfg.OIDC.AutoProvision,
		// Task control is store-backed so it works even though the scheduler runs
		// as a separate process: list/edit hit the shared task table the scheduler
		// re-reads each loop, and "run now" records a trigger the scheduler claims.
		Tasks:  scheduler.NewStoreController(repo),
		Teams:  teamSvc,
		AI:     aiAdvisor,
		Alerts: alertEngine,
	}

	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				n := deps.Jobs.SweepStaleJobs(30*time.Minute, 2*time.Hour)
				if n > 0 {
					log.Info().Int("swept", n).Msg("stale-job sweeper: marked orphaned jobs as failed")
				}
			}
		}
	}()

	if cfg.Server.PprofEnabled {
		pprofAddr := cfg.Server.PprofListen
		if pprofAddr == "" {
			pprofAddr = "127.0.0.1:6060"
		}
		pprofSrv := &http.Server{Addr: pprofAddr, Handler: http.DefaultServeMux, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			log.Warn().Str("addr", pprofAddr).Msg("pprof enabled")
			_ = pprofSrv.ListenAndServe()
		}()
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = pprofSrv.Shutdown(shutdownCtx)
		}()
	}

	log.Info().Msg("building HTTP server…")
	srv := api.New(srvCfg, deps)

	scheme := "http"
	if cfg.Server.TLSCertFile != "" && cfg.Server.TLSKeyFile != "" {
		scheme = "https"
	}
	log.Info().
		Str("ui", scheme+"://"+cfg.Server.Listen).
		Str("api", scheme+"://"+cfg.Server.Listen+"/api/v1").
		Msg("httpserver ready")

	return srv.Start(ctx)
}
