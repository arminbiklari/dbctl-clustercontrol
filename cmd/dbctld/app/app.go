// Package app wires the dbctld daemon. It exposes three subcommands:
//
//   - httpserver  HTTP API + web UI (the only HTTP-exposed component)
//   - scheduler   Background data collector (no HTTP)
//   - analyzer    Performance recommendation engine (no HTTP)
//
// All three components share the same PostgreSQL database as their
// communication bus. Each component imports only the internal packages it
// needs — none of the background processes import internal/api.
package app

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/arminbiklari/dbctl-clustercontrol/config"
	mysqlclient "github.com/arminbiklari/dbctl-clustercontrol/internal/mysql"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/logger"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:   "dbctld",
	Short: "MySQL cluster management daemon",
	Long: `dbctld connects to its PostgreSQL config database and serves a REST API + web UI.

Run each component separately (recommended for container deployments):

  dbctld httpserver --config config.yaml   # HTTP API + React UI
  dbctld scheduler  --config config.yaml   # background data collection
  dbctld analyzer   --config config.yaml   # performance recommendation engine

Or run all in one process (legacy / development):

  dbctld serve --config config.yaml`,
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "",
		"config.yaml path (default: ./config.yaml, ~/.dbctl/config.yaml, /etc/dbctl/config.yaml)")

	rootCmd.AddCommand(httpserverCmd)
	rootCmd.AddCommand(schedulerCmd)
	rootCmd.AddCommand(analyzerCmd)
	rootCmd.AddCommand(serveCmd)
}

// Execute is the entry point called from main.
func Execute() error {
	return rootCmd.Execute()
}

// loadConfig loads and validates the config file.
func loadConfig() (*config.Config, error) {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// newLogger builds the structured logger from config.
func newLogger(cfg *config.Config) (*logger.Logger, error) {
	log, err := logger.New(cfg.Log.Level, cfg.Log.Format, cfg.Log.File)
	if err != nil {
		return nil, fmt.Errorf("logger: %w", err)
	}
	return log, nil
}

// signalContext returns a context that cancels on SIGINT/SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
}

// buildMySQLClientOptions translates config into NodeClientOptions.
func buildMySQLClientOptions(cfg *config.Config) mysqlclient.ClientOptions {
	opts := mysqlclient.DefaultClientOptions()
	if cfg.MySQL.ConnectTimeout > 0 {
		opts.ConnectTimeout = secondsDuration(cfg.MySQL.ConnectTimeout)
	}
	if cfg.MySQL.QueryTimeout > 0 {
		opts.QueryTimeout = secondsDuration(cfg.MySQL.QueryTimeout)
	}
	opts.TLSEnabled = cfg.MySQL.TLSEnabled
	if cfg.MySQL.MaxOpenConns > 0 {
		opts.MaxOpenConns = cfg.MySQL.MaxOpenConns
	}
	if cfg.MySQL.MaxIdleConns > 0 {
		opts.MaxIdleConns = cfg.MySQL.MaxIdleConns
	}
	if cfg.MySQL.ConnMaxLifetimeSec > 0 {
		opts.ConnMaxLifetime = secondsDuration(cfg.MySQL.ConnMaxLifetimeSec)
	}
	if cfg.MySQL.ConnMaxIdleTimeSec > 0 {
		opts.ConnMaxIdleTime = secondsDuration(cfg.MySQL.ConnMaxIdleTimeSec)
	}
	return opts
}

// httpserverCmd starts the HTTP API + web UI component.
var httpserverCmd = &cobra.Command{
	Use:   "httpserver",
	Short: "Start the HTTP API server and web UI (only HTTP-exposed component)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		log, err := newLogger(cfg)
		if err != nil {
			return err
		}
		ctx, cancel := signalContext()
		defer cancel()
		return runHTTPServer(ctx, cfg, log)
	},
}

// schedulerCmd starts the background data collection component.
var schedulerCmd = &cobra.Command{
	Use:   "scheduler",
	Short: "Start the background scheduler (data collection, no HTTP)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		log, err := newLogger(cfg)
		if err != nil {
			return err
		}
		ctx, cancel := signalContext()
		defer cancel()
		return runScheduler(ctx, cfg, log)
	},
}

// analyzerCmd starts the performance recommendation engine.
var analyzerCmd = &cobra.Command{
	Use:   "analyzer",
	Short: "Start the analyzer component (pre-computes recommendations, no HTTP)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		log, err := newLogger(cfg)
		if err != nil {
			return err
		}
		ctx, cancel := signalContext()
		defer cancel()
		return runAnalyzer(ctx, cfg, log)
	},
}

// serveCmd starts all three components in one process (development / legacy use).
var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start all components in one process (development shortcut)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		log, err := newLogger(cfg)
		if err != nil {
			return err
		}
		ctx, cancel := signalContext()
		defer cancel()

		// Run all three components under one errgroup: the first to fail cancels
		// the shared context so the others shut down, and its error is returned
		// (rather than silently swallowed). httpserver owns migrations; scheduler
		// and analyzer wait for the schema before proceeding.
		g, gctx := errgroup.WithContext(ctx)
		g.Go(func() error { return runHTTPServer(gctx, cfg, log) })
		g.Go(func() error { return runScheduler(gctx, cfg, log) })
		g.Go(func() error { return runAnalyzer(gctx, cfg, log) })
		return g.Wait()
	},
}
