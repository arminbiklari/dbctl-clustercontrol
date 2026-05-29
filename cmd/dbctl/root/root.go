package root

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/logger"
)

var (
	cfgFile string
	cfg     *config.Config
	log     *logger.Logger
	credProv credentials.Provider
)

// rootCmd is the base command for the dbctl CLI.
var rootCmd = &cobra.Command{
	Use:   "dbctl",
	Short: "MySQL cluster administration automation tool",
	Long: `dbctl manages MySQL replication clusters sourced from Ansible inventory.

It provides CLI operations for replication management, failover,
DR setup, and cluster inspection — with a security-first design
(no plaintext passwords in logs, config files, or memory).

Phase 1: Replication management (change-master, status, analyze).
Future phases: backup management, user management, schema operations, UI.`,
	SilenceErrors: true,
	SilenceUsage:  true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return initGlobals()
	},
}

// Execute runs the root command — called by main().
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file path (default: ./config.yaml, ~/.dbctl/config.yaml, /etc/dbctl/config.yaml)")
	rootCmd.PersistentFlags().String("inventory", "", "Ansible inventory root path (overrides config inventory_path)")
	rootCmd.PersistentFlags().String("env", "", "inventory environment: prod, stage, sotoon (overrides config environment)")
	rootCmd.PersistentFlags().String("log-level", "", "log level: debug, info, warn, error (overrides config log.level)")
	rootCmd.PersistentFlags().String("log-format", "", "log format: console, json (overrides config log.format)")

	// Bind CLI flags to viper so config.Load() picks them up
	viper.BindPFlag("inventory_path", rootCmd.PersistentFlags().Lookup("inventory"))    //nolint:errcheck
	viper.BindPFlag("environment", rootCmd.PersistentFlags().Lookup("env"))              //nolint:errcheck
	viper.BindPFlag("log.level", rootCmd.PersistentFlags().Lookup("log-level"))          //nolint:errcheck
	viper.BindPFlag("log.format", rootCmd.PersistentFlags().Lookup("log-format"))        //nolint:errcheck

	// Register subcommand groups
	rootCmd.AddCommand(clusterCmd())
	rootCmd.AddCommand(replicationCmd())
	rootCmd.AddCommand(userCmd())
}

// initGlobals loads config, initialises logger and credential provider.
// Called once before any subcommand runs via PersistentPreRunE.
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

	credProv, err = credentials.New(&cfg.Credentials)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error initialising credentials: %v\n", err)
		return err
	}

	return nil
}

// cleanup releases global resources — call at the end of each command.
func cleanup() {
	if credProv != nil {
		credProv.Close() //nolint:errcheck
	}
}
