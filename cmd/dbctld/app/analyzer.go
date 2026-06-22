package app

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/analyzer"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// runAnalyzer is the ANALYZER component wiring.
// Starts: PostgreSQL, MySQL client factory, credential provider, analyzer runner.
// Does NOT start: HTTP server, scheduler probes.
// The analyzer reads snapshots written by the scheduler and writes recommendations
// to the recommendations table for the HTTP SERVER to serve.
func runAnalyzer(ctx context.Context, cfg *config.Config, log *logger.Logger) error {
	log.Info().Msg("analyzer starting")

	dbCfg := cfg.Database.ToStoreConfig()
	dsn, err := dbCfg.DSN()
	if err != nil {
		return fmt.Errorf("building PostgreSQL DSN: %w", err)
	}

	pool, err := store.NewPool(ctx, dsn, dbCfg.MaxConns, dbCfg.MinConns)
	if err != nil {
		return fmt.Errorf("PostgreSQL: %w", err)
	}
	defer pool.Close()
	log.Info().Msg("analyzer: PostgreSQL connected")

	// Migrations are owned by the httpserver component; wait for the schema to
	// reach the latest version before reading snapshots / writing recommendations.
	log.Info().Msg("analyzer: waiting for schema migrations…")
	if err := store.WaitForSchema(ctx, pool); err != nil {
		return fmt.Errorf("waiting for schema: %w", err)
	}
	log.Info().Msg("analyzer: schema ready")

	var vc *vaultpkg.Client
	if cfg.Vault.Enabled && cfg.Vault.HasCredentials() {
		vc, err = vaultpkg.NewClient(cfg.Vault.ToVaultConfig())
		if err != nil {
			log.Warn().Err(err).Msg("Vault auth failed — vault_db_engine clusters unavailable")
			err = nil
		}
	} else if cfg.Vault.Enabled {
		log.Info().Msg("vault.enabled=true but no credentials in env — skipping Vault connection")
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
	} else {
		factory = mysqlclient.NewCachingNodeClientFactory(clientOpts)
		defer factory.Close()
	}

	cipher := loadCipher(cfg.Credentials.EncryptionKey, cfg.Credentials.EncryptionKeyEnv, log)

	anlz := analyzer.New(repo, factory, credProvider, cipher, log)

	// Default analysis interval: 5 minutes. Configurable via collector.interval in future.
	interval := parseDuration(cfg.Collector.Interval, 5*time.Minute)
	// Reuse the collector's node-concurrency knob so analyzer parallelism matches the
	// scheduler's; defaults to 8 inside NewRunner when unset.
	runner := analyzer.NewRunner(anlz, interval, cfg.Collector.NodeConcurrency, log)

	log.Info().Dur("interval", interval).Msg("analyzer: runner starting")
	runner.Run(ctx)
	return nil
}
