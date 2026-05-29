package root

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
)

var (
	cfgFile string
	cfg     *config.Config
	log     *logger.Logger
	replPwd []byte // replication user password, zeroed by cleanup()
	mgmtPwd []byte // management user password, zeroed by cleanup()
)

var rootCmd = &cobra.Command{
	Use:   "dbctl",
	Short: "MySQL cluster administration CLI",
	Long: `dbctl manages MySQL replication clusters sourced from Ansible inventory.

Credentials (never stored in config files):
  DBCTL_REPLICATION_PASSWORD   replication user password
  DBCTL_MANAGEMENT_PASSWORD    management (admin) user password

Configuration:
  Set inventory_path in config.yaml or via DBCTL_INVENTORY_PATH env var.

Examples:
  dbctl cluster list
  dbctl replication status wallex_staging_db
  dbctl replication change-master wallex_staging_db --dry-run
  dbctl user list wallex_staging_db`,
	SilenceErrors: true,
	SilenceUsage:  true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return initGlobals(cmd.Use)
	},
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "",
		"config file (default: ./config.yaml, ~/.dbctl/config.yaml, /etc/dbctl/config.yaml)")
	rootCmd.PersistentFlags().String("inventory", "",
		"Ansible inventory path — complete path to environment dir")
	rootCmd.PersistentFlags().String("log-level", "", "log level: debug, info, warn, error")
	rootCmd.PersistentFlags().String("log-format", "", "log format: console, json")

	viper.BindPFlag("inventory_path", rootCmd.PersistentFlags().Lookup("inventory")) //nolint:errcheck
	viper.BindPFlag("log.level", rootCmd.PersistentFlags().Lookup("log-level"))      //nolint:errcheck
	viper.BindPFlag("log.format", rootCmd.PersistentFlags().Lookup("log-format"))    //nolint:errcheck

	rootCmd.AddCommand(clusterCmd())
	rootCmd.AddCommand(replicationCmd())
	rootCmd.AddCommand(userCmd())
}

// initGlobals loads config, logger, and passwords.
// cmdUse is passed so we can skip password loading for commands that don't need them
// (e.g., cluster list doesn't need MySQL connection).
func initGlobals(cmdUse string) error {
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

	// Load replication password (needed for most commands)
	replPwd, err = cfg.MySQL.LoadReplicationPassword()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		// Don't fail — cluster list and topology commands work without it
	}

	// Load management password (only needed for user management commands)
	if cfg.MySQL.ManagementUser != "" {
		if pw, loadErr := cfg.MySQL.LoadManagementPassword(); loadErr == nil {
			mgmtPwd = pw
		}
	}

	return nil
}

// cleanup zeroes credentials and releases resources.
func cleanup() {
	for i := range replPwd {
		replPwd[i] = 0
	}
	for i := range mgmtPwd {
		mgmtPwd[i] = 0
	}
}
