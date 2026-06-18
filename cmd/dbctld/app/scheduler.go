package app

import (
	"context"
	"fmt"
	"time"

	"github.com/arminbiklari/dbctl-clustercontrol/config"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/ai"
	mysqlclient "github.com/arminbiklari/dbctl-clustercontrol/internal/mysql"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/scheduler"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/store"
	vaultpkg "github.com/arminbiklari/dbctl-clustercontrol/internal/vault"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/credentials"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/logger"
)

// runScheduler is the SCHEDULER component wiring.
// Starts: PostgreSQL, MySQL client factory, credential provider, scheduler loop.
// Does NOT start: HTTP server, audit logger, job manager.
func runScheduler(ctx context.Context, cfg *config.Config, log *logger.Logger) error {
	if !cfg.Collector.Enabled {
		log.Info().Msg("scheduler: collector disabled in config — nothing to do")
		<-ctx.Done()
		return nil
	}

	log.Info().Msg("scheduler starting")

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
	log.Info().Msg("scheduler: PostgreSQL connected")

	// Migrations are owned by the httpserver component (single migrator) so the
	// dirty-recovery path never races across processes. Wait until the schema is
	// at the latest version before touching application tables.
	log.Info().Msg("scheduler: waiting for schema migrations…")
	if err := store.WaitForSchema(ctx, pool); err != nil {
		return fmt.Errorf("waiting for schema: %w", err)
	}
	log.Info().Msg("scheduler: schema ready")

	tsEnabled, err := store.TimescaleEnabled(ctx, pool)
	if err != nil {
		return fmt.Errorf("checking timescaledb: %w", err)
	}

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

	schemaInterval := parseDuration(cfg.Collector.SchemaInterval, 24*time.Hour)
	cleanupInterval := parseDuration(cfg.Collector.CleanupInterval, 24*time.Hour)
	sched := scheduler.New(repo, factory, credProvider, log).
		WithNodeConcurrency(cfg.Collector.NodeConcurrency)

	sched.Register(scheduler.NewClusterPollProbe(repo, parseDuration(cfg.Collector.PollInterval, 30*time.Second), log))
	sched.Register(scheduler.NewInnoDBHealthProbe(repo, parseDuration(cfg.Collector.InnoDBInterval, 30*time.Second), log))
	sched.Register(scheduler.NewLockMonitorProbe(repo, parseDuration(cfg.Collector.LockMonitorInterval, 30*time.Second), log))
	sched.Register(scheduler.NewReplicationLagProbe(repo, parseDuration(cfg.Collector.LagInterval, 15*time.Second), lagThreshold(cfg.Collector.LagThresholdSeconds), log))
	sched.Register(scheduler.NewBinlogCheckpointProbe(repo, factory, credProvider, parseDuration(cfg.Replication.CheckpointInterval, 60*time.Second), log))
	sched.Register(scheduler.NewSlowQueryProbe(repo, parseDuration(cfg.Collector.Interval, 5*time.Minute)))
	sched.Register(scheduler.NewLongRunningQueryProbe(repo, parseDuration(cfg.Collector.LongQueryInterval, time.Minute), cfg.Collector.LongQueryThresholdSeconds))
	sched.Register(scheduler.NewTableStatProbe(repo, schemaInterval))
	sched.Register(scheduler.NewIndexUsageProbe(repo, schemaInterval))
	sched.Register(scheduler.NewQueryAnalyticsProbe(repo, parseDuration(cfg.Collector.QueryAnalyticsInterval, 5*time.Minute), log))
	sched.Register(scheduler.NewPMMCollectorProbe(repo, cipher, parseDuration(cfg.Collector.PMMInterval, 5*time.Minute), log))

	// Smart Performance Advisor scoring (phase 2). Only registered when AI and the
	// score job are both enabled; the probe periodically asks the LLM for a 0-100
	// score per node and persists it for the statistics page.
	if cfg.AI.Enabled && cfg.AI.ScoreEnabled {
		if aiAdvisor := buildAIAdvisor(cfg, repo, log); aiAdvisor != nil {
			sched.Register(scheduler.NewAIScoreProbe(aiAdvisor, repo, parseDuration(cfg.AI.ScoreInterval, time.Hour), log))
		}
	}

	// Incident Radar (anomaly detection). Detection is statistical and always runs
	// when enabled; the LLM incident assessment is attached only when AI is enabled
	// and assess_enabled is set.
	if cfg.Anomaly.Enabled {
		var assessAdvisor *ai.Advisor
		if cfg.AI.Enabled && cfg.Anomaly.AssessEnabled {
			assessAdvisor = buildAIAdvisor(cfg, repo, log)
		}
		sched.Register(scheduler.NewAnomalyScanProbe(
			repo, assessAdvisor,
			cfg.Anomaly.BaselineDays,
			parseDuration(cfg.Anomaly.AssessCooldown, 30*time.Minute),
			parseDuration(cfg.Anomaly.ScanInterval, 10*time.Minute),
			log,
		))
	}

	for _, t := range scheduler.NewCleanupTasks(repo, scheduler.CleanupConfig{
		RetentionDays:    cfg.Collector.RetentionDays,
		PerType:          cfg.Collector.RetentionPerType,
		Interval:         cleanupInterval,
		TimescaleEnabled: tsEnabled,
	}) {
		sched.Register(t)
	}
	sched.Register(scheduler.NewMonthlyReportTask(repo, parseDuration(cfg.Collector.ReportInterval, 720*time.Hour), 30))

	log.Info().Msg("scheduler: all probes registered, starting loop")
	sched.Run(ctx)
	return nil
}
