package store

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// CredBackend identifies how MySQL credentials are stored for a cluster.
type CredBackend string

const (
	CredBackendStore   CredBackend = "store"           // AES-256-GCM encrypted in PostgreSQL
	CredBackendVaultDB CredBackend = "vault_db_engine" // Vault Database Secret Engine roles
)

// Cluster is the central config entity — topology + credential metadata.
// Passwords are never stored in plaintext; see CredBackend.
type Cluster struct {
	ID              uuid.UUID   `json:"id"`
	Name            string      `json:"name"`
	InstanceName    string      `json:"instance_name"`
	MySQLPort       int         `json:"mysql_port"`
	ReplicationUser string      `json:"replication_user"`
	ManagementUser  string      `json:"management_user"`
	MonitorUser     string      `json:"monitor_user,omitempty"`
	CredBackend     CredBackend `json:"cred_backend"`
	VaultDBReplRole string      `json:"vault_db_repl_role,omitempty"`
	VaultDBMgmtRole string      `json:"vault_db_mgmt_role,omitempty"`
	Nodes           []*Node     `json:"nodes,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// Node is a single MySQL host within a cluster.
type Node struct {
	ID                   uuid.UUID `json:"id"`
	ClusterID            uuid.UUID `json:"cluster_id"`
	Hostname             string    `json:"hostname"`
	Host                 string    `json:"host"`
	Port                 int       `json:"port"`
	SSHPort              int       `json:"ssh_port"`
	ProxySQLReaderWeight int       `json:"proxysql_reader_weight"`
	IsBackupNode         bool      `json:"is_backup_node"`
	IsDataNode           bool      `json:"is_data_node"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// ClusterSummary is the lightweight form used in list responses.
type ClusterSummary struct {
	ID              uuid.UUID   `json:"id"`
	Name            string      `json:"name"`
	InstanceName    string      `json:"instance_name"`
	NodeCount       int         `json:"node_count"`
	ReplicationUser string      `json:"replication_user"`
	CredBackend     CredBackend `json:"cred_backend"`
	CreatedAt       time.Time   `json:"created_at"`
}

// CreateClusterInput holds fields required to create a cluster.
type CreateClusterInput struct {
	Name            string
	InstanceName    string
	MySQLPort       int
	ReplicationUser string
	ManagementUser  string
	MonitorUser     string
	CredBackend     CredBackend
	VaultDBReplRole string
	VaultDBMgmtRole string
}

// UpdateClusterInput holds updatable cluster fields; zero values are ignored.
type UpdateClusterInput struct {
	InstanceName    *string
	MySQLPort       *int
	ReplicationUser *string
	ManagementUser  *string
	MonitorUser     *string
	CredBackend     *CredBackend
	VaultDBReplRole *string
	VaultDBMgmtRole *string
}

// NodeInput holds fields for creating or updating a node.
type NodeInput struct {
	Hostname             string
	Host                 string
	Port                 int
	SSHPort              int
	ProxySQLReaderWeight int
	IsBackupNode         bool
	IsDataNode           bool
}

// VariableChange represents a single SET GLOBAL operation audit trail entry.
type VariableChange struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	VariableName string    `json:"variable_name"`
	OldValue     *string   `json:"old_value"`
	NewValue     string    `json:"new_value"`
	ChangedBy    string    `json:"changed_by"`
	ChangedAt    time.Time `json:"changed_at"`
}

// TableStatSnapshot is a point-in-time capture of a single table's size/row
// metrics, used for growth-trend analysis and the performance advisor.
type TableStatSnapshot struct {
	ID            int64     `json:"id"`
	ClusterName   string    `json:"cluster_name"`
	NodeHostname  string    `json:"node_hostname"`
	SchemaName    string    `json:"schema_name"`
	TableName     string    `json:"table_name"`
	CapturedAt    time.Time `json:"captured_at"`
	Engine        *string   `json:"engine"`
	RowCount      *int64    `json:"row_count"`
	AvgRowLength  *int64    `json:"avg_row_length"`
	DataLength    *int64    `json:"data_length"`
	IndexLength   *int64    `json:"index_length"`
	DataFree      *int64    `json:"data_free"`
	AutoIncrement *int64    `json:"auto_increment"`
}

// SlowQuerySnapshot represents a periodic snapshot of slow query digest data from performance_schema.
type SlowQuerySnapshot struct {
	ID              int64     `json:"id"`
	ClusterName     string    `json:"cluster_name"`
	NodeHostname    string    `json:"node_hostname"`
	SnapshotAt      time.Time `json:"snapshot_at"`
	Digest          string    `json:"digest"`
	SchemaName      *string   `json:"schema_name"`
	QuerySample     *string   `json:"query_sample"`
	ExecCount       *int64    `json:"exec_count"`
	TotalLatencyMs  *float64  `json:"total_latency_ms"`
	AvgLatencyMs    *float64  `json:"avg_latency_ms"`
	MaxLatencyMs    *float64  `json:"max_latency_ms"`
	AvgRowsExamined *float64  `json:"avg_rows_examined"`
	AvgRowsSent     *float64  `json:"avg_rows_sent"`
	// "Missing index" signals recorded by performance_schema (nullable on older snapshots).
	SumNoIndexUsed     *int64 `json:"sum_no_index_used"`
	SumNoGoodIndexUsed *int64 `json:"sum_no_good_index_used"`
}

// SlowQueryInsight is a dashboard-ready latest slow-query digest row.
type SlowQueryInsight struct {
	ClusterName        string    `json:"cluster_name"`
	NodeHostname       string    `json:"node_hostname"`
	SnapshotAt         time.Time `json:"snapshot_at"`
	Digest             string    `json:"digest"`
	SchemaName         *string   `json:"schema_name,omitempty"`
	QuerySample        *string   `json:"query_sample,omitempty"`
	ExecCount          *int64    `json:"exec_count,omitempty"`
	TotalLatencyMs     *float64  `json:"total_latency_ms,omitempty"`
	AvgLatencyMs       *float64  `json:"avg_latency_ms,omitempty"`
	MaxLatencyMs       *float64  `json:"max_latency_ms,omitempty"`
	AvgRowsExamined    *float64  `json:"avg_rows_examined,omitempty"`
	AvgRowsSent        *float64  `json:"avg_rows_sent,omitempty"`
	SumNoIndexUsed     *int64    `json:"sum_no_index_used,omitempty"`
	SumNoGoodIndexUsed *int64    `json:"sum_no_good_index_used,omitempty"`
}

// TableGrowthInsight is a dashboard-ready growth delta for one table on one node.
type TableGrowthInsight struct {
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	SchemaName   string    `json:"schema_name"`
	TableName    string    `json:"table_name"`
	FirstSeenAt  time.Time `json:"first_seen_at"`
	LastSeenAt   time.Time `json:"last_seen_at"`
	FirstBytes   int64     `json:"first_bytes"`
	LastBytes    int64     `json:"last_bytes"`
	GrowthBytes  int64     `json:"growth_bytes"`
	FirstRows    *int64    `json:"first_rows,omitempty"`
	LastRows     *int64    `json:"last_rows,omitempty"`
	GrowthRows   *int64    `json:"growth_rows,omitempty"`
}

// TableGrowthInsightCoverage explains why growth dashboard can be empty.
type TableGrowthInsightCoverage struct {
	SampleCount   int64      `json:"sample_count"`
	TableCount    int64      `json:"table_count"`
	LastSampleAt  *time.Time `json:"last_sample_at,omitempty"`
	LastProbeAt   *time.Time `json:"last_probe_at,omitempty"`
	LatestRunRows *int64     `json:"latest_run_rows,omitempty"`
}

// IndexUsageSnapshot is a point-in-time capture of a single index's read/write
// counters from performance_schema.table_io_waits_summary_by_index_usage, used to
// detect unused and write-only indexes over time.
type IndexUsageSnapshot struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	SchemaName   string    `json:"schema_name"`
	TableName    string    `json:"table_name"`
	IndexName    string    `json:"index_name"`
	CapturedAt   time.Time `json:"captured_at"`
	RowsRead     *int64    `json:"rows_read"`
	RowsInserted *int64    `json:"rows_inserted"`
	RowsUpdated  *int64    `json:"rows_updated"`
	RowsDeleted  *int64    `json:"rows_deleted"`
}

// NodeStatusSample is a point-in-time capture of a node's replication/role status,
// produced by the cluster_poll scheduler probe so the UI can render cluster status
// from PostgreSQL instead of querying MySQL live.
type NodeStatusSample struct {
	ClusterName   string    `json:"cluster_name"`
	NodeHostname  string    `json:"node_hostname"`
	CapturedAt    time.Time `json:"captured_at"`
	Reachable     bool      `json:"reachable"`
	Role          *string   `json:"role"`
	IsMaster      bool      `json:"is_master"`
	ServerVersion *string   `json:"server_version"`
	SecondsBehind *int64    `json:"seconds_behind"` // nil for masters; -1 = not connected
	IORunning     *string   `json:"io_running"`
	SQLRunning    *string   `json:"sql_running"`
	GTIDExecuted  *string   `json:"gtid_executed"`
	ConnectError  *string   `json:"connect_error"`
}

// MetricsSample is a point-in-time capture of a node's SHOW GLOBAL STATUS counters,
// produced by the cluster_poll scheduler probe.
type MetricsSample struct {
	ClusterName      string    `json:"cluster_name"`
	NodeHostname     string    `json:"node_hostname"`
	CapturedAt       time.Time `json:"captured_at"`
	Uptime           *int64    `json:"uptime"`
	ThreadsConnected *int64    `json:"threads_connected"`
	ThreadsRunning   *int64    `json:"threads_running"`
	Questions        *int64    `json:"questions"`
	SlowQueries      *int64    `json:"slow_queries"`
	QPS              *float64  `json:"qps"`
}

// ScheduledRun is one execution of a recurring scheduler probe, surfaced in the
// Jobs UI alongside one-shot jobs.
type ScheduledRun struct {
	ID           int64      `json:"id"`
	ProbeKey     string     `json:"probe_key"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Status       string     `json:"status"`
	ClustersSeen int        `json:"clusters_seen"`
	NodesSeen    int        `json:"nodes_seen"`
	RowsWritten  int64      `json:"rows_written"`
	ErrorMsg     *string    `json:"error_msg"`
	LogOutput    *string    `json:"log_output,omitempty"`
}

// PMMSample holds one snapshot of PMM-sourced host metrics for a node,
// collected by the pmm_collector scheduled probe.
type PMMSample struct {
	ClusterName        string    `json:"cluster_name"`
	NodeHostname       string    `json:"node_hostname"`
	CapturedAt         time.Time `json:"captured_at"`
	QPS                *float64  `json:"qps"`
	ThreadsRunning     *float64  `json:"threads_running"`
	BufferPoolHitRatio *float64  `json:"buffer_pool_hit_ratio"`
	CPUBusy            *float64  `json:"cpu_busy"`
	MemUsed            *float64  `json:"mem_used"`
	DiskIOUtil         *float64  `json:"disk_io_util"`
}

// AppSettings holds application-level configuration (single row). The PMM
// password is never included here in plaintext when crossing the API boundary.
type AppSettings struct {
	PMMEnabled       bool   `json:"pmm_enabled"`
	PMMAddress       string `json:"pmm_address"`
	PMMUsername      string `json:"pmm_username"`
	PMMPasswordEnc   []byte `json:"-"`
	PMMTLSSkipVerify bool   `json:"pmm_tls_skip_verify"`
	// PMMAnalyzerEnabled turns on PMM-sourced enrichment of advisor findings.
	PMMAnalyzerEnabled bool `json:"pmm_analyzer_enabled"`
	// PMMLookbackDays is the window (in days) the analyzer aggregates PMM metrics over.
	PMMLookbackDays int `json:"pmm_lookback_days"`
	// AnalyzerDisabled lists advisor analyzer keys (== recommendation categories) the
	// operator has switched off, so individual checks can be decoupled and silenced.
	AnalyzerDisabled []string `json:"analyzer_disabled"`
	// ModuleSettings holds panel-managed rollout settings for dbctl ecosystem
	// modules. The config file remains a bootstrap/default source.
	ModuleSettings json.RawMessage `json:"module_settings"`
}

type FeatureToggle struct {
	Enabled bool `json:"enabled"`
}

type AlertingModuleSettings struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
}

type ProxyModuleSettings struct {
	Enabled bool   `json:"enabled"`
	Kind    string `json:"kind"`
}

type ModuleSettings struct {
	Observability FeatureToggle          `json:"observability"`
	Alerting      AlertingModuleSettings `json:"alerting"`
	Incidents     FeatureToggle          `json:"incidents"`
	Proxy         ProxyModuleSettings    `json:"proxy"`
	Backups       FeatureToggle          `json:"backups"`
	NodeLifecycle FeatureToggle          `json:"node_lifecycle"`
	Agent         FeatureToggle          `json:"agent"`
	Governance    FeatureToggle          `json:"governance"`
}

func DefaultModuleSettings() ModuleSettings {
	return ModuleSettings{
		Observability: FeatureToggle{Enabled: true},
		Alerting:      AlertingModuleSettings{Mode: "reports"},
		Proxy:         ProxyModuleSettings{Kind: "proxysql"},
	}
}

func ParseModuleSettings(raw json.RawMessage) (ModuleSettings, error) {
	settings := DefaultModuleSettings()
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return ModuleSettings{}, err
		}
	}
	settings = NormalizeModuleSettings(settings)
	if err := ValidateModuleSettings(settings); err != nil {
		return ModuleSettings{}, err
	}
	return settings, nil
}

func NormalizeModuleSettings(settings ModuleSettings) ModuleSettings {
	if settings.Alerting.Mode == "" {
		settings.Alerting.Mode = "reports"
	}
	if settings.Proxy.Kind == "" {
		settings.Proxy.Kind = "proxysql"
	}
	return settings
}

func ValidateModuleSettings(settings ModuleSettings) error {
	switch settings.Alerting.Mode {
	case "reports":
	default:
		return ErrInvalidModuleSettings
	}
	switch settings.Proxy.Kind {
	case "proxysql", "haproxy", "mixed":
	default:
		return ErrInvalidModuleSettings
	}
	return nil
}

var ErrInvalidModuleSettings = errors.New("invalid module settings")

func (m ModuleSettings) FeatureMap() map[string]bool {
	return map[string]bool{
		"observability":  m.Observability.Enabled,
		"alerting":       m.Alerting.Enabled,
		"incidents":      m.Incidents.Enabled,
		"proxy":          m.Proxy.Enabled,
		"backups":        m.Backups.Enabled,
		"node_lifecycle": m.NodeLifecycle.Enabled,
		"agent":          m.Agent.Enabled,
		"governance":     m.Governance.Enabled,
	}
}

// ScheduledTaskDefinition is the persisted configuration for one scheduler probe.
// Seeded on daemon start; the UI can update enabled/interval_seconds.
type ScheduledTaskDefinition struct {
	ProbeKey           string     `json:"probe_key"`
	DisplayName        string     `json:"display_name"`
	Description        string     `json:"description"`
	TaskType           string     `json:"task_type"` // collection | cleanup | report | monitoring
	Enabled            bool       `json:"enabled"`
	IntervalSeconds    int        `json:"interval_seconds"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	TriggerRequestedAt *time.Time `json:"trigger_requested_at,omitempty"`
	// Enriched at read time — not persisted.
	LastRun   *ScheduledRun `json:"last_run,omitempty"`
	NextRunAt *time.Time    `json:"next_run_at,omitempty"`
	Status    string        `json:"status,omitempty"` // waiting | running | disabled | error
}

// InnoDBSample is a point-in-time capture of InnoDB buffer-pool and row-operation
// counters from SHOW GLOBAL STATUS, produced by the innodb_health probe.
type InnoDBSample struct {
	ClusterName          string    `json:"cluster_name"`
	NodeHostname         string    `json:"node_hostname"`
	CapturedAt           time.Time `json:"captured_at"`
	BufferPoolPagesTotal *int64    `json:"buffer_pool_pages_total"`
	BufferPoolPagesData  *int64    `json:"buffer_pool_pages_data"`
	BufferPoolPagesFree  *int64    `json:"buffer_pool_pages_free"`
	BufferPoolHitRatio   *float64  `json:"buffer_pool_hit_ratio"`
	RowsRead             *int64    `json:"rows_read"`
	RowsInserted         *int64    `json:"rows_inserted"`
	RowsUpdated          *int64    `json:"rows_updated"`
	RowsDeleted          *int64    `json:"rows_deleted"`
	Deadlocks            *int64    `json:"deadlocks"`
}

// LockWait describes a single blocker→waiter relationship captured by the lock_monitor probe.
type LockWait struct {
	BlockerPID   int64  `json:"blocker_pid"`
	WaiterPID    int64  `json:"waiter_pid"`
	Schema       string `json:"schema"`
	Table        string `json:"table"`
	LockType     string `json:"lock_type"`
	LockMode     string `json:"lock_mode"`
	BlockerQuery string `json:"blocker_query"`
	WaiterQuery  string `json:"waiter_query"`
	WaitAgeSec   int    `json:"wait_age_sec"`
}

// LockSnapshot is a point-in-time capture of lock wait state from a MySQL node,
// produced by the lock_monitor probe every 30s.
type LockSnapshot struct {
	ClusterName    string     `json:"cluster_name"`
	NodeHostname   string     `json:"node_hostname"`
	CapturedAt     time.Time  `json:"captured_at"`
	DeadlocksDelta *int64     `json:"deadlocks_delta"`
	ActiveTrx      *int       `json:"active_trx"`
	BlockedTrx     *int       `json:"blocked_trx"`
	MaxWaitAgeSec  *int       `json:"max_wait_age_sec"`
	LockWaits      []LockWait `json:"lock_waits"`
}

// LongRunningQuerySnapshot is one processlist entry that exceeded the duration
// threshold at capture time, recorded by the long_running_queries probe.
type LongRunningQuerySnapshot struct {
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	CapturedAt   time.Time `json:"captured_at"`
	ProcessID    int64     `json:"process_id"`
	DBUser       *string   `json:"db_user"`
	DBName       *string   `json:"db_name"`
	Command      *string   `json:"command"`
	TimeSec      *int64    `json:"time_sec"`
	State        *string   `json:"state"`
	Info         *string   `json:"info"`
	RowsExamined *int64    `json:"rows_examined"`
	RowsSent     *int64    `json:"rows_sent"`
}

// Report is a generated periodic or manual report. Payload holds the aggregated
// sections as raw JSON so report content can evolve without schema changes.
type Report struct {
	ID          int64      `json:"id"`
	ClusterName string     `json:"cluster_name"`
	ReportType  string     `json:"report_type"`
	PeriodStart *time.Time `json:"period_start"`
	PeriodEnd   *time.Time `json:"period_end"`
	GeneratedAt time.Time  `json:"generated_at"`
	// Payload is stored as JSONB and emitted as a raw JSON object (not base64).
	Payload json.RawMessage `json:"payload"`
}

// AlertContactPoint is a beta notification endpoint for alert delivery.
type AlertContactPoint struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"` // email | webhook | mattermost
	Config    json.RawMessage `json:"config"`
	SecretEnc []byte          `json:"-"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// AlertRule defines one beta alert evaluation rule.
type AlertRule struct {
	ID              uuid.UUID       `json:"id"`
	ClusterName     string          `json:"cluster_name"`
	Name            string          `json:"name"`
	RuleType        string          `json:"rule_type"`
	Source          string          `json:"source"`
	MetricKey       string          `json:"metric_key"`
	Operator        string          `json:"operator"`
	Threshold       *float64        `json:"threshold,omitempty"`
	DurationSeconds int             `json:"duration_seconds"`
	Severity        string          `json:"severity"`
	WindowSeconds   int             `json:"window_seconds"`
	Labels          json.RawMessage `json:"labels"`
	ContactPointIDs []uuid.UUID     `json:"contact_point_ids"`
	Enabled         bool            `json:"enabled"`
	Beta            bool            `json:"beta"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// AlertEvent is one firing/resolved lifecycle for an alert rule.
type AlertEvent struct {
	ID           uuid.UUID       `json:"id"`
	RuleID       uuid.UUID       `json:"rule_id"`
	ClusterName  string          `json:"cluster_name"`
	DedupeKey    string          `json:"dedupe_key"`
	Status       string          `json:"status"`
	Severity     string          `json:"severity"`
	CurrentValue *float64        `json:"current_value,omitempty"`
	Threshold    *float64        `json:"threshold,omitempty"`
	Message      string          `json:"message"`
	FirstSeenAt  time.Time       `json:"first_seen_at"`
	LastSeenAt   time.Time       `json:"last_seen_at"`
	ResolvedAt   *time.Time      `json:"resolved_at,omitempty"`
	Payload      json.RawMessage `json:"payload"`
}

// AlertNotification records one delivery attempt to one contact point.
type AlertNotification struct {
	ID             uuid.UUID  `json:"id"`
	EventID        *uuid.UUID `json:"event_id,omitempty"`
	RuleID         *uuid.UUID `json:"rule_id,omitempty"`
	ContactPointID *uuid.UUID `json:"contact_point_id,omitempty"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	LastError      string     `json:"last_error"`
	Response       string     `json:"response"`
	SentAt         *time.Time `json:"sent_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// QueryDigestMetric is one delta-based bucket row for a single query digest,
// written by the query_analytics probe each collection cycle.
// Each row represents the INCREMENT of perf_schema counters since the previous run.
type QueryDigestMetric struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	CollectedAt  time.Time `json:"collected_at"`
	PeriodSec    int       `json:"period_sec"`
	Digest       string    `json:"digest"`
	SchemaName   *string   `json:"schema_name"`
	QuerySample  *string   `json:"query_sample"`
	QueryCount   int64     `json:"query_count"`
	QueryTimeMs  float64   `json:"query_time_ms"`
	QueryTimeAvg float64   `json:"query_time_avg"`
	QueryTimeMax float64   `json:"query_time_max"`
	LockTimeMs   float64   `json:"lock_time_ms"`
	RowsSent     int64     `json:"rows_sent"`
	RowsExamined int64     `json:"rows_examined"`
	RowsAffected int64     `json:"rows_affected"`
	NoIndexUsed  int64     `json:"no_index_used"`
}

// QueryUserMetric is one delta-based bucket row for a MySQL user,
// written by the query_analytics probe each collection cycle.
type QueryUserMetric struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	CollectedAt  time.Time `json:"collected_at"`
	UserName     string    `json:"user_name"`
	QueryCount   int64     `json:"query_count"`
	QueryTimeMs  float64   `json:"query_time_ms"`
	LockTimeMs   float64   `json:"lock_time_ms"`
	RowsSent     int64     `json:"rows_sent"`
	RowsExamined int64     `json:"rows_examined"`
	RowsAffected int64     `json:"rows_affected"`
}

// QueryDigestSummary is the aggregated view of a query digest over a time window,
// returned by SumQueryDigestMetrics. Not persisted — computed at query time.
type QueryDigestSummary struct {
	Digest         string  `json:"digest"`
	SchemaName     string  `json:"schema_name"`
	QuerySample    string  `json:"query_sample"`
	QueryCount     int64   `json:"query_count"`
	QueryTimeMs    float64 `json:"query_time_ms"`
	QueryTimeAvgMs float64 `json:"query_time_avg_ms"`
	QueryTimeMaxMs float64 `json:"query_time_max_ms"`
	LockTimeMs     float64 `json:"lock_time_ms"`
	RowsSent       int64   `json:"rows_sent"`
	RowsExamined   int64   `json:"rows_examined"`
	RowsAffected   int64   `json:"rows_affected"`
	NoIndexUsed    int64   `json:"no_index_used"`
	QueryTimePct   float64 `json:"query_time_pct"`
	// StmtType is the statement class (select/insert/update/delete/ddl/other) derived
	// from QuerySample at read time. Not persisted; populated by the handler.
	StmtType string `json:"stmt_type"`
}

// QueryDBSummary is the per-schema aggregation of query metrics over a time window.
type QueryDBSummary struct {
	SchemaName   string  `json:"schema_name"`
	QueryCount   int64   `json:"query_count"`
	QueryTimeMs  float64 `json:"query_time_ms"`
	LockTimeMs   float64 `json:"lock_time_ms"`
	RowsSent     int64   `json:"rows_sent"`
	RowsExamined int64   `json:"rows_examined"`
	RowsAffected int64   `json:"rows_affected"`
	QueryTimePct float64 `json:"query_time_pct"`
}

// QueryUserSummary is the per-user aggregation of query metrics over a time window.
type QueryUserSummary struct {
	UserName     string  `json:"user_name"`
	QueryCount   int64   `json:"query_count"`
	QueryTimeMs  float64 `json:"query_time_ms"`
	LockTimeMs   float64 `json:"lock_time_ms"`
	RowsSent     int64   `json:"rows_sent"`
	RowsExamined int64   `json:"rows_examined"`
	RowsAffected int64   `json:"rows_affected"`
	QueryTimePct float64 `json:"query_time_pct"`
}

// QueryTimeseriesPoint is one time-bucket of QAN load for a chosen dimension
// (a digest, a schema, a user, or the whole node), returned by QueryTimeseries.
// It is the per-bucket trend the QAN tabs plot over time, as opposed to the single
// range-total the Sum* aggregations return. Not persisted — computed at query time.
type QueryTimeseriesPoint struct {
	Bucket         time.Time `json:"bucket"`
	QueryCount     int64     `json:"query_count"`
	QueryTimeMs    float64   `json:"query_time_ms"`
	QueryTimeAvgMs float64   `json:"query_time_avg_ms"`
	LockTimeMs     float64   `json:"lock_time_ms"`
	RowsSent       int64     `json:"rows_sent"`
	RowsExamined   int64     `json:"rows_examined"`
}

// IsAnalyzerDisabled reports whether the named advisor analyzer has been switched off.
func (s *AppSettings) IsAnalyzerDisabled(key string) bool {
	for _, k := range s.AnalyzerDisabled {
		if k == key {
			return true
		}
	}
	return false
}

// LookbackDays returns the configured analyzer window clamped to a sane range,
// defaulting to 7 days when unset.
func (s *AppSettings) LookbackDays() int {
	switch {
	case s.PMMLookbackDays <= 0:
		return 7
	case s.PMMLookbackDays > 90:
		return 90
	default:
		return s.PMMLookbackDays
	}
}
