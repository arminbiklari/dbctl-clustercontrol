package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	storedb "gitlab.ecoex.ir/a.biklari/dbctl/internal/store/db"
)

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// ClusterRepo provides CRUD operations for clusters and their nodes.
type ClusterRepo interface {
	List(ctx context.Context) ([]*ClusterSummary, error)
	Get(ctx context.Context, name string) (*Cluster, error)
	Create(ctx context.Context, in *CreateClusterInput) (*Cluster, error)
	Update(ctx context.Context, name string, in *UpdateClusterInput) (*Cluster, error)
	Delete(ctx context.Context, name string) error

	ListNodes(ctx context.Context, clusterID uuid.UUID) ([]*Node, error)
	AddNode(ctx context.Context, clusterID uuid.UUID, in *NodeInput) (*Node, error)
	UpdateNode(ctx context.Context, clusterID uuid.UUID, hostname string, in *NodeInput) (*Node, error)
	DeleteNode(ctx context.Context, clusterID uuid.UUID, hostname string) error

	SetEncryptedReplicationPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error
	SetEncryptedManagementPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error
	GetEncryptedPasswords(ctx context.Context, clusterID uuid.UUID) (replEnc, mgmtEnc []byte, err error)
	SetEncryptedMonitorPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error
	GetEncryptedMonitorPassword(ctx context.Context, clusterID uuid.UUID) ([]byte, error)

	InsertVariableChange(ctx context.Context, vc *VariableChange) error
	ListVariableChanges(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*VariableChange, error)

	InsertSlowQuerySnapshot(ctx context.Context, s *SlowQuerySnapshot) error
	ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*SlowQuerySnapshot, error)
	ListTopSlowQueryInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*SlowQueryInsight, error)
	DeleteSlowQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	InsertTableStatSnapshots(ctx context.Context, snaps []*TableStatSnapshot) error
	ListTableStatSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*TableStatSnapshot, error)
	DeleteTableStatSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	InsertIndexUsageSnapshots(ctx context.Context, snaps []*IndexUsageSnapshot) error
	ListIndexUsageSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*IndexUsageSnapshot, error)
	DeleteIndexUsageSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	GetAppSettings(ctx context.Context) (*AppSettings, error)
	UpsertAppSettings(ctx context.Context, s *AppSettings) error

	InsertNodeStatusSamples(ctx context.Context, samples []*NodeStatusSample) error
	LatestNodeStatusSamples(ctx context.Context, clusterName string) ([]*NodeStatusSample, error)
	ListClusterNodeStatusSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*NodeStatusSample, error)
	InsertMetricsSamples(ctx context.Context, samples []*MetricsSample) error
	LatestMetricsSamples(ctx context.Context, clusterName string) ([]*MetricsSample, error)
	ListClusterMetricsSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*MetricsSample, error)
	DeleteNodeStatusSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteMetricsSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error)

	StartScheduledRun(ctx context.Context, probeKey string, startedAt time.Time) (int64, error)
	FinishScheduledRun(ctx context.Context, id int64, status string, finishedAt time.Time, clusters, nodes int, rows int64, errMsg, logOutput string) error
	ListScheduledRuns(ctx context.Context, limit int) ([]*ScheduledRun, error)
	ListLatestScheduledRunsPerTask(ctx context.Context) ([]*ScheduledRun, error)

	// Recommendations written by the ANALYZER component.
	UpsertRecommendations(ctx context.Context, clusterName, nodeHostname string, recs []domain.Recommendation) error
	ListRecommendations(ctx context.Context, clusterName, nodeHostname string) ([]domain.Recommendation, error)
	DeleteRecommendationsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Advisor per-node enrichment (PMM host metrics + status), written by ANALYZER.
	UpsertAdvisorMeta(ctx context.Context, clusterName, nodeHostname string, hostMetrics, pmmStatus []byte) error
	GetAdvisorMeta(ctx context.Context, clusterName, nodeHostname string) (hostMetrics, pmmStatus []byte, err error)

	// Server configuration snapshot (tuning variables + usage counters), written
	// by ANALYZER and consumed by the Smart Advisor's config-tuning evidence.
	UpsertServerConfig(ctx context.Context, clusterName, nodeHostname string, serverConfig []byte) error
	GetServerConfig(ctx context.Context, clusterName, nodeHostname string) ([]byte, error)

	// AI performance scores written by the SCHEDULER's ai_score probe (phase 2).
	InsertAIScore(ctx context.Context, s *AIPerformanceScore) error
	GetLatestAIScore(ctx context.Context, clusterName, nodeHostname string) (*AIPerformanceScore, error)
	ListAIScores(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*AIPerformanceScore, error)
	DeleteAIScoresBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Anomaly events (Incident Radar): written by the SCHEDULER's anomaly_scan
	// probe, read by the HTTP SERVER. Range readers feed the detection engine.
	UpsertAnomalyEvent(ctx context.Context, e *AnomalyEvent) error
	ResolveAnomalyEventsExcept(ctx context.Context, clusterName, nodeHostname string, keep []string) error
	ResolveClusterAnomalyEventsForMissingNodes(ctx context.Context, clusterName string, activeHostnames []string) (int64, error)
	SetAnomalyAssessmentForNode(ctx context.Context, clusterName, nodeHostname, assessment, model string, at time.Time) error
	ListAnomalyEvents(ctx context.Context, clusterName, nodeHostname string, since time.Time, activeOnly bool) ([]*AnomalyEvent, error)
	ListClusterAnomalyEvents(ctx context.Context, clusterName string, since time.Time, activeOnly bool, severity string, limit int) ([]*AnomalyEvent, error)
	DeleteAnomalyEventsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	ListMetricsSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*MetricsSample, error)
	ListNodeStatusSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*NodeStatusSample, error)
	ListInnoDBSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*InnoDBSample, error)
	ListClusterMetricsBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*MetricsSample, error)
	ListClusterNodeStatusBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*NodeStatusSample, error)
	ListClusterInnoDBBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*InnoDBSample, error)
	ListMetricsHourly(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*MetricsHourlyBucket, error)

	// Binlog checkpoints: master GTID state snapshots written by the
	// binlog_checkpoint SCHEDULER probe (every 60s). Read by HTTP SERVER for
	// GTID gap analysis during emergency failover planning.
	InsertBinlogCheckpoint(ctx context.Context, cp *BinlogCheckpoint) error
	LatestBinlogCheckpoint(ctx context.Context, clusterName string) (*BinlogCheckpoint, error)
	ListBinlogCheckpoints(ctx context.Context, clusterName string, since time.Time) ([]*BinlogCheckpoint, error)
	PruneBinlogCheckpoints(ctx context.Context, before time.Time) error

	// Cross-process task trigger: HTTP SERVER requests, SCHEDULER claims.
	RequestTaskTrigger(ctx context.Context, key string) error
	ClaimTriggeredTasks(ctx context.Context) ([]string, error)

	// Alerting beta: rules, events, contact points and delivery history.
	ListAlertContactPoints(ctx context.Context) ([]*AlertContactPoint, error)
	GetAlertContactPoint(ctx context.Context, id uuid.UUID) (*AlertContactPoint, error)
	UpsertAlertContactPoint(ctx context.Context, cp *AlertContactPoint) error
	DeleteAlertContactPoint(ctx context.Context, id uuid.UUID) error
	ListAlertRules(ctx context.Context, clusterName string, enabledOnly bool) ([]*AlertRule, error)
	GetAlertRule(ctx context.Context, id uuid.UUID) (*AlertRule, error)
	UpsertAlertRule(ctx context.Context, rule *AlertRule) error
	DeleteAlertRule(ctx context.Context, clusterName string, id uuid.UUID) error
	UpsertAlertEvent(ctx context.Context, event *AlertEvent) (*AlertEvent, bool, error)
	ResolveAlertEvent(ctx context.Context, ruleID uuid.UUID, dedupeKey string) error
	ListAlertEvents(ctx context.Context, clusterName string, activeOnly bool, limit int) ([]*AlertEvent, error)
	InsertAlertNotification(ctx context.Context, n *AlertNotification) error
	ListAlertNotifications(ctx context.Context, clusterName string, limit int) ([]*AlertNotification, error)
	HasAlertNotification(ctx context.Context, eventID uuid.UUID) (bool, error)
	AggregateSlowQueryAlertMetrics(ctx context.Context, clusterName string, since time.Time, schemas []string) (map[string]float64, error)

	// TaskRepo covers the scheduler's task definitions, the new probe sample
	// tables, reports, and the flat-table prunes (see task_repo.go).
	TaskRepo
}

type pgClusterRepo struct {
	pool *Pool
	q    *storedb.Queries
}

// NewClusterRepo returns a PostgreSQL-backed ClusterRepo.
func NewClusterRepo(pool *Pool) ClusterRepo {
	return &pgClusterRepo{pool: pool, q: newQueries(pool)}
}

// ── Clusters ──────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) List(ctx context.Context) ([]*ClusterSummary, error) {
	rows, err := r.q.ListClusters(ctx)
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	out := make([]*ClusterSummary, 0, len(rows))
	for _, row := range rows {
		id, _ := uuidFromPG(row.ID)
		out = append(out, &ClusterSummary{
			ID:              id,
			Name:            row.Name,
			InstanceName:    row.InstanceName,
			ReplicationUser: row.ReplicationUser,
			CredBackend:     CredBackend(row.CredBackend),
			CreatedAt:       row.CreatedAt.Time,
			NodeCount:       int(ptrInt64(row.NodeCount)),
		})
	}
	return out, nil
}

func (r *pgClusterRepo) Get(ctx context.Context, name string) (*Cluster, error) {
	row, err := r.q.GetClusterByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("cluster %q: %w", name, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get cluster %q: %w", name, err)
	}
	c := clusterFromRow(row)
	nodes, err := r.ListNodes(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	c.Nodes = nodes
	return c, nil
}

func (r *pgClusterRepo) getByID(ctx context.Context, id uuid.UUID) (*Cluster, error) {
	pgID := pgtype.UUID{Bytes: id, Valid: true}
	row, err := r.q.GetClusterByID(ctx, pgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return clusterFromIDRow(row), nil
}

func (r *pgClusterRepo) Create(ctx context.Context, in *CreateClusterInput) (*Cluster, error) {
	backend := in.CredBackend
	if backend == "" {
		backend = CredBackendStore
	}
	mysqlPort := in.MySQLPort
	if mysqlPort == 0 {
		mysqlPort = 3306
	}
	replUser := in.ReplicationUser
	if replUser == "" {
		replUser = "infra-replication-user"
	}

	pgID, err := r.q.CreateCluster(ctx, storedb.CreateClusterParams{
		Name:            in.Name,
		InstanceName:    in.InstanceName,
		MysqlPort:       int32(mysqlPort), // #nosec G115 -- MySQL port is validated before persistence.
		ReplicationUser: replUser,
		ManagementUser:  in.ManagementUser,
		MonitorUser:     in.MonitorUser,
		CredBackend:     string(backend),
		VaultDbReplRole: in.VaultDBReplRole,
		VaultDbMgmtRole: in.VaultDBMgmtRole,
	})
	if err != nil {
		return nil, fmt.Errorf("create cluster: %w", err)
	}

	id, err := uuidFromPG(pgID)
	if err != nil {
		return nil, err
	}
	c, err := r.getByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c.Nodes = []*Node{}
	return c, nil
}

func (r *pgClusterRepo) Update(ctx context.Context, name string, in *UpdateClusterInput) (*Cluster, error) {
	c, err := r.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if in.InstanceName != nil {
		c.InstanceName = *in.InstanceName
	}
	if in.MySQLPort != nil {
		c.MySQLPort = *in.MySQLPort
	}
	if in.ReplicationUser != nil {
		c.ReplicationUser = *in.ReplicationUser
	}
	if in.ManagementUser != nil {
		c.ManagementUser = *in.ManagementUser
	}
	if in.MonitorUser != nil {
		c.MonitorUser = *in.MonitorUser
	}
	if in.CredBackend != nil {
		c.CredBackend = *in.CredBackend
	}
	if in.VaultDBReplRole != nil {
		c.VaultDBReplRole = *in.VaultDBReplRole
	}
	if in.VaultDBMgmtRole != nil {
		c.VaultDBMgmtRole = *in.VaultDBMgmtRole
	}

	if err := r.q.UpdateCluster(ctx, storedb.UpdateClusterParams{
		InstanceName:    c.InstanceName,
		MysqlPort:       int32(c.MySQLPort), // #nosec G115 -- MySQL port is validated before persistence.
		ReplicationUser: c.ReplicationUser,
		ManagementUser:  c.ManagementUser,
		MonitorUser:     c.MonitorUser,
		CredBackend:     string(c.CredBackend),
		VaultDbReplRole: c.VaultDBReplRole,
		VaultDbMgmtRole: c.VaultDBMgmtRole,
		ID:              pgtype.UUID{Bytes: c.ID, Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("update cluster: %w", err)
	}
	return r.Get(ctx, name)
}

func (r *pgClusterRepo) Delete(ctx context.Context, name string) error {
	n, err := r.q.DeleteCluster(ctx, name)
	if err != nil {
		return fmt.Errorf("delete cluster: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("cluster %q: %w", name, ErrNotFound)
	}
	// Nodes cascade via FK, but the analyzer's outputs key by cluster name (no FK),
	// so purge them explicitly to avoid orphaned rows. Best-effort: the cluster is
	// already gone, so a cleanup failure must not fail the delete.
	if _, err := r.pool.Exec(ctx, `DELETE FROM recommendations WHERE cluster_name = $1`, name); err != nil {
		return fmt.Errorf("delete cluster: purging recommendations: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM advisor_node_meta WHERE cluster_name = $1`, name); err != nil {
		return fmt.Errorf("delete cluster: purging advisor meta: %w", err)
	}
	return nil
}

// ── Nodes ─────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) ListNodes(ctx context.Context, clusterID uuid.UUID) ([]*Node, error) {
	rows, err := r.q.ListNodes(ctx, pgtype.UUID{Bytes: clusterID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	out := make([]*Node, 0, len(rows))
	for _, row := range rows {
		out = append(out, nodeFromListRow(row))
	}
	return out, nil
}

func (r *pgClusterRepo) AddNode(ctx context.Context, clusterID uuid.UUID, in *NodeInput) (*Node, error) {
	port := in.Port
	if port == 0 {
		port = 3306
	}
	sshPort := in.SSHPort
	if sshPort == 0 {
		sshPort = 22
	}
	weight := in.ProxySQLReaderWeight
	if weight == 0 {
		weight = 50
	}

	pgNodeID, err := r.q.AddNode(ctx, storedb.AddNodeParams{
		ClusterID:            pgtype.UUID{Bytes: clusterID, Valid: true},
		Hostname:             in.Hostname,
		Host:                 in.Host,
		Port:                 int32(port),    // #nosec G115 -- port is validated before persistence.
		SshPort:              int32(sshPort), // #nosec G115 -- port is validated before persistence.
		ProxysqlReaderWeight: int32(weight),  // #nosec G115 -- UI/API bounds this weight.
		IsBackupNode:         in.IsBackupNode,
		IsDataNode:           in.IsDataNode,
	})
	if err != nil {
		return nil, fmt.Errorf("add node: %w", err)
	}
	nodeID, err := uuidFromPG(pgNodeID)
	if err != nil {
		return nil, err
	}
	nrow, err := r.q.GetNodeByID(ctx, pgtype.UUID{Bytes: nodeID, Valid: true})
	if err != nil {
		return nil, err
	}
	return nodeFromRow(nrow), nil
}

func (r *pgClusterRepo) UpdateNode(ctx context.Context, clusterID uuid.UUID, hostname string, in *NodeInput) (*Node, error) {
	n, err := r.q.UpdateNode(ctx, storedb.UpdateNodeParams{
		Host:                 in.Host,
		Port:                 int32(in.Port),                 // #nosec G115 -- port is validated before persistence.
		SshPort:              int32(in.SSHPort),              // #nosec G115 -- port is validated before persistence.
		ProxysqlReaderWeight: int32(in.ProxySQLReaderWeight), // #nosec G115 -- UI/API bounds this weight.
		IsBackupNode:         in.IsBackupNode,
		IsDataNode:           in.IsDataNode,
		ClusterID:            pgtype.UUID{Bytes: clusterID, Valid: true},
		Hostname:             hostname,
	})
	if err != nil {
		return nil, fmt.Errorf("update node: %w", err)
	}
	if n == 0 {
		return nil, fmt.Errorf("node %q: %w", hostname, ErrNotFound)
	}
	row, err := r.q.GetNodeByHostname(ctx, storedb.GetNodeByHostnameParams{
		ClusterID: pgtype.UUID{Bytes: clusterID, Valid: true},
		Hostname:  hostname,
	})
	if err != nil {
		return nil, err
	}
	return nodeFromHostnameRow(row), nil
}

func (r *pgClusterRepo) DeleteNode(ctx context.Context, clusterID uuid.UUID, hostname string) error {
	n, err := r.q.DeleteNode(ctx, storedb.DeleteNodeParams{
		ClusterID: pgtype.UUID{Bytes: clusterID, Valid: true},
		Hostname:  hostname,
	})
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("node %q: %w", hostname, ErrNotFound)
	}
	return nil
}

// ── Encrypted Passwords ───────────────────────────────────────────────────────

func (r *pgClusterRepo) SetEncryptedReplicationPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error {
	return r.q.SetReplicationPassword(ctx, storedb.SetReplicationPasswordParams{
		ReplPwdEnc: enc,
		ID:         pgtype.UUID{Bytes: clusterID, Valid: true},
	})
}

func (r *pgClusterRepo) SetEncryptedManagementPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error {
	return r.q.SetManagementPassword(ctx, storedb.SetManagementPasswordParams{
		MgmtPwdEnc: enc,
		ID:         pgtype.UUID{Bytes: clusterID, Valid: true},
	})
}

func (r *pgClusterRepo) GetEncryptedPasswords(ctx context.Context, clusterID uuid.UUID) (replEnc, mgmtEnc []byte, err error) {
	row, err := r.q.GetEncryptedPasswords(ctx, pgtype.UUID{Bytes: clusterID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("cluster id %s: %w", clusterID, ErrNotFound)
	}
	if err != nil {
		return nil, nil, err
	}
	return row.ReplPwdEnc, row.MgmtPwdEnc, nil
}

func (r *pgClusterRepo) SetEncryptedMonitorPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error {
	return r.q.SetMonitorPassword(ctx, storedb.SetMonitorPasswordParams{
		MonitorPwdEnc: enc,
		ID:            pgtype.UUID{Bytes: clusterID, Valid: true},
	})
}

func (r *pgClusterRepo) GetEncryptedMonitorPassword(ctx context.Context, clusterID uuid.UUID) ([]byte, error) {
	enc, err := r.q.GetMonitorPassword(ctx, pgtype.UUID{Bytes: clusterID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("cluster id %s: %w", clusterID, ErrNotFound)
	}
	return enc, err
}

// ── Variable Changes ──────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertVariableChange(ctx context.Context, vc *VariableChange) error {
	return r.q.InsertVariableChange(ctx, storedb.InsertVariableChangeParams{
		ClusterName:  vc.ClusterName,
		NodeHostname: vc.NodeHostname,
		VariableName: vc.VariableName,
		OldValue:     textFromPtr(vc.OldValue),
		NewValue:     vc.NewValue,
		ChangedBy:    vc.ChangedBy,
		ChangedAt:    pgtype.Timestamptz{Time: vc.ChangedAt, Valid: true},
	})
}

func (r *pgClusterRepo) ListVariableChanges(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*VariableChange, error) {
	rows, err := r.q.ListVariableChanges(ctx, storedb.ListVariableChangesParams{
		ClusterName:  clusterName,
		NodeHostname: nodeHostname,
		Limit:        int32(limit), // #nosec G115 -- query limit is clamped by API callers.
	})
	if err != nil {
		return nil, err
	}
	out := make([]*VariableChange, 0, len(rows))
	for _, row := range rows {
		vc := &VariableChange{
			ID:           row.ID,
			ClusterName:  row.ClusterName,
			NodeHostname: row.NodeHostname,
			VariableName: row.VariableName,
			NewValue:     row.NewValue,
			ChangedBy:    row.ChangedBy,
			ChangedAt:    row.ChangedAt.Time,
		}
		if row.OldValue.Valid {
			vc.OldValue = &row.OldValue.String
		}
		out = append(out, vc)
	}
	return out, nil
}

// ── Slow Query Snapshots ──────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertSlowQuerySnapshot(ctx context.Context, s *SlowQuerySnapshot) error {
	return r.q.InsertSlowQuerySnapshot(ctx, storedb.InsertSlowQuerySnapshotParams{
		ClusterName:        s.ClusterName,
		NodeHostname:       s.NodeHostname,
		SnapshotAt:         pgtype.Timestamptz{Time: s.SnapshotAt, Valid: true},
		Digest:             s.Digest,
		SchemaName:         textFromPtr(s.SchemaName),
		QuerySample:        textFromPtr(s.QuerySample),
		ExecCount:          int64FromPtr(s.ExecCount),
		TotalLatencyMs:     float64FromPtr(s.TotalLatencyMs),
		AvgLatencyMs:       float64FromPtr(s.AvgLatencyMs),
		MaxLatencyMs:       float64FromPtr(s.MaxLatencyMs),
		AvgRowsExamined:    float64FromPtr(s.AvgRowsExamined),
		AvgRowsSent:        float64FromPtr(s.AvgRowsSent),
		SumNoIndexUsed:     int64FromPtr(s.SumNoIndexUsed),
		SumNoGoodIndexUsed: int64FromPtr(s.SumNoGoodIndexUsed),
	})
}

func (r *pgClusterRepo) ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*SlowQuerySnapshot, error) {
	rows, err := r.q.ListSlowQuerySnapshots(ctx, storedb.ListSlowQuerySnapshotsParams{
		ClusterName:  clusterName,
		NodeHostname: nodeHostname,
		SnapshotAt:   pgtype.Timestamptz{Time: since, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*SlowQuerySnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, slowQueryFromRow(row))
	}
	return out, nil
}

func (r *pgClusterRepo) DeleteSlowQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := r.q.DeleteSlowQuerySnapshotsBefore(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
	return n, err
}

// ListTopSlowQueryInsights returns latest persisted slow-query digest rows,
// ranked by worst observed latency. It never queries MySQL live.
func (r *pgClusterRepo) ListTopSlowQueryInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*SlowQueryInsight, error) {
	if limit <= 0 {
		limit = 5
	}
	if len(schemas) == 0 {
		schemas = nil
	}
	rows, err := r.pool.Query(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (digest, node_hostname)
				cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
				exec_count, total_latency_ms, avg_latency_ms, max_latency_ms,
				avg_rows_examined, avg_rows_sent, sum_no_index_used, sum_no_good_index_used
			FROM slow_query_snapshots
		WHERE cluster_name = $1
		  AND snapshot_at >= $2
		  AND ($4::text[] IS NULL OR schema_name = ANY($4))
		  AND COALESCE(total_latency_ms, 0) >= 0
		  AND COALESCE(avg_latency_ms, 0) >= 0
		  AND COALESCE(max_latency_ms, 0) >= 0
		  AND COALESCE(total_latency_ms, 0) < 1000000000
		  AND COALESCE(avg_latency_ms, 0) < 1000000000
		  AND COALESCE(max_latency_ms, 0) < 1000000000
		ORDER BY digest, node_hostname, snapshot_at DESC
		)
		SELECT cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
		       exec_count, total_latency_ms, avg_latency_ms, max_latency_ms,
		       avg_rows_examined, avg_rows_sent, sum_no_index_used, sum_no_good_index_used
		FROM latest
		ORDER BY COALESCE(max_latency_ms, avg_latency_ms, total_latency_ms, 0) DESC,
		         COALESCE(exec_count, 0) DESC
		LIMIT $3`, clusterName, since, limit, schemas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*SlowQueryInsight, 0)
	for rows.Next() {
		var row slowQueryInsightRow
		if err := rows.Scan(
			&row.ClusterName, &row.NodeHostname, &row.SnapshotAt, &row.Digest,
			&row.SchemaName, &row.QuerySample, &row.ExecCount, &row.TotalLatencyMs,
			&row.AvgLatencyMs, &row.MaxLatencyMs, &row.AvgRowsExamined, &row.AvgRowsSent,
			&row.SumNoIndexUsed, &row.SumNoGoodIndexUsed,
		); err != nil {
			return nil, err
		}
		out = append(out, slowQueryInsightFromRow(row))
	}
	return out, rows.Err()
}

// GetTableGrowthInsightCoverage returns enough metadata for a useful empty
// state without requiring the UI to know table_stat internals.
func (r *pgClusterRepo) GetTableGrowthInsightCoverage(ctx context.Context, clusterName string, since time.Time) (*TableGrowthInsightCoverage, error) {
	rows, err := r.pool.Query(ctx, `
		WITH stat AS (
			SELECT
				count(*) AS sample_count,
				count(DISTINCT concat_ws('|', node_hostname, schema_name, table_name)) AS table_count,
				max(captured_at) AS last_sample_at
			FROM table_stat_snapshots
			WHERE cluster_name = $1
			  AND captured_at >= $2
		),
		last_run AS (
			SELECT finished_at, rows_written
			FROM scheduled_job_runs
			WHERE probe_key = 'table_stat'
			ORDER BY started_at DESC
			LIMIT 1
		)
		SELECT stat.sample_count, stat.table_count, stat.last_sample_at,
		       last_run.finished_at, last_run.rows_written
		FROM stat
		LEFT JOIN last_run ON true`, clusterName, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return &TableGrowthInsightCoverage{}, rows.Err()
	}
	var sampleCount, tableCount int64
	var lastSampleAt, lastProbeAt pgtype.Timestamptz
	var latestRunRows pgtype.Int8
	if err := rows.Scan(&sampleCount, &tableCount, &lastSampleAt, &lastProbeAt, &latestRunRows); err != nil {
		return nil, err
	}
	out := &TableGrowthInsightCoverage{
		SampleCount: sampleCount,
		TableCount:  tableCount,
	}
	if lastSampleAt.Valid {
		out.LastSampleAt = &lastSampleAt.Time
	}
	if lastProbeAt.Valid {
		out.LastProbeAt = &lastProbeAt.Time
	}
	if latestRunRows.Valid {
		out.LatestRunRows = &latestRunRows.Int64
	}
	return out, rows.Err()
}

// ── Table Stat Snapshots ──────────────────────────────────────────────────────

// ptrAny unwraps a nullable pointer for COPY: nil → SQL NULL, else the value.
func ptrAny[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

// InsertTableStatSnapshots bulk-loads via COPY. table_stat is one row per table per
// node, so a node with thousands of tables would otherwise issue thousands of
// individual INSERT round-trips per cycle; COPY collapses that into one stream.
func (r *pgClusterRepo) InsertTableStatSnapshots(ctx context.Context, snaps []*TableStatSnapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	rows := make([][]any, len(snaps))
	for i, s := range snaps {
		rows[i] = []any{
			s.ClusterName, s.NodeHostname, s.SchemaName, s.TableName, s.CapturedAt,
			ptrAny(s.Engine), ptrAny(s.RowCount), ptrAny(s.AvgRowLength),
			ptrAny(s.DataLength), ptrAny(s.IndexLength), ptrAny(s.DataFree), ptrAny(s.AutoIncrement),
		}
	}
	_, err := r.pool.CopyFrom(ctx, pgx.Identifier{"table_stat_snapshots"},
		[]string{"cluster_name", "node_hostname", "schema_name", "table_name", "captured_at",
			"engine", "row_count", "avg_row_length", "data_length", "index_length", "data_free", "auto_increment"},
		pgx.CopyFromRows(rows))
	return err
}

func (r *pgClusterRepo) ListTableStatSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*TableStatSnapshot, error) {
	rows, err := r.q.ListTableStatSnapshots(ctx, storedb.ListTableStatSnapshotsParams{
		ClusterName:  clusterName,
		NodeHostname: nodeHostname,
		Column3:      schemaName,
		Column4:      tableName,
		CapturedAt:   pgtype.Timestamptz{Time: since, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*TableStatSnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, tableStatFromRow(row))
	}
	return out, nil
}

func (r *pgClusterRepo) DeleteTableStatSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.q.DeleteTableStatSnapshotsBefore(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}

// ListTableGrowthInsights returns top table-size deltas using earliest/latest
// persisted table_stat samples in the requested window.
func (r *pgClusterRepo) ListTableGrowthInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*TableGrowthInsight, error) {
	if limit <= 0 {
		limit = 10
	}
	if len(schemas) == 0 {
		schemas = nil
	}
	rows, err := r.pool.Query(ctx, `
		WITH first_sample AS (
			SELECT DISTINCT ON (cluster_name, node_hostname, schema_name, table_name)
				cluster_name, node_hostname, schema_name, table_name, captured_at,
				COALESCE(data_length, 0) + COALESCE(index_length, 0) AS total_bytes,
				row_count
			FROM table_stat_snapshots
			WHERE cluster_name = $1
			  AND captured_at >= $2
			  AND ($4::text[] IS NULL OR schema_name = ANY($4))
			ORDER BY cluster_name, node_hostname, schema_name, table_name, captured_at ASC
		),
		last_sample AS (
			SELECT DISTINCT ON (cluster_name, node_hostname, schema_name, table_name)
				cluster_name, node_hostname, schema_name, table_name, captured_at,
				COALESCE(data_length, 0) + COALESCE(index_length, 0) AS total_bytes,
				row_count
			FROM table_stat_snapshots
			WHERE cluster_name = $1
			  AND captured_at >= $2
			  AND ($4::text[] IS NULL OR schema_name = ANY($4))
			ORDER BY cluster_name, node_hostname, schema_name, table_name, captured_at DESC
		)
		SELECT l.cluster_name, l.node_hostname, l.schema_name, l.table_name,
		       f.captured_at, l.captured_at,
		       f.total_bytes, l.total_bytes, l.total_bytes - f.total_bytes,
		       f.row_count, l.row_count,
		       CASE
		           WHEN f.row_count IS NULL OR l.row_count IS NULL THEN NULL
		           ELSE l.row_count - f.row_count
		       END AS growth_rows
		FROM last_sample l
		JOIN first_sample f USING (cluster_name, node_hostname, schema_name, table_name)
		WHERE l.captured_at > f.captured_at
		  AND l.total_bytes > f.total_bytes
		ORDER BY (l.total_bytes - f.total_bytes) DESC
		LIMIT $3`, clusterName, since, limit, schemas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*TableGrowthInsight, 0)
	for rows.Next() {
		var row tableGrowthInsightRow
		if err := rows.Scan(
			&row.ClusterName, &row.NodeHostname, &row.SchemaName, &row.TableName,
			&row.FirstSeenAt, &row.LastSeenAt,
			&row.FirstBytes, &row.LastBytes, &row.GrowthBytes,
			&row.FirstRows, &row.LastRows, &row.GrowthRows,
		); err != nil {
			return nil, err
		}
		out = append(out, tableGrowthInsightFromRow(row))
	}
	return out, rows.Err()
}

// ── Index Usage Snapshots ─────────────────────────────────────────────────────

// InsertIndexUsageSnapshots bulk-loads via COPY — one row per index per table per
// node, the highest fan-out of the schema snapshots.
func (r *pgClusterRepo) InsertIndexUsageSnapshots(ctx context.Context, snaps []*IndexUsageSnapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	rows := make([][]any, len(snaps))
	for i, s := range snaps {
		rows[i] = []any{
			s.ClusterName, s.NodeHostname, s.SchemaName, s.TableName, s.IndexName, s.CapturedAt,
			ptrAny(s.RowsRead), ptrAny(s.RowsInserted), ptrAny(s.RowsUpdated), ptrAny(s.RowsDeleted),
		}
	}
	_, err := r.pool.CopyFrom(ctx, pgx.Identifier{"index_usage_snapshots"},
		[]string{"cluster_name", "node_hostname", "schema_name", "table_name", "index_name", "captured_at",
			"rows_read", "rows_inserted", "rows_updated", "rows_deleted"},
		pgx.CopyFromRows(rows))
	return err
}

func (r *pgClusterRepo) ListIndexUsageSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*IndexUsageSnapshot, error) {
	rows, err := r.q.ListIndexUsageSnapshots(ctx, storedb.ListIndexUsageSnapshotsParams{
		ClusterName:  clusterName,
		NodeHostname: nodeHostname,
		Column3:      schemaName,
		Column4:      tableName,
		CapturedAt:   pgtype.Timestamptz{Time: since, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*IndexUsageSnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, indexUsageFromRow(row))
	}
	return out, nil
}

func (r *pgClusterRepo) DeleteIndexUsageSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.q.DeleteIndexUsageSnapshotsBefore(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}

// ── App Settings ──────────────────────────────────────────────────────────────

func (r *pgClusterRepo) GetAppSettings(ctx context.Context) (*AppSettings, error) {
	row, err := r.q.GetAppSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return &AppSettings{PMMLookbackDays: 7}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get app settings: %w", err)
	}
	s := &AppSettings{
		PMMEnabled:         row.PmmEnabled,
		PMMAddress:         row.PmmAddress,
		PMMUsername:        row.PmmUsername,
		PMMPasswordEnc:     row.PmmPasswordEnc,
		PMMTLSSkipVerify:   row.PmmTlsSkipVerify,
		PMMAnalyzerEnabled: row.PmmAnalyzerEnabled,
		PMMLookbackDays:    int(row.PmmLookbackDays),
		AnalyzerDisabled:   splitCSV(row.AnalyzerDisabled),
		ModuleSettings:     row.ModuleSettings,
	}
	return s, nil
}

func (r *pgClusterRepo) UpsertAppSettings(ctx context.Context, s *AppSettings) error {
	moduleSettings := s.ModuleSettings
	if len(moduleSettings) == 0 {
		moduleSettings = []byte("{}")
	}
	return r.q.UpsertAppSettings(ctx, storedb.UpsertAppSettingsParams{
		PmmEnabled:         s.PMMEnabled,
		PmmAddress:         s.PMMAddress,
		PmmUsername:        s.PMMUsername,
		PmmPasswordEnc:     s.PMMPasswordEnc,
		PmmTlsSkipVerify:   s.PMMTLSSkipVerify,
		PmmAnalyzerEnabled: s.PMMAnalyzerEnabled,
		PmmLookbackDays:    int32(s.LookbackDays()), // #nosec G115 -- settings validation bounds lookback days.
		AnalyzerDisabled:   strings.Join(s.AnalyzerDisabled, ","),
		ModuleSettings:     moduleSettings,
	})
}

// ── Job persistence (implements store.JobStore) ────────────────────────────────

// JobRow and StepRow are kept here for the jobs.Persister adapter.
type JobRow struct {
	ID         string
	Type       string
	Cluster    string
	Status     string
	StartedAt  time.Time
	UpdatedAt  time.Time
	FinishedAt *time.Time
	ErrorMsg   *string
	Result     []byte
	CreatedAt  time.Time
	Steps      []StepRow
}

type StepRow struct {
	Number    int
	Name      string
	Target    string
	Status    string
	Detail    *string
	Timestamp time.Time
}

func (r *pgClusterRepo) InsertJob(ctx context.Context, jobID, jobType, cluster string, startedAt time.Time) error {
	return r.q.InsertJob(ctx, storedb.InsertJobParams{
		ID:          jobID,
		JobType:     jobType,
		ClusterName: cluster,
		Status:      "pending",
		StartedAt:   pgtype.Timestamptz{Time: startedAt, Valid: true},
	})
}

func (r *pgClusterRepo) UpdateJob(ctx context.Context, jobID, status, errorMsg string, finishedAt *time.Time, resultJSON []byte, updatedAt time.Time) error {
	var fin pgtype.Timestamptz
	if finishedAt != nil {
		fin = pgtype.Timestamptz{Time: *finishedAt, Valid: true}
	}
	var errTxt pgtype.Text
	if errorMsg != "" {
		errTxt = pgtype.Text{String: errorMsg, Valid: true}
	}
	// Pass resultJSON directly: nil → NULL in PG (valid for nullable jsonb).
	// The previous []byte(result.String) produced an empty non-nil slice when
	// result was absent, which PostgreSQL rejected as invalid JSON syntax.
	return r.q.UpdateJob(ctx, storedb.UpdateJobParams{
		ID:         jobID,
		Status:     status,
		ErrorMsg:   errTxt,
		FinishedAt: fin,
		Result:     resultJSON,
		UpdatedAt:  pgtype.Timestamptz{Time: updatedAt, Valid: true},
	})
}

func (r *pgClusterRepo) AppendJobStep(ctx context.Context, jobID string, stepNumber int, stepName, target, status, detail string, ts time.Time) error {
	var d pgtype.Text
	if detail != "" {
		d = pgtype.Text{String: detail, Valid: true}
	}
	return r.q.AppendJobStep(ctx, storedb.AppendJobStepParams{
		JobID:      jobID,
		StepNumber: int32(stepNumber), // #nosec G115 -- scheduler step numbers are small ordered counters.
		Name:       stepName,
		Target:     target,
		Status:     status,
		Detail:     d,
		Ts:         pgtype.Timestamptz{Time: ts, Valid: true},
	})
}

func (r *pgClusterRepo) LoadJobs(ctx context.Context, limit int) ([]*JobRow, error) {
	rows, err := r.q.LoadJobs(ctx, int32(limit)) // #nosec G115 -- persisted job loader limit is clamped by callers.
	if err != nil {
		return nil, err
	}
	jobMap := make(map[string]*JobRow, len(rows))
	jobs := make([]*JobRow, 0, len(rows))
	for _, row := range rows {
		jr := &JobRow{
			ID:        row.ID,
			Type:      row.JobType,
			Cluster:   row.ClusterName,
			Status:    row.Status,
			CreatedAt: row.CreatedAt.Time,
		}
		if row.StartedAt.Valid {
			jr.StartedAt = row.StartedAt.Time
		}
		if row.UpdatedAt.Valid {
			jr.UpdatedAt = row.UpdatedAt.Time
		}
		if row.FinishedAt.Valid {
			t := row.FinishedAt.Time
			jr.FinishedAt = &t
		}
		if row.ErrorMsg.Valid {
			jr.ErrorMsg = &row.ErrorMsg.String
		}
		jr.Result = row.Result
		jobs = append(jobs, jr)
		jobMap[jr.ID] = jr
	}
	if err := r.attachSteps(ctx, jobMap); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (r *pgClusterRepo) GetJob(ctx context.Context, jobID string) (*JobRow, error) {
	row, err := r.q.GetJob(ctx, jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	jr := &JobRow{
		ID:        row.ID,
		Type:      row.JobType,
		Cluster:   row.ClusterName,
		Status:    row.Status,
		CreatedAt: row.CreatedAt.Time,
	}
	if row.StartedAt.Valid {
		jr.StartedAt = row.StartedAt.Time
	}
	if row.UpdatedAt.Valid {
		jr.UpdatedAt = row.UpdatedAt.Time
	}
	if row.FinishedAt.Valid {
		t := row.FinishedAt.Time
		jr.FinishedAt = &t
	}
	if row.ErrorMsg.Valid {
		jr.ErrorMsg = &row.ErrorMsg.String
	}
	jr.Result = row.Result
	if err := r.attachSteps(ctx, map[string]*JobRow{jr.ID: jr}); err != nil {
		return nil, err
	}
	return jr, nil
}

func (r *pgClusterRepo) DeleteJob(ctx context.Context, jobID string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, jobID)
	if err != nil {
		return fmt.Errorf("delete job %s: %w", jobID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgClusterRepo) attachSteps(ctx context.Context, index map[string]*JobRow) error {
	ids := make([]string, 0, len(index))
	for id := range index {
		ids = append(ids, id)
	}
	steps, err := r.q.LoadJobSteps(ctx, ids)
	if err != nil {
		return err
	}
	for _, s := range steps {
		jr, ok := index[s.JobID]
		if !ok {
			continue
		}
		sr := StepRow{
			Number:    int(s.StepNumber),
			Name:      s.Name,
			Target:    s.Target,
			Status:    s.Status,
			Timestamp: s.Ts.Time,
		}
		if s.Detail.Valid {
			sr.Detail = &s.Detail.String
		}
		jr.Steps = append(jr.Steps, sr)
	}
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func clusterFromRow(row storedb.GetClusterByNameRow) *Cluster {
	id, _ := uuidFromPG(row.ID)
	return &Cluster{
		ID:              id,
		Name:            row.Name,
		InstanceName:    row.InstanceName,
		MySQLPort:       int(row.MysqlPort),
		ReplicationUser: row.ReplicationUser,
		ManagementUser:  row.ManagementUser,
		MonitorUser:     row.MonitorUser,
		CredBackend:     CredBackend(row.CredBackend),
		VaultDBReplRole: row.VaultDbReplRole,
		VaultDBMgmtRole: row.VaultDbMgmtRole,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	}
}

func clusterFromIDRow(row storedb.GetClusterByIDRow) *Cluster {
	id, _ := uuidFromPG(row.ID)
	return &Cluster{
		ID:              id,
		Name:            row.Name,
		InstanceName:    row.InstanceName,
		MySQLPort:       int(row.MysqlPort),
		ReplicationUser: row.ReplicationUser,
		ManagementUser:  row.ManagementUser,
		MonitorUser:     row.MonitorUser,
		CredBackend:     CredBackend(row.CredBackend),
		VaultDBReplRole: row.VaultDbReplRole,
		VaultDBMgmtRole: row.VaultDbMgmtRole,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	}
}

func nodeFromRow(row storedb.GetNodeByIDRow) *Node {
	id, _ := uuidFromPG(row.ID)
	clusterID, _ := uuidFromPG(row.ClusterID)
	return &Node{
		ID:                   id,
		ClusterID:            clusterID,
		Hostname:             row.Hostname,
		Host:                 row.Host,
		Port:                 int(row.Port),
		SSHPort:              int(row.SshPort),
		ProxySQLReaderWeight: int(row.ProxysqlReaderWeight),
		IsBackupNode:         row.IsBackupNode,
		IsDataNode:           row.IsDataNode,
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

func nodeFromListRow(row storedb.ListNodesRow) *Node {
	id, _ := uuidFromPG(row.ID)
	clusterID, _ := uuidFromPG(row.ClusterID)
	return &Node{
		ID:                   id,
		ClusterID:            clusterID,
		Hostname:             row.Hostname,
		Host:                 row.Host,
		Port:                 int(row.Port),
		SSHPort:              int(row.SshPort),
		ProxySQLReaderWeight: int(row.ProxysqlReaderWeight),
		IsBackupNode:         row.IsBackupNode,
		IsDataNode:           row.IsDataNode,
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

func nodeFromHostnameRow(row storedb.GetNodeByHostnameRow) *Node {
	id, _ := uuidFromPG(row.ID)
	clusterID, _ := uuidFromPG(row.ClusterID)
	return &Node{
		ID:                   id,
		ClusterID:            clusterID,
		Hostname:             row.Hostname,
		Host:                 row.Host,
		Port:                 int(row.Port),
		SSHPort:              int(row.SshPort),
		ProxySQLReaderWeight: int(row.ProxysqlReaderWeight),
		IsBackupNode:         row.IsBackupNode,
		IsDataNode:           row.IsDataNode,
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

type slowQueryInsightRow struct {
	ClusterName        string
	NodeHostname       string
	SnapshotAt         pgtype.Timestamptz
	Digest             string
	SchemaName         pgtype.Text
	QuerySample        pgtype.Text
	ExecCount          pgtype.Int8
	TotalLatencyMs     pgtype.Float8
	AvgLatencyMs       pgtype.Float8
	MaxLatencyMs       pgtype.Float8
	AvgRowsExamined    pgtype.Float8
	AvgRowsSent        pgtype.Float8
	SumNoIndexUsed     pgtype.Int8
	SumNoGoodIndexUsed pgtype.Int8
}

func slowQueryInsightFromRow(row slowQueryInsightRow) *SlowQueryInsight {
	s := &SlowQueryInsight{
		ClusterName:  row.ClusterName,
		NodeHostname: row.NodeHostname,
		SnapshotAt:   row.SnapshotAt.Time,
		Digest:       row.Digest,
	}
	if row.SchemaName.Valid {
		s.SchemaName = &row.SchemaName.String
	}
	if row.QuerySample.Valid {
		s.QuerySample = &row.QuerySample.String
	}
	if row.ExecCount.Valid {
		s.ExecCount = &row.ExecCount.Int64
	}
	if row.TotalLatencyMs.Valid {
		s.TotalLatencyMs = &row.TotalLatencyMs.Float64
	}
	if row.AvgLatencyMs.Valid {
		s.AvgLatencyMs = &row.AvgLatencyMs.Float64
	}
	if row.MaxLatencyMs.Valid {
		s.MaxLatencyMs = &row.MaxLatencyMs.Float64
	}
	if row.AvgRowsExamined.Valid {
		s.AvgRowsExamined = &row.AvgRowsExamined.Float64
	}
	if row.AvgRowsSent.Valid {
		s.AvgRowsSent = &row.AvgRowsSent.Float64
	}
	if row.SumNoIndexUsed.Valid {
		s.SumNoIndexUsed = &row.SumNoIndexUsed.Int64
	}
	if row.SumNoGoodIndexUsed.Valid {
		s.SumNoGoodIndexUsed = &row.SumNoGoodIndexUsed.Int64
	}
	return s
}

func slowQueryFromRow(row storedb.ListSlowQuerySnapshotsRow) *SlowQuerySnapshot {
	s := &SlowQuerySnapshot{
		ID:           row.ID,
		ClusterName:  row.ClusterName,
		NodeHostname: row.NodeHostname,
		SnapshotAt:   row.SnapshotAt.Time,
		Digest:       row.Digest,
	}
	if row.SchemaName.Valid {
		s.SchemaName = &row.SchemaName.String
	}
	if row.QuerySample.Valid {
		s.QuerySample = &row.QuerySample.String
	}
	if row.ExecCount.Valid {
		s.ExecCount = &row.ExecCount.Int64
	}
	if row.TotalLatencyMs.Valid {
		s.TotalLatencyMs = &row.TotalLatencyMs.Float64
	}
	if row.AvgLatencyMs.Valid {
		s.AvgLatencyMs = &row.AvgLatencyMs.Float64
	}
	if row.MaxLatencyMs.Valid {
		s.MaxLatencyMs = &row.MaxLatencyMs.Float64
	}
	if row.AvgRowsExamined.Valid {
		s.AvgRowsExamined = &row.AvgRowsExamined.Float64
	}
	if row.AvgRowsSent.Valid {
		s.AvgRowsSent = &row.AvgRowsSent.Float64
	}
	if row.SumNoIndexUsed.Valid {
		s.SumNoIndexUsed = &row.SumNoIndexUsed.Int64
	}
	if row.SumNoGoodIndexUsed.Valid {
		s.SumNoGoodIndexUsed = &row.SumNoGoodIndexUsed.Int64
	}
	return s
}

type tableGrowthInsightRow struct {
	ClusterName  string
	NodeHostname string
	SchemaName   string
	TableName    string
	FirstSeenAt  pgtype.Timestamptz
	LastSeenAt   pgtype.Timestamptz
	FirstBytes   int64
	LastBytes    int64
	GrowthBytes  int64
	FirstRows    pgtype.Int8
	LastRows     pgtype.Int8
	GrowthRows   pgtype.Int8
}

func tableGrowthInsightFromRow(row tableGrowthInsightRow) *TableGrowthInsight {
	g := &TableGrowthInsight{
		ClusterName:  row.ClusterName,
		NodeHostname: row.NodeHostname,
		SchemaName:   row.SchemaName,
		TableName:    row.TableName,
		FirstSeenAt:  row.FirstSeenAt.Time,
		LastSeenAt:   row.LastSeenAt.Time,
		FirstBytes:   row.FirstBytes,
		LastBytes:    row.LastBytes,
		GrowthBytes:  row.GrowthBytes,
	}
	if row.FirstRows.Valid {
		g.FirstRows = &row.FirstRows.Int64
	}
	if row.LastRows.Valid {
		g.LastRows = &row.LastRows.Int64
	}
	if row.GrowthRows.Valid {
		g.GrowthRows = &row.GrowthRows.Int64
	}
	return g
}

func tableStatFromRow(row storedb.ListTableStatSnapshotsRow) *TableStatSnapshot {
	s := &TableStatSnapshot{
		ID:           row.ID,
		ClusterName:  row.ClusterName,
		NodeHostname: row.NodeHostname,
		SchemaName:   row.SchemaName,
		TableName:    row.TableName,
		CapturedAt:   row.CapturedAt.Time,
	}
	if row.Engine.Valid {
		s.Engine = &row.Engine.String
	}
	if row.RowCount.Valid {
		s.RowCount = &row.RowCount.Int64
	}
	if row.AvgRowLength.Valid {
		s.AvgRowLength = &row.AvgRowLength.Int64
	}
	if row.DataLength.Valid {
		s.DataLength = &row.DataLength.Int64
	}
	if row.IndexLength.Valid {
		s.IndexLength = &row.IndexLength.Int64
	}
	if row.DataFree.Valid {
		s.DataFree = &row.DataFree.Int64
	}
	if row.AutoIncrement.Valid {
		s.AutoIncrement = &row.AutoIncrement.Int64
	}
	return s
}

func indexUsageFromRow(row storedb.ListIndexUsageSnapshotsRow) *IndexUsageSnapshot {
	s := &IndexUsageSnapshot{
		ID:           row.ID,
		ClusterName:  row.ClusterName,
		NodeHostname: row.NodeHostname,
		SchemaName:   row.SchemaName,
		TableName:    row.TableName,
		IndexName:    row.IndexName,
		CapturedAt:   row.CapturedAt.Time,
	}
	if row.RowsRead.Valid {
		s.RowsRead = &row.RowsRead.Int64
	}
	if row.RowsInserted.Valid {
		s.RowsInserted = &row.RowsInserted.Int64
	}
	if row.RowsUpdated.Valid {
		s.RowsUpdated = &row.RowsUpdated.Int64
	}
	if row.RowsDeleted.Valid {
		s.RowsDeleted = &row.RowsDeleted.Int64
	}
	return s
}

func uuidFromPG(p pgtype.UUID) (uuid.UUID, error) {
	if !p.Valid {
		return uuid.UUID{}, fmt.Errorf("null UUID")
	}
	return p.Bytes, nil
}

func textFromPtr(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func int64FromPtr(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func float64FromPtr(v *float64) pgtype.Float8 {
	if v == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *v, Valid: true}
}

func ptrInt64(v pgtype.Int8) int64 {
	if !v.Valid {
		return 0
	}
	return v.Int64
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ── Recommendations (written by ANALYZER, read by HTTP SERVER) ─────────────────

// UpsertRecommendations replaces all recommendations for a (cluster, node) pair
// with the freshly-computed set. Old rows are deleted first so stale findings
// do not accumulate across analysis passes.
func (r *pgClusterRepo) UpsertRecommendations(ctx context.Context, clusterName, nodeHostname string, recs []domain.Recommendation) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("recommendations upsert begin: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM recommendations WHERE cluster_name=$1 AND node_hostname=$2`, clusterName, nodeHostname); err != nil {
		return fmt.Errorf("recommendations delete: %w", err)
	}

	for _, rec := range recs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO recommendations (cluster_name, node_hostname, analyzed_at, severity, category, object, message, suggested_action)
			VALUES ($1, $2, now(), $3, $4, $5, $6, $7)`,
			clusterName, nodeHostname, rec.Severity, rec.Category, rec.Object, rec.Message, rec.SuggestedAction,
		); err != nil {
			return fmt.Errorf("recommendations insert: %w", err)
		}
	}

	return tx.Commit(ctx)
}

// ListRecommendations returns the most recent analysis results for a (cluster, node) pair.
func (r *pgClusterRepo) ListRecommendations(ctx context.Context, clusterName, nodeHostname string) ([]domain.Recommendation, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, node_hostname, analyzed_at, severity, category,
		       COALESCE(object,''), message, COALESCE(suggested_action,'')
		FROM   recommendations
		WHERE  cluster_name=$1 AND node_hostname=$2
		ORDER  BY analyzed_at DESC, id ASC`,
		clusterName, nodeHostname,
	)
	if err != nil {
		return nil, fmt.Errorf("recommendations list: %w", err)
	}
	defer rows.Close()

	var out []domain.Recommendation
	for rows.Next() {
		var rec domain.Recommendation
		if err := rows.Scan(&rec.ID, &rec.ClusterName, &rec.NodeHostname, &rec.AnalyzedAt,
			&rec.Severity, &rec.Category, &rec.Object, &rec.Message, &rec.SuggestedAction); err != nil {
			return nil, fmt.Errorf("recommendations scan: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeleteRecommendationsBefore removes recommendation rows older than cutoff.
func (r *pgClusterRepo) DeleteRecommendationsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM recommendations WHERE analyzed_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("recommendations cleanup: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ── Advisor per-node enrichment ────────────────────────────────────────────────

// UpsertAdvisorMeta stores the PMM host metrics + status blobs for a node,
// replacing any previous row. nil blobs are stored as SQL NULL.
func (r *pgClusterRepo) UpsertAdvisorMeta(ctx context.Context, clusterName, nodeHostname string, hostMetrics, pmmStatus []byte) error {
	var hm, ps any
	if len(hostMetrics) > 0 {
		hm = hostMetrics
	}
	if len(pmmStatus) > 0 {
		ps = pmmStatus
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO advisor_node_meta (cluster_name, node_hostname, analyzed_at, host_metrics, pmm_status)
		VALUES ($1, $2, now(), $3, $4)
		ON CONFLICT (cluster_name, node_hostname)
		DO UPDATE SET analyzed_at = now(), host_metrics = EXCLUDED.host_metrics, pmm_status = EXCLUDED.pmm_status`,
		clusterName, nodeHostname, hm, ps)
	if err != nil {
		return fmt.Errorf("advisor meta upsert: %w", err)
	}
	return nil
}

// GetAdvisorMeta returns the stored host metrics + PMM status JSON blobs for a
// node. Returns (nil, nil, nil) when no row exists.
func (r *pgClusterRepo) GetAdvisorMeta(ctx context.Context, clusterName, nodeHostname string) (hostMetrics, pmmStatus []byte, err error) {
	row := r.pool.QueryRow(ctx, `
		SELECT host_metrics, pmm_status
		FROM   advisor_node_meta
		WHERE  cluster_name = $1 AND node_hostname = $2`,
		clusterName, nodeHostname)
	var hm, ps []byte
	switch scanErr := row.Scan(&hm, &ps); {
	case errors.Is(scanErr, pgx.ErrNoRows):
		return nil, nil, nil
	case scanErr != nil:
		return nil, nil, fmt.Errorf("advisor meta get: %w", scanErr)
	}
	return hm, ps, nil
}

// UpsertServerConfig stores the ANALYZER's server-configuration snapshot for a
// node without touching the PMM blobs (they are written on a different cadence).
func (r *pgClusterRepo) UpsertServerConfig(ctx context.Context, clusterName, nodeHostname string, serverConfig []byte) error {
	var sc any
	if len(serverConfig) > 0 {
		sc = serverConfig
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO advisor_node_meta (cluster_name, node_hostname, analyzed_at, server_config)
		VALUES ($1, $2, now(), $3)
		ON CONFLICT (cluster_name, node_hostname)
		DO UPDATE SET server_config = EXCLUDED.server_config`,
		clusterName, nodeHostname, sc)
	if err != nil {
		return fmt.Errorf("server config upsert: %w", err)
	}
	return nil
}

// GetServerConfig returns the stored server-configuration JSON blob for a node.
// Returns (nil, nil) when no row or no snapshot exists.
func (r *pgClusterRepo) GetServerConfig(ctx context.Context, clusterName, nodeHostname string) ([]byte, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT server_config
		FROM   advisor_node_meta
		WHERE  cluster_name = $1 AND node_hostname = $2`,
		clusterName, nodeHostname)
	var sc []byte
	switch scanErr := row.Scan(&sc); {
	case errors.Is(scanErr, pgx.ErrNoRows):
		return nil, nil
	case scanErr != nil:
		return nil, fmt.Errorf("server config get: %w", scanErr)
	}
	return sc, nil
}

// ── AI performance scores ──────────────────────────────────────────────────────

// AIPerformanceScore is one LLM-assisted health score for a node, produced by the
// SCHEDULER's ai_score probe and read by the HTTP SERVER for the statistics page.
type AIPerformanceScore struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	ComputedAt   time.Time `json:"computed_at"`
	Score        int       `json:"score"` // 0-100
	Rationale    string    `json:"rationale"`
	Model        string    `json:"model"`
	Tokens       int       `json:"tokens"`
	// Details is a JSON object of per-category sub-scores
	// (performance/schema/security/config/capacity -> 0-100). May be nil.
	Details []byte `json:"details,omitempty"`
}

// InsertAIScore appends a new score row for a node.
func (r *pgClusterRepo) InsertAIScore(ctx context.Context, s *AIPerformanceScore) error {
	var details any
	if len(s.Details) > 0 {
		details = s.Details
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO ai_performance_scores (cluster_name, node_hostname, score, rationale, model, tokens, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		s.ClusterName, s.NodeHostname, s.Score, s.Rationale, s.Model, s.Tokens, details)
	if err != nil {
		return fmt.Errorf("ai score insert: %w", err)
	}
	return nil
}

// GetLatestAIScore returns the most recent score for a node, or ErrNotFound when
// no score has been computed yet.
func (r *pgClusterRepo) GetLatestAIScore(ctx context.Context, clusterName, nodeHostname string) (*AIPerformanceScore, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, cluster_name, node_hostname, computed_at, score,
		       COALESCE(rationale,''), COALESCE(model,''), tokens, details
		FROM   ai_performance_scores
		WHERE  cluster_name=$1 AND node_hostname=$2
		ORDER  BY computed_at DESC, id DESC
		LIMIT  1`,
		clusterName, nodeHostname)
	var s AIPerformanceScore
	switch scanErr := row.Scan(&s.ID, &s.ClusterName, &s.NodeHostname, &s.ComputedAt,
		&s.Score, &s.Rationale, &s.Model, &s.Tokens, &s.Details); {
	case errors.Is(scanErr, pgx.ErrNoRows):
		return nil, ErrNotFound
	case scanErr != nil:
		return nil, fmt.Errorf("ai score get: %w", scanErr)
	}
	return &s, nil
}

// ListAIScores returns the most recent score rows for a node (newest first),
// capped at limit. Used for score-trend evidence and history display.
func (r *pgClusterRepo) ListAIScores(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*AIPerformanceScore, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, node_hostname, computed_at, score,
		       COALESCE(rationale,''), COALESCE(model,''), tokens, details
		FROM   ai_performance_scores
		WHERE  cluster_name=$1 AND node_hostname=$2
		ORDER  BY computed_at DESC, id DESC
		LIMIT  $3`,
		clusterName, nodeHostname, limit)
	if err != nil {
		return nil, fmt.Errorf("ai score list: %w", err)
	}
	defer rows.Close()

	var out []*AIPerformanceScore
	for rows.Next() {
		var s AIPerformanceScore
		if err := rows.Scan(&s.ID, &s.ClusterName, &s.NodeHostname, &s.ComputedAt,
			&s.Score, &s.Rationale, &s.Model, &s.Tokens, &s.Details); err != nil {
			return nil, fmt.Errorf("ai score list scan: %w", err)
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// DeleteAIScoresBefore prunes score rows older than cutoff.
func (r *pgClusterRepo) DeleteAIScoresBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM ai_performance_scores WHERE computed_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("ai score cleanup: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ── Cross-process task trigger ─────────────────────────────────────────────────

// RequestTaskTrigger marks a task for immediate execution by the scheduler
// process. Returns ErrNotFound when the task key does not exist.
func (r *pgClusterRepo) RequestTaskTrigger(ctx context.Context, key string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE scheduled_task_definitions SET trigger_requested_at = now() WHERE probe_key = $1`, key)
	if err != nil {
		return fmt.Errorf("request task trigger: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ClaimTriggeredTasks atomically returns and clears the set of tasks whose
// trigger was requested since the last claim. Safe under concurrent schedulers:
// the UPDATE ... RETURNING claims each row exactly once.
func (r *pgClusterRepo) ClaimTriggeredTasks(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`UPDATE scheduled_task_definitions
		 SET    trigger_requested_at = NULL
		 WHERE  trigger_requested_at IS NOT NULL
		 RETURNING probe_key`)
	if err != nil {
		return nil, fmt.Errorf("claim triggered tasks: %w", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, fmt.Errorf("claim triggered scan: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}
