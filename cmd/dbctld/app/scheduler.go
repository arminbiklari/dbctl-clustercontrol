package app

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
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

	registerOptionalProbes(sched, cfg, repo, log)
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
	if cfg.Alerting.Enabled {
		sched.Register(scheduler.NewAlertEvaluatorTask(alertEngine, parseDuration(cfg.Alerting.EvaluatorInterval, time.Minute)))
	}

	for _, t := range scheduler.NewCleanupTasks(repo, scheduler.CleanupConfig{
		RetentionDays:    cfg.Collector.RetentionDays,
		PerType:          cfg.Collector.RetentionPerType,
		Interval:         cleanupInterval,
		TimescaleEnabled: tsEnabled,
	}) {
		sched.Register(t)
	}
	if cfg.Alerting.Enabled {
		sched.Register(scheduler.NewMonthlyReportTaskWithAlerting(repo, parseDuration(cfg.Collector.ReportInterval, 720*time.Hour), 30, alertEngine))
	} else {
		sched.Register(scheduler.NewMonthlyReportTask(repo, parseDuration(cfg.Collector.ReportInterval, 720*time.Hour), 30))
	}

	log.Info().Msg("scheduler: all probes registered, starting loop")
	sched.Run(ctx)
	return nil
}

// registerOptionalProbes adds AI scoring and anomaly detection probes when their
// respective feature flags are enabled. Extracted to keep runScheduler readable.
func registerOptionalProbes(sched *scheduler.Scheduler, cfg *config.Config, repo store.ClusterRepo, log *logger.Logger) {
	if cfg.AI.Enabled && cfg.AI.ScoreEnabled {
		if aiAdvisor := buildAIAdvisor(cfg, repo, log); aiAdvisor != nil {
			sched.Register(scheduler.NewAIScoreProbe(aiAdvisor, repo, parseDuration(cfg.AI.ScoreInterval, time.Hour), log))
		}
	}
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
}
