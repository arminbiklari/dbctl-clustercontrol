package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
)

// Config holds all non-secret configuration for dbctl.
// Passwords are never stored in this struct — they are resolved at startup
// from environment variables and held as []byte (zeroed after use).
type Config struct {
	// InventoryPath is the complete path to the Ansible inventory environment directory.
	// Points directly to the environment folder:
	//   /home/dba/inventories/dba/inventory/stage
	//   /home/dba/inventories/dba/inventory/prod
	InventoryPath string `mapstructure:"inventory_path"`

	// MySQL holds connection settings and user configuration.
	MySQL MySQLConfig `mapstructure:"mysql"`

	// Server holds settings for the dbctld HTTP daemon.
	Server ServerConfig `mapstructure:"server"`

	// Log configures structured logging output.
	Log LogConfig `mapstructure:"log"`
}

// MySQLConfig holds all MySQL connection and credential settings.
// Usernames live here; passwords are read from environment variables at runtime.
type MySQLConfig struct {
	// Port is the default MySQL TCP port (overrideable per cluster in inventory).
	Port int `mapstructure:"port"`

	// ConnectTimeout is the TCP dial timeout in seconds.
	ConnectTimeout int `mapstructure:"connect_timeout"`

	// QueryTimeout is the per-query context deadline in seconds.
	QueryTimeout int `mapstructure:"query_timeout"`

	// TLSEnabled controls whether TLS is required for MySQL connections.
	TLSEnabled bool `mapstructure:"tls_enabled"`

	// ReplicationUser is the MySQL username used for replication operations:
	// SHOW REPLICA STATUS, CHANGE REPLICATION SOURCE TO, START/STOP REPLICA.
	// Must have REPLICATION SLAVE, REPLICATION CLIENT privileges.
	ReplicationUser string `mapstructure:"replication_user"`

	// ReplicationPasswordEnvVar names the environment variable that holds the
	// plaintext password for ReplicationUser.
	// Default: DBCTL_REPLICATION_PASSWORD
	ReplicationPasswordEnvVar string `mapstructure:"replication_password_env_var"`

	// ManagementUser is the MySQL username used for administration operations:
	// CREATE USER, GRANT, REVOKE, DROP USER, SHOW GRANTS.
	// Needs elevated privileges (SUPER or equivalent).
	ManagementUser string `mapstructure:"management_user"`

	// ManagementPasswordEnvVar names the environment variable that holds the
	// plaintext password for ManagementUser.
	// Default: DBCTL_MANAGEMENT_PASSWORD
	ManagementPasswordEnvVar string `mapstructure:"management_password_env_var"`
}

// LoadReplicationPassword reads the replication user password from the env var.
// Returns []byte — caller MUST zero it after use.
func (m *MySQLConfig) LoadReplicationPassword() ([]byte, error) {
	return loadPasswordFromEnv(m.ReplicationPasswordEnvVar, "DBCTL_REPLICATION_PASSWORD", "replication")
}

// LoadManagementPassword reads the management user password from the env var.
// Returns []byte — caller MUST zero it after use.
func (m *MySQLConfig) LoadManagementPassword() ([]byte, error) {
	return loadPasswordFromEnv(m.ManagementPasswordEnvVar, "DBCTL_MANAGEMENT_PASSWORD", "management")
}

func loadPasswordFromEnv(envVar, defaultEnvVar, role string) ([]byte, error) {
	if envVar == "" {
		envVar = defaultEnvVar
	}
	pw := os.Getenv(envVar)
	if pw == "" {
		return nil, fmt.Errorf(
			"%s password not set: env var %q is empty or unset\n"+
				"Run: export %s=\"your-password\"",
			role, envVar, envVar,
		)
	}
	return []byte(pw), nil
}

// ServerConfig holds settings for the dbctld HTTP daemon.
type ServerConfig struct {
	// Listen is the TCP bind address (e.g. "0.0.0.0:8081").
	Listen string `mapstructure:"listen"`

	// APIKey is an optional bearer token required for all /api/* requests.
	APIKey string `mapstructure:"api_key"`
}

// LogConfig configures structured log output.
type LogConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
	File   string `mapstructure:"file"`
}

func defaults() {
	viper.SetDefault("mysql.port", 3306)
	viper.SetDefault("mysql.connect_timeout", 5)
	viper.SetDefault("mysql.query_timeout", 30)
	viper.SetDefault("mysql.tls_enabled", false)
	viper.SetDefault("mysql.replication_user", "infra-replication-user")
	viper.SetDefault("mysql.replication_password_env_var", "DBCTL_REPLICATION_PASSWORD")
	viper.SetDefault("mysql.management_user", "")
	viper.SetDefault("mysql.management_password_env_var", "DBCTL_MANAGEMENT_PASSWORD")
	viper.SetDefault("server.listen", "0.0.0.0:8081")
	viper.SetDefault("server.api_key", "")
	viper.SetDefault("log.level", "info")
	viper.SetDefault("log.format", "console")
}

// Load reads config from the given file (YAML), applies DBCTL_* env overrides, validates.
func Load(cfgFile string) (*Config, error) {
	defaults()

	viper.SetEnvPrefix("DBCTL")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(".")
		viper.AddConfigPath("$HOME/.dbctl")
		viper.AddConfigPath("/etc/dbctl")
	}

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("reading config: %w", err)
		}
	}

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshalling config: %w", err)
	}

	if err := validate(&cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

func validate(cfg *Config) error {
	if cfg.InventoryPath == "" {
		return fmt.Errorf(
			"inventory_path is required\n" +
				"Set it in config.yaml or via DBCTL_INVENTORY_PATH env var.\n" +
				"Example: inventory_path: /home/dba/inventories/dba/inventory/stage",
		)
	}
	cfg.InventoryPath = strings.TrimRight(cfg.InventoryPath, "/")
	if cfg.MySQL.Port <= 0 || cfg.MySQL.Port > 65535 {
		return fmt.Errorf("mysql.port must be 1-65535, got %d", cfg.MySQL.Port)
	}
	return nil
}
