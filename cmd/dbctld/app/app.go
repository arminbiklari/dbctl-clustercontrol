package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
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

	pool, err := store.NewPool(ctx, dsn)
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
	factory := mysqlclient.NewNodeClientFactory(clientOpts)

	srvCfg := api.DefaultServerConfig()
	srvCfg.ListenAddr = cfg.Server.Listen
	srvCfg.APIKey = cfg.Server.APIKey

	// Cipher reuses the store encryption key for PMM password storage.
	cipher := loadCipher(cfg.Credentials.EncryptionKeyEnv, log)

	deps := &api.Dependencies{
		Repo:     repo,
		Pool:     pool,
		Factory:  factory,
		Creds:    credProvider,
		Vault:    vc,
		Jobs:     jobs.NewManagerWithStore(jobs.NewStorePersister(store.NewJobStore(pool), log)),
		Log:      log,
		AuditLog: audit.NewLogger(10000),
		Executor: query.NewExecutor(),
		Cipher:   cipher,
	}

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

	log.Info().Msg("building HTTP server…")
	srv := api.New(srvCfg, deps)

	log.Info().
		Str("ui", "http://"+cfg.Server.Listen).
		Str("api", "http://"+cfg.Server.Listen+"/api/v1").
		Bool("auth", cfg.Server.APIKey != "").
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
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		key = []byte(raw)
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
