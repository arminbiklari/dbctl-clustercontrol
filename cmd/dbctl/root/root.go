package root

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/arminbiklari/dbctl-clustercontrol/config"
	"github.com/arminbiklari/dbctl-clustercontrol/internal/store"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/credentials"
	"github.com/arminbiklari/dbctl-clustercontrol/pkg/core/logger"
)

var (
	cfgFile      string
	cfg          *config.Config
	log          *logger.Logger
	pool         *store.Pool
	repo         store.ClusterRepo
	credProvider credentials.Provider
)

var rootCmd = &cobra.Command{
	Use:   "dbctl",
	Short: "MySQL cluster administration CLI",
	Long: `dbctl manages MySQL replication clusters via the dbctld config database.

Configuration:
  Reads database connection from config.yaml (database.* section).
  Credentials backend is configured in credentials.* section.

Examples:
  dbctl cluster list
  dbctl replication status my-cluster
  dbctl replication change-master my-cluster --dry-run
  dbctl user list my-cluster`,
	SilenceErrors: true,
	SilenceUsage:  true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return initGlobals()
	},
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "",
		"config file (default: ./config.yaml, ~/.dbctl/config.yaml, /etc/dbctl/config.yaml)")
	rootCmd.PersistentFlags().String("log-level", "", "log level: debug, info, warn, error")
	rootCmd.PersistentFlags().String("log-format", "", "log format: console, json")

	viper.BindPFlag("log.level", rootCmd.PersistentFlags().Lookup("log-level"))   //nolint:errcheck
	viper.BindPFlag("log.format", rootCmd.PersistentFlags().Lookup("log-format")) //nolint:errcheck

	rootCmd.AddCommand(clusterCmd())
	rootCmd.AddCommand(replicationCmd())
	rootCmd.AddCommand(userCmd())
}

func initGlobals() error {
	var err error

	cfg, err = config.Load(cfgFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return err
	}

	log, err = logger.New(cfg.Log.Level, cfg.Log.Format, cfg.Log.File)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error initialising logger: %v\n", err)
		return err
	}

	dbCfg := cfg.Database.ToStoreConfig()
	dsn, err := dbCfg.DSN()
	if err != nil {
		fmt.Fprintf(os.Stderr, "PostgreSQL DSN error: %v\n", err)
		return err
	}

	pool, err = store.NewPool(context.Background(), dsn, dbCfg.MaxConns, dbCfg.MinConns)
	if err != nil {
		fmt.Fprintf(os.Stderr, "PostgreSQL connection error: %v\n", err)
		return err
	}

	repo = store.NewClusterRepo(pool)
	credProvider, err = credentials.New(credentials.Config{
		Backend:          cfg.Credentials.Backend,
		EncryptionKeyEnv: cfg.Credentials.EncryptionKeyEnv,
	}, repo, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "credential provider error: %v\n", err)
		return err
	}

	return nil
}

func cleanup() {
	if pool != nil {
		pool.Close()
	}
}
