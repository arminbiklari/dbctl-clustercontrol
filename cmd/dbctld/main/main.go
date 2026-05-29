package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/api"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:   "dbctld",
	Short: "MySQL cluster management daemon — REST API + web control panel",
	Long: `dbctld loads your Ansible inventory and serves a REST API + web UI.

All configuration is in config.yaml. Credentials come from environment variables:
  DBCTL_REPLICATION_PASSWORD   MySQL replication user password
  DBCTL_MANAGEMENT_PASSWORD    MySQL management (admin) user password

Quick start:
  cp config/config.example.yaml config.yaml
  # Edit config.yaml: set inventory_path, mysql.replication_user, mysql.management_user
  export DBCTL_REPLICATION_PASSWORD="replication-user-password"
  export DBCTL_MANAGEMENT_PASSWORD="admin-user-password"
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
		Str("inventory", cfg.InventoryPath).
		Str("listen", cfg.Server.Listen).
		Msg("dbctld starting")

	// Load replication user password from env var
	replPwd, err := cfg.MySQL.LoadReplicationPassword()
	if err != nil {
		return fmt.Errorf("replication password: %w", err)
	}
	defer zeroBytes(replPwd)

	// Load management user password from env var (optional — disables user management if absent)
	var mgmtPwd []byte
	if cfg.MySQL.ManagementUser != "" {
		if pw, err := cfg.MySQL.LoadManagementPassword(); err != nil {
			log.Warn().Err(err).Msg("management password not set — user management endpoints will return 503")
		} else {
			mgmtPwd = pw
			defer zeroBytes(mgmtPwd)
		}
	}

	// Load Ansible inventory (topology only — no credential parsing)
	log.Info().Str("path", cfg.InventoryPath).Msg("loading inventory")
	loader := inventory.NewLoader(cfg.InventoryPath, cfg.MySQL.ReplicationUser, cfg.MySQL.Port)
	clusters, err := loader.Load()
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	log.Info().Int("clusters", len(clusters)).Msg("inventory loaded")

	// MySQL client factory (stateless — no stored passwords)
	clientOpts := mysqlclient.DefaultClientOptions()
	clientOpts.ConnectTimeout = time.Duration(cfg.MySQL.ConnectTimeout) * time.Second
	clientOpts.QueryTimeout = time.Duration(cfg.MySQL.QueryTimeout) * time.Second
	clientOpts.TLSEnabled = cfg.MySQL.TLSEnabled
	factory := mysqlclient.NewNodeClientFactory(clientOpts)

	// HTTP server
	srvCfg := api.DefaultServerConfig()
	srvCfg.ListenAddr = cfg.Server.Listen
	srvCfg.APIKey = cfg.Server.APIKey

	deps := &api.Dependencies{
		Clusters:        clusters,
		Factory:         factory,
		Jobs:            jobs.NewManager(),
		Log:             log,
		AuditLog:        audit.NewLogger(10000),
		Executor:        query.NewExecutor(),
		ReplicationUser: cfg.MySQL.ReplicationUser,
		ReplicationPwd:  replPwd,
		ManagementUser:  cfg.MySQL.ManagementUser,
		ManagementPwd:   mgmtPwd,
	}

	srv := api.New(srvCfg, deps)

	log.Info().
		Str("ui", "http://"+cfg.Server.Listen).
		Str("api", "http://"+cfg.Server.Listen+"/api/v1").
		Bool("auth", cfg.Server.APIKey != "").
		Msg("dbctld ready")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	return srv.Start(ctx)
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
