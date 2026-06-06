package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	_ "net/http/pprof" // registers /debug/pprof handlers on DefaultServeMux
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/tlsutil"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:   "dbctld",
	Short: "MySQL cluster management daemon — REST API + web control panel",
	Long: `dbctld connects to its PostgreSQL config database and serves a REST API + web UI.

All cluster topology and credential metadata is stored in PostgreSQL.
Passwords are either AES-256-GCM encrypted in PostgreSQL (store backend)
or issued dynamically by the Vault Database Secret Engine (vault_db_engine backend).

Quick start (store backend, dev):
  cp config/config.example.yaml config.yaml
  export DBCTL_DB_USER=dbctld
  export DBCTL_DB_PASSWORD=devpassword
  export DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"
  docker-compose up -d postgres
  dbctld --config config.yaml

Quick start (vault_db_engine backend, production):
  export VAULT_TOKEN=hvs.xxxxx   # or use VAULT_ROLE_ID + VAULT_SECRET_ID
  # Set vault.enabled: true in config.yaml
  dbctld --config config.yaml`,
	RunE: run,
}

func init() {
	rootCmd.Flags().StringVar(&cfgFile, "config", "",
		"config.yaml path (default: ./config.yaml, ~/.dbctl/config.yaml, /etc/dbctl/config.yaml)")
}

// Execute is the entry point called from main.
func Execute() error {
	return rootCmd.Execute()
}

func run(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	// Fail closed: an empty API key previously skipped auth middleware entirely,
	// leaving every endpoint public (OWASP A07). Require an explicit key.
	if cfg.Server.APIKey == "" {
		return fmt.Errorf("server.api_key is required and must be non-empty; " +
			"set it in config.yaml or via DBCTL_SERVER_API_KEY (generate one with: openssl rand -base64 32)")
	}

	log, err := logger.New(cfg.Log.Level, cfg.Log.Format, cfg.Log.File)
	if err != nil {
		return fmt.Errorf("logger: %w", err)
	}

	log.Info().
		Str("listen", cfg.Server.Listen).
		Bool("vault", cfg.Vault.Enabled).
		Str("cred_backend", cfg.Credentials.Backend).
		Msg("dbctld starting")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// Connect to PostgreSQL config store.
	dbCfg := cfg.Database.ToStoreConfig()
	dsn, err := dbCfg.DSN()
	if err != nil {
		return fmt.Errorf("building PostgreSQL DSN: %w", err)
	}
	log.Info().
		Str("host", cfg.Database.Host).
		Int("port", cfg.Database.Port).
		Str("db", cfg.Database.Name).
		Msg("connecting to PostgreSQL")

	pool, err := store.NewPool(ctx, dsn, dbCfg.MaxConns, dbCfg.MinConns)
	if err != nil {
		return fmt.Errorf("PostgreSQL: %w", err)
	}
	defer pool.Close()
	log.Info().Msg("PostgreSQL connected")

	// Run schema migrations (idempotent).
	log.Info().Msg("running schema migrations…")
	if err := store.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("schema migration: %w", err)
	}
	log.Info().Msg("schema migrations complete")

	// Promote time-series tables to TimescaleDB hypertables when the extension is
	// available; on plain PostgreSQL this is a no-op.
	log.Info().Msg("checking TimescaleDB…")
	tsRes, err := store.MigrateTimescale(ctx, pool, cfg.Collector.RetentionDays)
	if err != nil {
		return fmt.Errorf("timescaledb migration: %w", err)
	}
	if tsRes.Enabled {
		log.Info().Int("warnings", len(tsRes.Warnings)).Msg("TimescaleDB hypertables ready")
		for _, w := range tsRes.Warnings {
			log.Debug().Str("detail", w).Msg("timescaledb migration warning")
		}
	} else {
		log.Info().Msg("timescaledb extension not available — using flat tables")
	}

	// Vault client (optional).
	var vc *vaultpkg.Client
	if cfg.Vault.Enabled {
		log.Info().Str("address", cfg.Vault.Address).Msg("connecting to Vault")
		vc, err = vaultpkg.NewClient(cfg.Vault.ToVaultConfig())
		if err != nil {
			return fmt.Errorf("vault: %w", err)
		}
		log.Info().Msg("Vault authenticated")
	} else {
		log.Info().Msg("Vault disabled — using store credential backend")
	}

	// Credential provider — store (AES-256-GCM) or vault_db_engine (dynamic).
	log.Info().Msg("initialising credential provider…")
	repo := store.NewClusterRepo(pool)
	credProvider, err := credentials.New(credentials.Config{
		Backend:          cfg.Credentials.Backend,
		EncryptionKeyEnv: cfg.Credentials.EncryptionKeyEnv,
	}, repo, vc)
	if err != nil {
		return fmt.Errorf("credential provider: %w", err)
	}
	log.Info().Str("backend", cfg.Credentials.Backend).Msg("credential provider ready")

	clientOpts := mysqlclient.DefaultClientOptions()
	if cfg.MySQL.ConnectTimeout > 0 {
		clientOpts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	}
	if cfg.MySQL.QueryTimeout > 0 {
		clientOpts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second
	}
	clientOpts.TLSEnabled = cfg.MySQL.TLSEnabled
	if cfg.MySQL.MaxOpenConns > 0 {
		clientOpts.MaxOpenConns = cfg.MySQL.MaxOpenConns
	}
	if cfg.MySQL.MaxIdleConns > 0 {
		clientOpts.MaxIdleConns = cfg.MySQL.MaxIdleConns
	}
	if cfg.MySQL.ConnMaxLifetimeSec > 0 {
		clientOpts.ConnMaxLifetime = time.Duration(cfg.MySQL.ConnMaxLifetimeSec) * time.Second
	}
	// Reuse MySQL connection pools across requests for the static-credential
	// "store" backend so concurrent UI load does not open a fresh pool (and TCP +
	// auth handshake) per request. Vault dynamic credentials rotate per request,
	// so a username-keyed cache would thrash — keep the plain per-call factory.
	var factory *mysqlclient.NodeClientFactory
	if cfg.Credentials.Backend == "vault_db_engine" {
		factory = mysqlclient.NewNodeClientFactory(clientOpts)
		log.Info().Msg("MySQL client: per-request connections (vault dynamic creds)")
	} else {
		factory = mysqlclient.NewCachingNodeClientFactory(clientOpts)
		defer factory.Close()
		log.Info().Int("max_open_conns", clientOpts.MaxOpenConns).Msg("MySQL client: pooled connections (cached)")
	}

	// TLS auto-cert: when tls_enabled=true but no cert/key files are supplied,
	// generate (or reuse) a self-signed ECDSA P-256 certificate. The cert is
	// stored in tls_auto_cert_dir so it survives restarts.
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
			log.Warn().
				Str("cert", certFile).
				Str("key", keyFile).
				Msg("generated self-signed TLS certificate — add it to your trust store or supply a CA-signed cert for production")
		} else {
			log.Info().Str("cert", certFile).Str("key", keyFile).Msg("reusing existing self-signed TLS certificate")
		}
		cfg.Server.TLSCertFile = certFile
		cfg.Server.TLSKeyFile = keyFile
	}

	srvCfg := api.DefaultServerConfig()
	srvCfg.ListenAddr = cfg.Server.Listen
	srvCfg.APIKey = cfg.Server.APIKey
	srvCfg.TLSCertFile = cfg.Server.TLSCertFile
	srvCfg.TLSKeyFile = cfg.Server.TLSKeyFile
	srvCfg.AllowedOrigins = cfg.Server.AllowedOrigins
	srvCfg.RateLimitRPS = cfg.Server.RateLimitRPS
	srvCfg.RateLimitBurst = cfg.Server.RateLimitBurst

	// Cipher reuses the store encryption key for PMM password storage.
	cipher := loadCipher(cfg.Credentials.EncryptionKeyEnv, log)

	// Local user authentication (login → JWT + refresh cookie).
	jwtSecret, ephemeral := resolveJWTSecret(cfg.Server.JWTSecret)
	if ephemeral {
		log.Warn().Msg("server.jwt_secret not set — generated an ephemeral signing key; " +
			"user sessions will not survive a restart. Set DBCTL_SERVER_JWT_SECRET in production")
	}
	authSvc := auth.NewService(auth.NewStore(pool.Pool), jwtSecret)

	bootstrapUser := cfg.Server.BootstrapAdminUsername
	if bootstrapUser == "" {
		bootstrapUser = "admin"
	}
	initialPwd, err := authSvc.BootstrapAdmin(ctx, bootstrapUser)
	if err != nil {
		return fmt.Errorf("bootstrapping initial admin: %w", err)
	}
	if initialPwd != "" {
		log.Warn().
			Str("username", bootstrapUser).
			Str("password", initialPwd).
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

	deps := &api.Dependencies{
		Repo:        repo,
		Pool:        pool,
		Factory:     factory,
		Creds:       credProvider,
		Vault:       vc,
		Jobs:        jobs.NewManagerWithStore(jobs.NewStorePersister(store.NewJobStore(pool), log)),
		Log:         log,
		AuditLog:    auditLogger,
		AuditConfig: cfg.Audit,
		Executor:    query.NewExecutor(),
		Cipher:      cipher,
		Auth:        authSvc,
	}

	// Stale-job sweeper: mark orphaned pending/running jobs as failed so they
	// don't accumulate across restarts. Runs every 5 minutes.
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

	// Background collection scheduler — snapshots MySQL state into PostgreSQL so
	// the UI reads from the store instead of querying MySQL on every request, and
	// maintains the store (retention cleanup, report generation). Built before the
	// HTTP server so its task-control interface can be wired into the handlers.
	if cfg.Collector.Enabled {
		schemaInterval := parseDuration(cfg.Collector.SchemaInterval, 24*time.Hour)
		cleanupInterval := parseDuration(cfg.Collector.CleanupInterval, 24*time.Hour)
		sched := scheduler.New(repo, factory, credProvider, log)

		// Collectors + monitor.
		sched.Register(scheduler.NewClusterPollProbe(repo, parseDuration(cfg.Collector.PollInterval, 30*time.Second), log))
		sched.Register(scheduler.NewInnoDBHealthProbe(repo, parseDuration(cfg.Collector.InnoDBInterval, 30*time.Second), log))
		sched.Register(scheduler.NewLockMonitorProbe(repo, parseDuration(cfg.Collector.LockMonitorInterval, 30*time.Second), log))
		sched.Register(scheduler.NewReplicationLagProbe(repo, parseDuration(cfg.Collector.LagInterval, 15*time.Second), lagThreshold(cfg.Collector.LagThresholdSeconds), log))
		sched.Register(scheduler.NewSlowQueryProbe(repo, parseDuration(cfg.Collector.Interval, 5*time.Minute)))
		sched.Register(scheduler.NewLongRunningQueryProbe(repo, parseDuration(cfg.Collector.LongQueryInterval, time.Minute), cfg.Collector.LongQueryThresholdSeconds))
		sched.Register(scheduler.NewTableStatProbe(repo, schemaInterval))
		sched.Register(scheduler.NewIndexUsageProbe(repo, schemaInterval))
		sched.Register(scheduler.NewQueryAnalyticsProbe(repo, parseDuration(cfg.Collector.QueryAnalyticsInterval, 5*time.Minute), log))

		// PMM metrics collection (monitoring type; skips silently when PMM is unconfigured).
		sched.Register(scheduler.NewPMMCollectorProbe(repo, cipher, parseDuration(cfg.Collector.PMMInterval, 5*time.Minute), log))

		// Maintenance: per-type retention cleanup + report generation.
		for _, t := range scheduler.NewCleanupTasks(repo, scheduler.CleanupConfig{
			RetentionDays:    cfg.Collector.RetentionDays,
			PerType:          cfg.Collector.RetentionPerType,
			Interval:         cleanupInterval,
			TimescaleEnabled: tsRes.Enabled,
		}) {
			sched.Register(t)
		}
		sched.Register(scheduler.NewMonthlyReportTask(repo, parseDuration(cfg.Collector.ReportInterval, 720*time.Hour), 30))

		deps.Tasks = sched
		go sched.Run(ctx)
	} else {
		log.Info().Msg("collection scheduler disabled")
	}

	// Optional pprof endpoint for profiling under load. Bound to its own listener
	// (localhost by default) and never mounted on the public API mux, so runtime
	// profiles are not reachable off-host.
	if cfg.Server.PprofEnabled {
		pprofAddr := cfg.Server.PprofListen
		if pprofAddr == "" {
			pprofAddr = "127.0.0.1:6060"
		}
		pprofSrv := &http.Server{
			Addr:              pprofAddr,
			Handler:           http.DefaultServeMux,
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			log.Warn().Str("addr", pprofAddr).Msg("pprof enabled — profiling endpoint exposed (localhost only by default)")
			if err := pprofSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Error().Err(err).Msg("pprof server stopped")
			}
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
		scheme = "https" // auto-cert path sets TLSCertFile before we reach here
	}
	log.Info().
		Str("ui", scheme+"://"+cfg.Server.Listen).
		Str("api", scheme+"://"+cfg.Server.Listen+"/api/v1").
		Msg("dbctld ready")

	return srv.Start(ctx)
}

// loadCipher builds an AES-256-GCM cipher from the named env var.
// Returns nil when the key is absent or invalid — PMM password storage
// is then unavailable but the daemon still starts.
func loadCipher(envVar string, log *logger.Logger) *crypto.Cipher {
	if envVar == "" {
		envVar = "DBCTL_ENCRYPTION_KEY"
	}
	raw := os.Getenv(envVar)
	if raw == "" {
		return nil
	}
	// Require a valid base64-encoded key. Falling back to the raw string would
	// silently accept weak/short keys that defeat the 32-byte AES-256 guarantee
	// (CWE-321), so a malformed value disables PMM storage instead.
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		log.Warn().Str("env", envVar).Msg("encryption key is not valid base64 — PMM password storage disabled")
		return nil
	}
	if len(key) != 32 {
		log.Warn().Str("env", envVar).Msg("encryption key not 32 bytes — PMM password storage disabled")
		return nil
	}
	c, err := crypto.NewCipher(key)
	if err != nil {
		log.Warn().Err(err).Msg("could not init cipher — PMM password storage disabled")
		return nil
	}
	return c
}

// resolveJWTSecret returns the access-token signing key. A configured secret is
// used as-is (UTF-8 bytes); otherwise a 32-byte random key is generated and the
// ephemeral flag is set so the caller can warn that sessions won't survive a
// restart.
func resolveJWTSecret(configured string) (secret []byte, ephemeral bool) {
	if configured != "" {
		return []byte(configured), false
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is fatal-adjacent; fall back to a fixed-length
		// derived value so the server can still start (dev only).
		copy(b, []byte("dbctl-ephemeral-fallback-key-0000"))
	}
	return b, true
}

// lagThreshold returns the configured replication-lag breach threshold in seconds,
// defaulting to 30 when unset.
func lagThreshold(v int64) int64 {
	if v <= 0 {
		return 30
	}
	return v
}

// parseDuration parses a Go duration string, falling back to def on error or empty input.
func parseDuration(s string, def time.Duration) time.Duration {
	if s == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return def
	}
	return d
}
