package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
)

// Config is the top-level configuration for dbctld.
// Secrets may be supplied directly (GitOps) or via env-var indirection. When a
// direct value is set it takes precedence over its env-var fallback. Storing
// secrets directly is only safe when the config file is access-restricted
// (0600, owned by the reader) — never in a version-controlled file.
type Config struct {
	Database      DatabaseConfig      `mapstructure:"database"`
	Vault         VaultConfig         `mapstructure:"vault"`
	Credentials   CredentialConfig    `mapstructure:"credentials"`
	MySQL         MySQLConnConfig     `mapstructure:"mysql"`
	Server        ServerConfig        `mapstructure:"server"`
	Log           LogConfig           `mapstructure:"log"`
	Collector     CollectorConfig     `mapstructure:"collector"`
	Audit         AuditConfig         `mapstructure:"audit"`
	OIDC          OIDCConfig          `mapstructure:"oidc"`
	AI            AIConfig            `mapstructure:"ai"`
	Anomaly       AnomalyConfig       `mapstructure:"anomaly"`
	Replication   ReplicationConfig   `mapstructure:"replication"`
	Observability ObservabilityConfig `mapstructure:"observability"`
	Alerting      AlertingConfig      `mapstructure:"alerting"`
	Incidents     IncidentsConfig     `mapstructure:"incidents"`
	Proxy         ProxyConfig         `mapstructure:"proxy"`
	Backups       BackupsConfig       `mapstructure:"backups"`
	NodeLifecycle NodeLifecycleConfig `mapstructure:"node_lifecycle"`
	Agent         AgentConfig         `mapstructure:"agent"`
	Governance    GovernanceConfig    `mapstructure:"governance"`
}

// ObservabilityConfig controls dbctl's first-class monitoring surfaces:
// dashboards, Query Analytics, advisor, anomaly views, and future metric export.
type ObservabilityConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// AlertingConfig controls the planned rule evaluator and notification pipeline.
type AlertingConfig struct {
	Enabled           bool   `mapstructure:"enabled"`
	EvaluatorInterval string `mapstructure:"evaluator_interval"`
	SMTPHost          string `mapstructure:"smtp_host"`
	SMTPPort          int    `mapstructure:"smtp_port"`
	SMTPUsername      string `mapstructure:"smtp_username"`
	SMTPUsernameEnv   string `mapstructure:"smtp_username_env"`
	SMTPPasswordEnv   string `mapstructure:"smtp_password_env"`
	SMTPFrom          string `mapstructure:"smtp_from"`
	SMTPTLSSkipVerify bool   `mapstructure:"smtp_tls_skip_verify"`
}

// IncidentsConfig controls the planned incident timeline/RCA surfaces.
type IncidentsConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// ProxyConfig controls the planned proxy-management subsystem.
type ProxyConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Kind    string `mapstructure:"kind"` // proxysql | haproxy | mixed
}

// BackupsConfig controls the planned backup catalog, restore drills, and PITR checks.
type BackupsConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// NodeLifecycleConfig controls planned add/bootstrap/rejoin workflows.
type NodeLifecycleConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// AgentConfig controls the optional per-host dbctl-agent rollout path.
type AgentConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// GovernanceConfig controls planned approval, scoped-key, and access-review features.
type GovernanceConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// AnomalyConfig configures the Incident Radar: a statistical engine that learns a
// per-node baseline from collected time-series and detects anomalies. Detection
// is deterministic (no LLM cost); when AssessEnabled and AI.Enabled, the SCHEDULER
// asks the model to interpret new critical anomalies into an incident prediction.
type AnomalyConfig struct {
	// Enabled registers the anomaly_scan SCHEDULER probe.
	Enabled bool `mapstructure:"enabled"`
	// ScanInterval is how often the engine re-scans every node. Default: 10m.
	ScanInterval string `mapstructure:"scan_interval"`
	// BaselineDays is how far back the learned baseline reaches. Default: 14.
	BaselineDays int `mapstructure:"baseline_days"`
	// AssessEnabled turns on the LLM incident assessment of new anomalies.
	// Requires AI.Enabled. Default: true.
	AssessEnabled bool `mapstructure:"assess_enabled"`
	// AssessCooldown is the minimum gap between LLM assessments for one node,
	// bounding token spend. Default: 30m.
	AssessCooldown string `mapstructure:"assess_cooldown"`
}

// AIConfig configures the Smart Performance Advisor: an LLM that turns dbctl's
// metrics and rule findings into natural-language advice. Supports multiple
// provider backends (see Provider field). Disabled by default.
type AIConfig struct {
	// Provider selects the wire protocol for the LLM backend.
	//   "openai-compat" (default) — /v1/chat/completions via the OpenAI SDK.
	//     Works with OpenAI, freellmapi, and Ollama's built-in /v1 endpoint.
	//     BaseURL must include the /v1 suffix (e.g. http://localhost:11434/v1).
	//   "ollama" — Ollama native /api/chat. No /v1 suffix needed.
	//     BaseURL is the Ollama root (e.g. http://localhost:11434).
	Provider string `mapstructure:"provider"`

	// Enabled activates the on-demand /ai-advice endpoint and (with ScoreEnabled)
	// the background performance-score job.
	Enabled bool `mapstructure:"enabled"`

	// BaseURL is the LLM endpoint. Format depends on the Provider:
	//   openai-compat: include /v1 suffix — http://localhost:3001/v1 (freellmapi),
	//                  http://ollama:11434/v1 (Ollama OpenAI compat)
	//   ollama:        Ollama root only — http://localhost:11434
	BaseURL string `mapstructure:"base_url"`

	// APIKey may be a direct value (only safe in an access-restricted config file)
	// or resolved from APIKeyEnv. When APIKey is set it takes precedence.
	APIKey    string `mapstructure:"api_key"`
	APIKeyEnv string `mapstructure:"api_key_env"` // default: DBCTL_AI_API_KEY

	// Model is the model name to request (e.g. "gemma3", "gpt-4o-mini").
	Model string `mapstructure:"model"`

	// MaxTokens caps the completion length (cost guard). Default: 4096.
	// Reasoning models (e.g. gemini-2.5-flash) spend part of this budget on
	// hidden thinking tokens, so a low cap silently truncates the visible reply.
	MaxTokens int `mapstructure:"max_tokens"`
	// Temperature controls determinism; advice wants low values. Default: 0.2.
	Temperature float64 `mapstructure:"temperature"`
	// Timeout bounds a single LLM call. Default: 60s.
	Timeout string `mapstructure:"timeout"`

	// ScoreEnabled turns on the scheduled performance-score job (SCHEDULER component).
	ScoreEnabled bool `mapstructure:"score_enabled"`
	// ScoreInterval is how often the score job re-scores each node. Default: 1h.
	ScoreInterval string `mapstructure:"score_interval"`
}

// ResolveAPIKey returns the LLM API key, preferring the direct value and falling
// back to the named env var (default DBCTL_AI_API_KEY). An empty result is valid:
// some local providers (e.g. Ollama) ignore the key, so the caller decides whether
// an empty key is acceptable.
func (a AIConfig) ResolveAPIKey() string {
	if a.APIKey != "" {
		return a.APIKey
	}
	envVar := a.APIKeyEnv
	if envVar == "" {
		envVar = "DBCTL_AI_API_KEY"
	}
	return os.Getenv(envVar)
}

// OIDCConfig configures Keycloak / OIDC SSO authentication.
type OIDCConfig struct {
	// Enabled activates the /auth/oidc/* endpoints and the SSO button in the UI.
	Enabled bool `mapstructure:"enabled"`

	// Issuer is the Keycloak realm URL.
	// Example: https://keycloak.example.com/realms/wallex
	Issuer string `mapstructure:"issuer"`

	// ClientID and ClientSecret identify this application in Keycloak.
	// ClientSecret may be a direct value (GitOps) or resolved from ClientSecretEnv.
	ClientID        string `mapstructure:"client_id"`
	ClientSecret    string `mapstructure:"client_secret"`
	ClientSecretEnv string `mapstructure:"client_secret_env"` // default: DBCTL_OIDC_CLIENT_SECRET

	// RedirectURI must exactly match the URI registered in Keycloak.
	// Must end with /api/v1/auth/oidc.
	RedirectURI string `mapstructure:"redirect_uri"`

	// Scopes to request from Keycloak. Default: openid email profile.
	Scopes []string `mapstructure:"scopes"`

	// RoleMappings maps Keycloak role names → dbctl role names.
	// Both realm roles and the client's resource roles are checked.
	// Example: {"dbctl-admin": "admin", "dbctl-dba": "dba"}
	RoleMappings map[string]string `mapstructure:"role_mappings"`

	// DefaultRole is assigned to OIDC users with no matching Keycloak role.
	// Default: viewer.
	DefaultRole string `mapstructure:"default_role"`

	// AutoProvision creates a dbctl account on first OIDC login.
	// When false (the default), accounts must be pre-created by an admin before
	// SSO works — this prevents any realm member from self-provisioning access.
	AutoProvision bool `mapstructure:"auto_provision"`
}

// AuditConfig controls the audit logging behaviour.
type AuditConfig struct {
	// Enabled toggles audit middleware (default: true).
	Enabled bool `mapstructure:"enabled"`
	// LogReads controls whether GET/HEAD requests are also audited (default: false).
	LogReads bool `mapstructure:"log_reads"`
	// RetentionDays is how long audit entries are kept in PostgreSQL (default: 90).
	RetentionDays int `mapstructure:"retention_days"`
}

// ReplicationConfig controls replication-management features.
type ReplicationConfig struct {
	// CheckpointEnabled registers the binlog_checkpoint SCHEDULER probe which
	// snapshots the master's GTID position every CheckpointInterval. Used for
	// GTID gap analysis during emergency failover. Default: true.
	CheckpointEnabled bool `mapstructure:"checkpoint_enabled"`

	// CheckpointInterval is how often the probe snapshots the master GTID.
	// Default: 60s. History is retained for 2 hours.
	CheckpointInterval string `mapstructure:"checkpoint_interval"`
}

// CollectorConfig configures the background metrics collector that snapshots
// MySQL metrics into PostgreSQL for trend analysis and the performance advisor.
type CollectorConfig struct {
	Enabled        bool   `mapstructure:"enabled"`         // default: true
	PollInterval   string `mapstructure:"poll_interval"`   // cluster_poll (status+metrics) cadence, default: 30s
	Interval       string `mapstructure:"interval"`        // slow-query cadence, default: 5m
	SchemaInterval string `mapstructure:"schema_interval"` // table-stat / index-usage cadence, default: 24h
	RetentionDays  int    `mapstructure:"retention_days"`  // default: 30

	// NodeConcurrency caps how many node collections run in parallel per cycle so
	// a slow/unreachable node only ties up one slot instead of stalling the whole
	// cycle. default: 8
	NodeConcurrency int `mapstructure:"node_concurrency"`

	// Seed cadences for the newer focused tasks (DB is source of truth after the
	// first seed; these only set the initial value).
	InnoDBInterval         string `mapstructure:"innodb_interval"`          // innodb_health, default: 30s
	LagInterval            string `mapstructure:"lag_interval"`             // replication_lag, default: 15s
	LongQueryInterval      string `mapstructure:"long_query_interval"`      // long_running_queries, default: 1m
	LockMonitorInterval    string `mapstructure:"lock_monitor_interval"`    // lock_monitor, default: 30s
	PMMInterval            string `mapstructure:"pmm_interval"`             // pmm_collector, default: 5m
	QueryAnalyticsInterval string `mapstructure:"query_analytics_interval"` // query_analytics, default: 5m
	CleanupInterval        string `mapstructure:"cleanup_interval"`         // cleanup tasks, default: 24h
	ReportInterval         string `mapstructure:"report_interval"`          // monthly_report, default: 720h

	// Thresholds.
	LagThresholdSeconds       int64 `mapstructure:"lag_threshold_seconds"`        // default: 30
	LongQueryThresholdSeconds int64 `mapstructure:"long_query_threshold_seconds"` // default: 10

	// RetentionPerType overrides RetentionDays for specific cleanup task keys.
	RetentionPerType map[string]int `mapstructure:"retention_per_type"`
}

// DatabaseConfig controls how dbctld connects to its internal PostgreSQL store.
type DatabaseConfig struct {
	Host    string `mapstructure:"host"`     // default: localhost
	Port    int    `mapstructure:"port"`     // default: 5432
	Name    string `mapstructure:"name"`     // default: dbctld
	SSLMode string `mapstructure:"ssl_mode"` // default: prefer

	// Direct credential values (GitOps-friendly). When set, UserEnvVar/PwdEnvVar are ignored.
	User     string `mapstructure:"user"`     // direct PostgreSQL user
	Password string `mapstructure:"password"` // direct PostgreSQL password

	// Env-var indirection (legacy / fallback). Names the env var holding the value.
	UserEnvVar string `mapstructure:"user_env_var"` // default: DBCTL_DB_USER
	PwdEnvVar  string `mapstructure:"pwd_env_var"`  // default: DBCTL_DB_PASSWORD

	// Connection pool bounds for the internal PostgreSQL store.
	MaxConns int32 `mapstructure:"max_conns"` // default: 25
	MinConns int32 `mapstructure:"min_conns"` // default: 2
}

// ToStoreConfig converts to the store package's DBConfig.
func (d DatabaseConfig) ToStoreConfig() store.DBConfig {
	return store.DBConfig{
		Host:       d.Host,
		Port:       d.Port,
		DBName:     d.Name,
		User:       d.User,
		Password:   d.Password,
		UserEnvVar: d.UserEnvVar,
		PwdEnvVar:  d.PwdEnvVar,
		SSLMode:    d.SSLMode,
		MaxConns:   d.MaxConns,
		MinConns:   d.MinConns,
	}
}

// VaultConfig controls HashiCorp Vault integration.
// All secrets (role IDs, tokens) come from env vars.
type VaultConfig struct {
	Enabled       bool        `mapstructure:"enabled"`
	Address       string      `mapstructure:"address"`
	TLSSkipVerify bool        `mapstructure:"tls_skip_verify"`
	Auth          VaultAuth   `mapstructure:"auth"`
	Database      VaultDBConf `mapstructure:"database"`
}

// VaultAuth holds Vault authentication configuration.
// AppRole is preferred; static token is the fallback.
type VaultAuth struct {
	// AppRole (preferred)
	RoleIDEnvVar   string `mapstructure:"role_id_env_var"`   // default: VAULT_ROLE_ID
	SecretIDEnvVar string `mapstructure:"secret_id_env_var"` // default: VAULT_SECRET_ID
	// Token fallback
	TokenEnvVar string `mapstructure:"token_env_var"` // default: VAULT_TOKEN
}

// VaultDBConf configures the Vault Database Secret Engine used for MySQL cluster creds.
type VaultDBConf struct {
	Mount string `mapstructure:"mount"` // default: database
}

// HasCredentials reports whether vault auth env vars are actually set in the
// environment. When false, calling NewClient will always fail — skip the attempt.
func (v VaultConfig) HasCredentials() bool {
	roleIDVar := v.Auth.RoleIDEnvVar
	if roleIDVar == "" {
		roleIDVar = "VAULT_ROLE_ID"
	}
	secretIDVar := v.Auth.SecretIDEnvVar
	if secretIDVar == "" {
		secretIDVar = "VAULT_SECRET_ID"
	}
	tokenVar := v.Auth.TokenEnvVar
	if tokenVar == "" {
		tokenVar = "VAULT_TOKEN"
	}
	hasAppRole := os.Getenv(roleIDVar) != "" && os.Getenv(secretIDVar) != ""
	hasToken := os.Getenv(tokenVar) != ""
	return hasAppRole || hasToken
}

// ToVaultConfig converts to the vault package's VaultConfig.
func (v VaultConfig) ToVaultConfig() vaultpkg.VaultConfig {
	return vaultpkg.VaultConfig{
		Address:       v.Address,
		TLSSkipVerify: v.TLSSkipVerify,
		Auth: vaultpkg.AuthConfig{
			RoleIDEnvVar:   v.Auth.RoleIDEnvVar,
			SecretIDEnvVar: v.Auth.SecretIDEnvVar,
			TokenEnvVar:    v.Auth.TokenEnvVar,
		},
		Database: vaultpkg.DBConfig{
			Mount: v.Database.Mount,
		},
	}
}

// CredentialConfig selects the credential backend for MySQL cluster credentials.
type CredentialConfig struct {
	// Backend: "store" (encrypted in PostgreSQL) | "vault_db_engine" (Vault DB SE)
	// Default: "store"
	Backend string `mapstructure:"backend"`

	// EncryptionKey is the 32-byte base64-encoded AES-256 key as a direct config value.
	// When set, EncryptionKeyEnv is ignored. Generate: openssl rand -base64 32
	// Required only for the store backend.
	EncryptionKey string `mapstructure:"encryption_key"`

	// EncryptionKeyEnv names the env var holding the base64-encoded AES key.
	// Used when EncryptionKey is empty. Default: DBCTL_ENCRYPTION_KEY
	EncryptionKeyEnv string `mapstructure:"encryption_key_env"`
}

// MySQLConnConfig holds MySQL connection parameters (timeouts, TLS).
// No usernames or passwords — those live per-cluster in the store.
type MySQLConnConfig struct {
	Port           int  `mapstructure:"port"`            // default: 3306
	ConnectTimeout int  `mapstructure:"connect_timeout"` // seconds, default: 5
	QueryTimeout   int  `mapstructure:"query_timeout"`   // seconds, default: 30
	TLSEnabled     bool `mapstructure:"tls_enabled"`     // default: false

	// Per-node connection pool bounds. With the connection-pool cache these caps
	// bound total live connections to each managed MySQL node across all
	// concurrent API requests (instead of one pool per request).
	MaxOpenConns       int `mapstructure:"max_open_conns"`         // default: 10
	MaxIdleConns       int `mapstructure:"max_idle_conns"`         // default: 5
	ConnMaxLifetimeSec int `mapstructure:"conn_max_lifetime_sec"`  // default: 300
	ConnMaxIdleTimeSec int `mapstructure:"conn_max_idle_time_sec"` // default: 90
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Listen string `mapstructure:"listen"`  // default: 0.0.0.0:8081
	APIKey string `mapstructure:"api_key"` // REQUIRED machine API key (X-API-Key)

	// APIKeyRole scopes the X-API-Key machine principal to a role. Default:
	// "admin" (backward compatible). Narrow it to least privilege — e.g.
	// "viewer" for a monitoring key — so a leaked key cannot mutate clusters.
	APIKeyRole string `mapstructure:"api_key_role"`
	// APIKeyClusters scopes the X-API-Key principal to named clusters.
	// Default: ["*"] (all clusters). Set explicit cluster names to restrict.
	APIKeyClusters []string `mapstructure:"api_key_clusters"`

	// JWTSecret signs and verifies user access tokens (HS256). Set via
	// DBCTL_SERVER_JWT_SECRET. When empty a random secret is generated at
	// startup — interactive sessions then survive only until the next restart.
	JWTSecret string `mapstructure:"jwt_secret"`

	// BootstrapAdminUsername is the username of the auto-created initial admin
	// when the user table is empty. Default: "admin".
	BootstrapAdminUsername string `mapstructure:"bootstrap_admin_username"`

	// SessionIdleTimeout is the session idle timeout (a Go duration string, e.g.
	// "8h", "30m"). The refresh token is rotated with this TTL on every use, so a
	// session expires after this much inactivity. Default: "8h".
	SessionIdleTimeout string `mapstructure:"session_idle_timeout"`

	// TLSEnabled activates in-process HTTPS (TLS 1.3 minimum). When true and
	// TLSCertFile/TLSKeyFile are not set, a self-signed certificate is generated
	// automatically and stored in TLSAutoCertDir. Leave false when TLS is
	// terminated by a fronting proxy (nginx).
	TLSEnabled  bool   `mapstructure:"tls_enabled"`
	TLSCertFile string `mapstructure:"tls_cert_file"`
	TLSKeyFile  string `mapstructure:"tls_key_file"`
	// TLSAutoCertDir is where auto-generated self-signed certs are stored.
	// Default: "./tls" (relative to CWD). Override via DBCTL_SERVER_TLS_AUTO_CERT_DIR.
	TLSAutoCertDir string `mapstructure:"tls_auto_cert_dir"`

	// AllowedOrigins is the CORS allow-list. Empty means same-origin only.
	AllowedOrigins []string `mapstructure:"allowed_origins"`

	// RateLimitRPS / RateLimitBurst bound requests per authenticated principal
	// (username), falling back to client IP for unauthenticated requests. 0
	// disables.
	RateLimitRPS   float64 `mapstructure:"rate_limit_rps"`   // default: 50
	RateLimitBurst int     `mapstructure:"rate_limit_burst"` // default: 100

	// PprofEnabled exposes Go runtime profiling (net/http/pprof) on PprofListen.
	// Default off. The listener is bound to localhost only so profiles are never
	// reachable off-host — intended for load testing and debugging.
	PprofEnabled bool   `mapstructure:"pprof_enabled"` // default: false
	PprofListen  string `mapstructure:"pprof_listen"`  // default: 127.0.0.1:6060

	// WriteMode controls whether write/admin MySQL operations are permitted.
	// Set to false to put the server into read-only monitoring mode — all
	// non-GET API requests that modify MySQL state are rejected with 403.
	// Requires restart to change. Default: true.
	WriteMode bool `mapstructure:"write_mode"`
}

// LogConfig configures structured log output.
type LogConfig struct {
	Level  string `mapstructure:"level"`  // debug | info | warn | error
	Format string `mapstructure:"format"` // console | json
	File   string `mapstructure:"file"`
}

func defaults() {
	viper.SetDefault("server.write_mode", true)
	viper.SetDefault("observability.enabled", true)
	viper.SetDefault("alerting.enabled", false)
	viper.SetDefault("alerting.evaluator_interval", "60s")
	viper.SetDefault("alerting.smtp_port", 587)
	viper.SetDefault("alerting.smtp_username_env", "DBCTL_ALERT_SMTP_USERNAME")
	viper.SetDefault("alerting.smtp_password_env", "DBCTL_ALERT_SMTP_PASSWORD")
	viper.SetDefault("incidents.enabled", false)
	viper.SetDefault("proxy.enabled", false)
	viper.SetDefault("proxy.kind", "proxysql")
	viper.SetDefault("backups.enabled", false)
	viper.SetDefault("node_lifecycle.enabled", false)
	viper.SetDefault("agent.enabled", false)
	viper.SetDefault("governance.enabled", false)
	viper.SetDefault("oidc.enabled", false)
	viper.SetDefault("oidc.scopes", []string{"openid", "email", "profile"})
	viper.SetDefault("oidc.default_role", "viewer")
	// Secure by default: an admin must opt in to auto-provisioning. Otherwise any
	// member of the Keycloak realm could mint a dbctl account on first SSO login.
	viper.SetDefault("oidc.auto_provision", false)
	viper.SetDefault("oidc.client_secret_env", "DBCTL_OIDC_CLIENT_SECRET")
	viper.SetDefault("database.host", "localhost")
	viper.SetDefault("database.port", 5432)
	viper.SetDefault("database.name", "dbctld")
	viper.SetDefault("database.user_env_var", "DBCTL_DB_USER")
	viper.SetDefault("database.pwd_env_var", "DBCTL_DB_PASSWORD")
	viper.SetDefault("database.ssl_mode", "prefer")
	viper.SetDefault("database.max_conns", 25)
	viper.SetDefault("database.min_conns", 2)

	viper.SetDefault("vault.enabled", false)
	viper.SetDefault("vault.address", "https://127.0.0.1:8200")
	viper.SetDefault("vault.tls_skip_verify", false)
	viper.SetDefault("vault.auth.role_id_env_var", "VAULT_ROLE_ID")
	viper.SetDefault("vault.auth.secret_id_env_var", "VAULT_SECRET_ID")
	viper.SetDefault("vault.auth.token_env_var", "VAULT_TOKEN")
	viper.SetDefault("vault.database.mount", "database")

	viper.SetDefault("credentials.backend", "store")
	viper.SetDefault("credentials.encryption_key_env", "DBCTL_ENCRYPTION_KEY")

	viper.SetDefault("mysql.port", 3306)
	viper.SetDefault("mysql.connect_timeout", 5)
	viper.SetDefault("mysql.query_timeout", 30)
	viper.SetDefault("mysql.tls_enabled", false)
	viper.SetDefault("mysql.max_open_conns", 10)
	viper.SetDefault("mysql.max_idle_conns", 5)
	viper.SetDefault("mysql.conn_max_lifetime_sec", 300)
	viper.SetDefault("mysql.conn_max_idle_time_sec", 90)

	viper.SetDefault("server.listen", "0.0.0.0:8081")
	viper.SetDefault("server.api_key", "")
	viper.SetDefault("server.api_key_role", "admin")
	viper.SetDefault("server.api_key_clusters", []string{"*"})
	viper.SetDefault("server.tls_enabled", false)
	viper.SetDefault("server.tls_auto_cert_dir", "./tls")
	viper.SetDefault("server.bootstrap_admin_username", "admin")
	viper.SetDefault("server.session_idle_timeout", "8h")
	viper.SetDefault("server.rate_limit_rps", 50)
	viper.SetDefault("server.rate_limit_burst", 100)
	viper.SetDefault("server.pprof_enabled", false)
	viper.SetDefault("server.pprof_listen", "127.0.0.1:6060")

	viper.SetDefault("log.level", "info")
	viper.SetDefault("log.format", "console")

	viper.SetDefault("audit.enabled", true)
	viper.SetDefault("audit.log_reads", false)
	viper.SetDefault("audit.retention_days", 90)

	viper.SetDefault("collector.enabled", true)
	viper.SetDefault("collector.poll_interval", "30s")
	viper.SetDefault("collector.interval", "5m")
	viper.SetDefault("collector.schema_interval", "24h")
	viper.SetDefault("collector.retention_days", 30)
	viper.SetDefault("collector.node_concurrency", 8)

	viper.SetDefault("ai.provider", "openai-compat")
	viper.SetDefault("ai.enabled", false)
	viper.SetDefault("ai.api_key_env", "DBCTL_AI_API_KEY")
	viper.SetDefault("ai.max_tokens", 4096)
	viper.SetDefault("ai.temperature", 0.2)
	viper.SetDefault("ai.timeout", "120s")
	viper.SetDefault("ai.score_enabled", false)
	viper.SetDefault("ai.score_interval", "1h")

	viper.SetDefault("anomaly.enabled", true)
	viper.SetDefault("anomaly.scan_interval", "10m")
	viper.SetDefault("anomaly.baseline_days", 14)
	viper.SetDefault("anomaly.assess_enabled", true)
	viper.SetDefault("anomaly.assess_cooldown", "30m")
}

// Load reads config from the given YAML file (and DBCTL_* env overrides) and validates it.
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
	if cfg.MySQL.Port <= 0 || cfg.MySQL.Port > 65535 {
		return fmt.Errorf("mysql.port must be 1-65535, got %d", cfg.MySQL.Port)
	}
	if cfg.Vault.Enabled && cfg.Vault.Address == "" {
		return fmt.Errorf("vault.address must be set when vault.enabled = true")
	}
	switch cfg.Server.APIKeyRole {
	case "", "viewer", "operator", "dba", "admin":
		// ok ("" defaults to admin in the middleware)
	default:
		return fmt.Errorf("server.api_key_role must be one of viewer|operator|dba|admin, got %q", cfg.Server.APIKeyRole)
	}
	if cfg.Server.SessionIdleTimeout != "" {
		d, err := time.ParseDuration(cfg.Server.SessionIdleTimeout)
		if err != nil {
			return fmt.Errorf("server.session_idle_timeout %q is not a valid duration: %w", cfg.Server.SessionIdleTimeout, err)
		}
		// Must outlast the access token, otherwise the session can never refresh.
		if d < 15*time.Minute {
			return fmt.Errorf("server.session_idle_timeout must be at least 15m (the access-token lifetime), got %s", d)
		}
	}
	switch strings.ToLower(cfg.Proxy.Kind) {
	case "", "proxysql", "haproxy", "mixed":
		// valid
	default:
		return fmt.Errorf("proxy.kind must be one of proxysql|haproxy|mixed, got %q", cfg.Proxy.Kind)
	}
	if cfg.OIDC.Enabled {
		if cfg.OIDC.Issuer == "" {
			return fmt.Errorf("oidc.issuer is required when oidc.enabled = true")
		}
		if cfg.OIDC.ClientID == "" {
			return fmt.Errorf("oidc.client_id is required when oidc.enabled = true")
		}
		if cfg.OIDC.RedirectURI == "" {
			return fmt.Errorf("oidc.redirect_uri is required when oidc.enabled = true")
		}
	}
	if cfg.AI.Enabled {
		switch strings.ToLower(cfg.AI.Provider) {
		case "", "openai-compat", "openai", "ollama":
			// valid
		default:
			return fmt.Errorf("ai.provider %q is not supported — use openai-compat or ollama", cfg.AI.Provider)
		}
		if cfg.AI.BaseURL == "" {
			hint := "http://localhost:3001/v1 (freellmapi) or http://localhost:11434/v1 (Ollama openai-compat) or http://localhost:11434 (ollama provider)"
			return fmt.Errorf("ai.base_url is required when ai.enabled = true (e.g. %s)", hint)
		}
		if cfg.AI.Model == "" {
			return fmt.Errorf("ai.model is required when ai.enabled = true")
		}
		if cfg.AI.Timeout != "" {
			if _, err := time.ParseDuration(cfg.AI.Timeout); err != nil {
				return fmt.Errorf("ai.timeout %q is not a valid duration: %w", cfg.AI.Timeout, err)
			}
		}
		if cfg.AI.ScoreEnabled && cfg.AI.ScoreInterval != "" {
			if _, err := time.ParseDuration(cfg.AI.ScoreInterval); err != nil {
				return fmt.Errorf("ai.score_interval %q is not a valid duration: %w", cfg.AI.ScoreInterval, err)
			}
		}
	}
	return nil
}
