package domain

import (
	"encoding/json"
	"time"
)

// NodeStatusSample is a point-in-time capture of a node's replication/role status.
type NodeStatusSample struct {
	ClusterName   string
	NodeHostname  string
	CapturedAt    time.Time
	Reachable     bool
	Role          *string
	IsMaster      bool
	ServerVersion *string
	SecondsBehind *int64 // nil for masters; -1 = not connected
	IORunning     *string
	SQLRunning    *string
	GTIDExecuted  *string
	ConnectError  *string
}

// MetricsSample is a point-in-time capture of a node's SHOW GLOBAL STATUS counters.
type MetricsSample struct {
	ClusterName      string
	NodeHostname     string
	CapturedAt       time.Time
	Uptime           *int64
	ThreadsConnected *int64
	ThreadsRunning   *int64
	Questions        *int64
	SlowQueries      *int64
	QPS              *float64
}

// InnoDBSample is a point-in-time capture of InnoDB buffer-pool and row-operation counters.
type InnoDBSample struct {
	ClusterName          string
	NodeHostname         string
	CapturedAt           time.Time
	BufferPoolPagesTotal *int64
	BufferPoolPagesData  *int64
	BufferPoolPagesFree  *int64
	BufferPoolHitRatio   *float64
	RowsRead             *int64
	RowsInserted         *int64
	RowsUpdated          *int64
	RowsDeleted          *int64
	Deadlocks            *int64
}

// LockWait describes a single blocker→waiter relationship captured by the lock_monitor probe.
type LockWait struct {
	BlockerPID   int64
	WaiterPID    int64
	Schema       string
	Table        string
	LockType     string
	LockMode     string
	BlockerQuery string
	WaiterQuery  string
	WaitAgeSec   int
}

// LockSnapshot is a point-in-time capture of lock wait state from a MySQL node.
type LockSnapshot struct {
	ClusterName    string
	NodeHostname   string
	CapturedAt     time.Time
	DeadlocksDelta *int64
	ActiveTrx      *int
	BlockedTrx     *int
	MaxWaitAgeSec  *int
	LockWaits      []LockWait
}

// LongRunningQuerySnapshot is one processlist entry that exceeded the duration threshold.
type LongRunningQuerySnapshot struct {
	ClusterName  string
	NodeHostname string
	CapturedAt   time.Time
	ProcessID    int64
	DBUser       *string
	DBName       *string
	Command      *string
	TimeSec      *int64
	State        *string
	Info         *string
	RowsExamined *int64
	RowsSent     *int64
}

// SlowQuerySnapshot represents a periodic snapshot of slow query digest data.
type SlowQuerySnapshot struct {
	ID                 int64
	ClusterName        string
	NodeHostname       string
	SnapshotAt         time.Time
	Digest             string
	SchemaName         *string
	QuerySample        *string
	ExecCount          *int64
	TotalLatencyMs     *float64
	AvgLatencyMs       *float64
	MaxLatencyMs       *float64
	AvgRowsExamined    *float64
	AvgRowsSent        *float64
	SumNoIndexUsed     *int64
	SumNoGoodIndexUsed *int64
}

// IndexUsageSnapshot is a point-in-time capture of a single index's read/write counters.
type IndexUsageSnapshot struct {
	ID           int64
	ClusterName  string
	NodeHostname string
	SchemaName   string
	TableName    string
	IndexName    string
	CapturedAt   time.Time
	RowsRead     *int64
	RowsInserted *int64
	RowsUpdated  *int64
	RowsDeleted  *int64
}

// TableStatSnapshot is a point-in-time capture of a single table's size/row metrics.
type TableStatSnapshot struct {
	ID            int64
	ClusterName   string
	NodeHostname  string
	SchemaName    string
	TableName     string
	CapturedAt    time.Time
	Engine        *string
	RowCount      *int64
	AvgRowLength  *int64
	DataLength    *int64
	IndexLength   *int64
	DataFree      *int64
	AutoIncrement *int64
}

// PMMSample holds one snapshot of PMM-sourced host metrics for a node.
type PMMSample struct {
	ClusterName        string
	NodeHostname       string
	CapturedAt         time.Time
	QPS                *float64
	ThreadsRunning     *float64
	BufferPoolHitRatio *float64
	CPUBusy            *float64
	MemUsed            *float64
	DiskIOUtil         *float64
}

// ScheduledRun is one execution of a recurring scheduler probe.
type ScheduledRun struct {
	ID           int64
	ProbeKey     string
	StartedAt    time.Time
	FinishedAt   *time.Time
	Status       string
	ClustersSeen int
	NodesSeen    int
	RowsWritten  int64
	ErrorMsg     *string
	LogOutput    *string
}

// ScheduledTaskDefinition is the persisted configuration for one scheduler probe.
type ScheduledTaskDefinition struct {
	ProbeKey        string
	DisplayName     string
	Description     string
	TaskType        string // collection | cleanup | report | monitoring
	Enabled         bool
	IntervalSeconds int
	CreatedAt       time.Time
	UpdatedAt       time.Time
	LastRun         *ScheduledRun
	NextRunAt       *time.Time
	Status          string // waiting | running | disabled | error
}

// Report is a generated periodic or manual report.
type Report struct {
	ID          int64
	ClusterName string
	ReportType  string
	PeriodStart *time.Time
	PeriodEnd   *time.Time
	GeneratedAt time.Time
	Payload     json.RawMessage
}

// QueryDigestMetric is one delta-based bucket row for a single query digest.
type QueryDigestMetric struct {
	ID           int64
	ClusterName  string
	NodeHostname string
	CollectedAt  time.Time
	PeriodSec    int
	Digest       string
	SchemaName   *string
	QuerySample  *string
	QueryCount   int64
	QueryTimeMs  float64
	QueryTimeAvg float64
	QueryTimeMax float64
	LockTimeMs   float64
	RowsSent     int64
	RowsExamined int64
	RowsAffected int64
	NoIndexUsed  int64
}

// QueryUserMetric is one delta-based bucket row for a MySQL user.
type QueryUserMetric struct {
	ID           int64
	ClusterName  string
	NodeHostname string
	CollectedAt  time.Time
	UserName     string
	QueryCount   int64
	QueryTimeMs  float64
	LockTimeMs   float64
	RowsSent     int64
	RowsExamined int64
	RowsAffected int64
}

// QueryDigestSummary is the aggregated view of a query digest over a time window.
type QueryDigestSummary struct {
	Digest         string
	SchemaName     string
	QuerySample    string
	QueryCount     int64
	QueryTimeMs    float64
	QueryTimeAvgMs float64
	QueryTimeMaxMs float64
	LockTimeMs     float64
	RowsSent       int64
	RowsExamined   int64
	RowsAffected   int64
	NoIndexUsed    int64
	QueryTimePct   float64
}

// QueryDBSummary is the per-schema aggregation of query metrics over a time window.
type QueryDBSummary struct {
	SchemaName   string
	QueryCount   int64
	QueryTimeMs  float64
	LockTimeMs   float64
	RowsSent     int64
	RowsExamined int64
	RowsAffected int64
	QueryTimePct float64
}

// QueryUserSummary is the per-user aggregation of query metrics over a time window.
type QueryUserSummary struct {
	UserName     string
	QueryCount   int64
	QueryTimeMs  float64
	LockTimeMs   float64
	RowsSent     int64
	RowsExamined int64
	RowsAffected int64
	QueryTimePct float64
}

// VariableChange represents a single SET GLOBAL operation audit trail entry.
type VariableChange struct {
	ID           int64
	ClusterName  string
	NodeHostname string
	VariableName string
	OldValue     *string
	NewValue     string
	ChangedBy    string
	ChangedAt    time.Time
}
