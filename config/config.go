package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// Config holds all non-secret configuration for dbctl.
// Secrets (passwords) are never stored here — they live in the credential provider.
type Config struct {
	// InventoryPath is the local filesystem path to the Ansible inventory root.
	// Example: /home/dba/inventories/dba/inventory/prod
	InventoryPath string `mapstructure:"inventory_path"`

	// Environment labels which Ansible inventory environment to load (prod, stage, sotoon).
	Environment string `mapstructure:"environment"`

	// MySQL is the default MySQL connection settings.
	MySQL MySQLConfig `mapstructure:"mysql"`

	// Credentials configures how secrets are retrieved.
	Credentials CredentialsConfig `mapstructure:"credentials"`

	// Log configures structured logging output.
	Log LogConfig `mapstructure:"log"`
}

type MySQLConfig struct {
	// Port is the default MySQL TCP port. Can be overridden per cluster.
	Port int `mapstructure:"port"`

	// ConnectTimeout is the TCP dial timeout in seconds.
	ConnectTimeout int `mapstructure:"connect_timeout"`

	// QueryTimeout is the per-query context deadline in seconds.
	QueryTimeout int `mapstructure:"query_timeout"`

	// ReplicationUser is the MySQL username used for async replication.
	ReplicationUser string `mapstructure:"replication_user"`

	// TLSEnabled controls whether TLS is required for MySQL connections.
	TLSEnabled bool `mapstructure:"tls_enabled"`
}

type CredentialsConfig struct {
	// Provider selects the active credential backend: "ansible_vault" or "hashicorp_vault".
	Provider string `mapstructure:"provider"`

	AnsibleVault AnsibleVaultConfig `mapstructure:"ansible_vault"`

	HashicorpVault HashicorpVaultConfig `mapstructure:"hashicorp_vault"`
}

type AnsibleVaultConfig struct {
	// PasswordEnvVar is the environment variable name that holds the Ansible Vault password.
	// The password is read once at startup and zeroed from memory after all secrets are decrypted.
	PasswordEnvVar string `mapstructure:"password_env_var"`
}

type HashicorpVaultConfig struct {
	// Address is the Vault server URL (e.g. https://vault.example.com).
	Address string `mapstructure:"address"`

	// TokenEnvVar is the environment variable name that holds the Vault token.
	TokenEnvVar string `mapstructure:"token_env_var"`

	// MountPath is the KV v2 secrets engine mount path (default: "secret").
	MountPath string `mapstructure:"mount_path"`

	// PathPrefix is prepended to all secret paths (e.g. "dbctl/prod").
	PathPrefix string `mapstructure:"path_prefix"`
}

type LogConfig struct {
	// Level is the minimum log level: debug, info, warn, error.
	Level string `mapstructure:"level"`

	// Format selects output format: "json" (machine-readable) or "console" (human-readable).
	Format string `mapstructure:"format"`

	// File optionally writes logs to a file path in addition to stderr.
	File string `mapstructure:"file"`
}

// defaults sets sensible fallback values for all fields.
func defaults() {
	viper.SetDefault("environment", "prod")
	viper.SetDefault("mysql.port", 3306)
	viper.SetDefault("mysql.connect_timeout", 5)
	viper.SetDefault("mysql.query_timeout", 30)
	viper.SetDefault("mysql.replication_user", "replicator")
	viper.SetDefault("mysql.tls_enabled", false)
	viper.SetDefault("credentials.provider", "ansible_vault")
	viper.SetDefault("credentials.ansible_vault.password_env_var", "ANSIBLE_VAULT_PASSWORD")
	viper.SetDefault("credentials.hashicorp_vault.token_env_var", "VAULT_TOKEN")
	viper.SetDefault("credentials.hashicorp_vault.mount_path", "secret")
	viper.SetDefault("log.level", "info")
	viper.SetDefault("log.format", "console")
}

// Load reads configuration from the given file path (YAML/TOML/JSON),
// applies env-var overrides (prefix DBCTL_), and validates required fields.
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
		// Config file is optional; env vars and defaults are sufficient for basic usage.
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("reading config file: %w", err)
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
		return fmt.Errorf("inventory_path is required (set via config file or DBCTL_INVENTORY_PATH env var)")
	}
	if cfg.Credentials.Provider != "ansible_vault" && cfg.Credentials.Provider != "hashicorp_vault" {
		return fmt.Errorf("credentials.provider must be 'ansible_vault' or 'hashicorp_vault', got %q", cfg.Credentials.Provider)
	}
	if cfg.MySQL.Port <= 0 || cfg.MySQL.Port > 65535 {
		return fmt.Errorf("mysql.port must be 1-65535")
	}
	return nil
}
