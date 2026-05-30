package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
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

	// ── Step 1: Connect to PostgreSQL ─────────────────────────────────────────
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

	// ── Step 2: Run schema migrations ─────────────────────────────────────────
	if err := store.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("schema migration: %w", err)
	}
	log.Info().Msg("schema migrations complete")

	// ── Step 3: Vault client (optional) ──────────────────────────────────────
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

	// ── Step 4: Credential provider ───────────────────────────────────────────
	repo := store.NewClusterRepo(pool)
	credProvider, err := credentials.New(credentials.Config{
		Backend:          cfg.Credentials.Backend,
		EncryptionKeyEnv: cfg.Credentials.EncryptionKeyEnv,
	}, repo, vc)
	if err != nil {
		return fmt.Errorf("credential provider: %w", err)
	}
	log.Info().Str("backend", cfg.Credentials.Backend).Msg("credential provider ready")

	// ── Step 5: MySQL client factory ──────────────────────────────────────────
	clientOpts := mysqlclient.DefaultClientOptions()
	factory := mysqlclient.NewNodeClientFactory(clientOpts)

	// ── Step 6: HTTP server ───────────────────────────────────────────────────
	srvCfg := api.DefaultServerConfig()
	srvCfg.ListenAddr = cfg.Server.Listen
	srvCfg.APIKey = cfg.Server.APIKey

	deps := &api.Dependencies{
		Repo:     repo,
		Pool:     pool,
		Factory:  factory,
		Creds:    credProvider,
		Vault:    vc,
		Jobs:     jobs.NewManager(),
		Log:      log,
		AuditLog: audit.NewLogger(10000),
		Executor: query.NewExecutor(),
	}

	srv := api.New(srvCfg, deps)

	log.Info().
		Str("ui", "http://"+cfg.Server.Listen).
		Str("api", "http://"+cfg.Server.Listen+"/api/v1").
		Bool("auth", cfg.Server.APIKey != "").
		Msg("dbctld ready")

	return srv.Start(ctx)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
