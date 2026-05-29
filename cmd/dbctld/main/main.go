package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/api"
	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	"github.com/wallex/dbctl/internal/jobs"
	"github.com/wallex/dbctl/internal/logger"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
)

var (
	cfgFile    string
	listenAddr string
	apiKey     string
)

var rootCmd = &cobra.Command{
	Use:   "dbctld",
	Short: "dbctl daemon — REST API server and web control panel",
	Long: `dbctld serves the dbctl REST API and the web-based control panel.

It loads the Ansible inventory at startup and exposes all cluster management
operations over HTTP. The embedded web UI is served at /.

Usage:
  dbctld --inventory /path/to/inventory --listen :8080

Environment variables:
  ANSIBLE_VAULT_PASSWORD   Vault password for decrypting inventory secrets
  DBCTL_API_KEY            Optional API key for request authentication
  DBCTL_INVENTORY_PATH     Ansible inventory root path`,
	RunE: run,
}

func init() {
	rootCmd.Flags().StringVar(&cfgFile, "config", "", "config file path")
	rootCmd.Flags().StringVar(&listenAddr, "listen", ":8080", "HTTP listen address (e.g. :8080 or 0.0.0.0:9000)")
	rootCmd.Flags().String("inventory", "", "Ansible inventory root path")
	rootCmd.Flags().String("env", "prod", "inventory environment: prod, stage, sotoon")
	rootCmd.Flags().String("log-level", "info", "log level: debug, info, warn, error")
	rootCmd.Flags().String("log-format", "console", "log format: console, json")

	viper.BindPFlag("inventory_path", rootCmd.Flags().Lookup("inventory")) //nolint:errcheck
	viper.BindPFlag("environment", rootCmd.Flags().Lookup("env"))           //nolint:errcheck
	viper.BindPFlag("log.level", rootCmd.Flags().Lookup("log-level"))       //nolint:errcheck
	viper.BindPFlag("log.format", rootCmd.Flags().Lookup("log-format"))     //nolint:errcheck
}

func run(cmd *cobra.Command, args []string) error {
	// Load config
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// Logger
	log, err := logger.New(cfg.Log.Level, cfg.Log.Format, cfg.Log.File)
	if err != nil {
		return fmt.Errorf("initialising logger: %w", err)
	}

	// Credentials
	credProv, err := credentials.New(&cfg.Credentials)
	if err != nil {
		return fmt.Errorf("initialising credentials: %w", err)
	}
	defer credProv.Close()

	// Load inventory
	inventoryRoot := fmt.Sprintf("%s/%s", cfg.InventoryPath, cfg.Environment)
	log.Info().Str("path", inventoryRoot).Msg("loading Ansible inventory")

	loader := inventory.NewLoader(inventoryRoot, cfg.MySQL.ReplicationUser, cfg.MySQL.Port)
	clusters, err := loader.Load()
	if err != nil {
		return fmt.Errorf("loading inventory: %w", err)
	}
	log.Info().Int("clusters", len(clusters)).Msg("inventory loaded")

	// MySQL client factory
	clientOpts := mysqlclient.DefaultClientOptions()
	clientOpts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	clientOpts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second
	clientOpts.TLSEnabled = cfg.MySQL.TLSEnabled
	factory := mysqlclient.NewNodeClientFactory(credProv, clientOpts)

	// Job manager
	jobMgr := jobs.NewManager()

	// API key from env or flag
	effectiveAPIKey := os.Getenv("DBCTL_API_KEY")
	if apiKey != "" {
		effectiveAPIKey = apiKey
	}

	// HTTP server
	serverCfg := api.DefaultServerConfig()
	serverCfg.ListenAddr = listenAddr
	serverCfg.APIKey = effectiveAPIKey

	deps := &api.Dependencies{
		Clusters: clusters,
		CredProv: credProv,
		Factory:  factory,
		Jobs:     jobMgr,
		Log:      log,
	}
	srv := api.New(serverCfg, deps)

	// Graceful shutdown on SIGINT/SIGTERM
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	log.Info().
		Str("addr", listenAddr).
		Str("ui", "http://"+listenAddr).
		Msg("dbctld ready")

	return srv.Start(ctx)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
