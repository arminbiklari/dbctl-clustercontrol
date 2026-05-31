package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

	// SetEncryptedReplicationPassword stores an AES-GCM encrypted blob (nonce||ciphertext).
	SetEncryptedReplicationPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error
	// SetEncryptedManagementPassword stores an AES-GCM encrypted blob (nonce||ciphertext).
	SetEncryptedManagementPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error
	// GetEncryptedPasswords returns the stored encrypted blobs; either may be nil.
	GetEncryptedPasswords(ctx context.Context, clusterID uuid.UUID) (replEnc, mgmtEnc []byte, err error)

	// Variable changes audit trail
	InsertVariableChange(ctx context.Context, vc *VariableChange) error
	ListVariableChanges(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*VariableChange, error)

	// Slow query snapshots
	InsertSlowQuerySnapshot(ctx context.Context, s *SlowQuerySnapshot) error
	ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*SlowQuerySnapshot, error)
}

type pgClusterRepo struct{ pool *Pool }

// NewClusterRepo returns a PostgreSQL-backed ClusterRepo.
func NewClusterRepo(pool *Pool) ClusterRepo { return &pgClusterRepo{pool: pool} }

// ── List ──────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) List(ctx context.Context) ([]*ClusterSummary, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT c.id, c.name, c.instance_name, c.replication_user, c.cred_backend, c.created_at,
		       COUNT(n.id) AS node_count
		FROM clusters c
		LEFT JOIN cluster_nodes n ON n.cluster_id = c.id
		GROUP BY c.id
		ORDER BY c.name
	`)
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	defer rows.Close()

	var result []*ClusterSummary
	for rows.Next() {
		s := &ClusterSummary{}
		var backend string
		if err := rows.Scan(&s.ID, &s.Name, &s.InstanceName, &s.ReplicationUser,
			&backend, &s.CreatedAt, &s.NodeCount); err != nil {
			return nil, fmt.Errorf("scan cluster summary: %w", err)
		}
		s.CredBackend = CredBackend(backend)
		result = append(result, s)
	}
	return result, rows.Err()
}

// ── Get ───────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) Get(ctx context.Context, name string) (*Cluster, error) {
	c := &Cluster{}
	var backend string
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, instance_name, mysql_port, replication_user, management_user,
		       cred_backend, vault_db_repl_role, vault_db_mgmt_role, created_at, updated_at
		FROM clusters WHERE name = $1
	`, name).Scan(
		&c.ID, &c.Name, &c.InstanceName, &c.MySQLPort,
		&c.ReplicationUser, &c.ManagementUser,
		&backend, &c.VaultDBReplRole, &c.VaultDBMgmtRole,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("cluster %q: %w", name, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("get cluster %q: %w", name, err)
	}
	c.CredBackend = CredBackend(backend)

	nodes, err := r.ListNodes(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	c.Nodes = nodes
	return c, nil
}

// GetByID fetches a cluster by UUID (used internally).
func (r *pgClusterRepo) getByID(ctx context.Context, id uuid.UUID) (*Cluster, error) {
	c := &Cluster{}
	var backend string
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, instance_name, mysql_port, replication_user, management_user,
		       cred_backend, vault_db_repl_role, vault_db_mgmt_role, created_at, updated_at
		FROM clusters WHERE id = $1
	`, id).Scan(
		&c.ID, &c.Name, &c.InstanceName, &c.MySQLPort,
		&c.ReplicationUser, &c.ManagementUser,
		&backend, &c.VaultDBReplRole, &c.VaultDBMgmtRole,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CredBackend = CredBackend(backend)
	return c, nil
}

// ── Create ────────────────────────────────────────────────────────────────────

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

	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `
		INSERT INTO clusters (name, instance_name, mysql_port, replication_user, management_user,
		                      cred_backend, vault_db_repl_role, vault_db_mgmt_role)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id
	`,
		in.Name, in.InstanceName, mysqlPort, replUser, in.ManagementUser,
		string(backend), in.VaultDBReplRole, in.VaultDBMgmtRole,
	).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("create cluster: %w", err)
	}

	c, err := r.getByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c.Nodes = []*Node{}
	return c, nil
}

// ── Update ────────────────────────────────────────────────────────────────────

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
	if in.CredBackend != nil {
		c.CredBackend = *in.CredBackend
	}
	if in.VaultDBReplRole != nil {
		c.VaultDBReplRole = *in.VaultDBReplRole
	}
	if in.VaultDBMgmtRole != nil {
		c.VaultDBMgmtRole = *in.VaultDBMgmtRole
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE clusters
		SET instance_name=$1, mysql_port=$2, replication_user=$3, management_user=$4,
		    cred_backend=$5, vault_db_repl_role=$6, vault_db_mgmt_role=$7,
		    updated_at=NOW()
		WHERE id=$8
	`,
		c.InstanceName, c.MySQLPort, c.ReplicationUser, c.ManagementUser,
		string(c.CredBackend), c.VaultDBReplRole, c.VaultDBMgmtRole, c.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("update cluster: %w", err)
	}
	return r.Get(ctx, name)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) Delete(ctx context.Context, name string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM clusters WHERE name = $1`, name)
	if err != nil {
		return fmt.Errorf("delete cluster: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("cluster %q: %w", name, ErrNotFound)
	}
	return nil
}

// ── Nodes ─────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) ListNodes(ctx context.Context, clusterID uuid.UUID) ([]*Node, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_id, hostname, host, port, ssh_port,
		       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
		FROM cluster_nodes
		WHERE cluster_id = $1
		ORDER BY proxysql_reader_weight, hostname
	`, clusterID)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	defer rows.Close()

	var result []*Node
	for rows.Next() {
		n := &Node{}
		if err := rows.Scan(&n.ID, &n.ClusterID, &n.Hostname, &n.Host, &n.Port,
			&n.SSHPort, &n.ProxySQLReaderWeight, &n.IsBackupNode, &n.IsDataNode,
			&n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan node: %w", err)
		}
		result = append(result, n)
	}
	return result, rows.Err()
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

	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `
		INSERT INTO cluster_nodes
		    (cluster_id, hostname, host, port, ssh_port, proxysql_reader_weight, is_backup_node, is_data_node)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id
	`, clusterID, in.Hostname, in.Host, port, sshPort, weight, in.IsBackupNode, in.IsDataNode).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("add node: %w", err)
	}

	n := &Node{}
	err = r.pool.QueryRow(ctx, `
		SELECT id, cluster_id, hostname, host, port, ssh_port,
		       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
		FROM cluster_nodes WHERE id = $1
	`, id).Scan(&n.ID, &n.ClusterID, &n.Hostname, &n.Host, &n.Port,
		&n.SSHPort, &n.ProxySQLReaderWeight, &n.IsBackupNode, &n.IsDataNode,
		&n.CreatedAt, &n.UpdatedAt)
	return n, err
}

func (r *pgClusterRepo) UpdateNode(ctx context.Context, clusterID uuid.UUID, hostname string, in *NodeInput) (*Node, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE cluster_nodes
		SET host=$1, port=$2, ssh_port=$3, proxysql_reader_weight=$4,
		    is_backup_node=$5, is_data_node=$6, updated_at=NOW()
		WHERE cluster_id=$7 AND hostname=$8
	`, in.Host, in.Port, in.SSHPort, in.ProxySQLReaderWeight,
		in.IsBackupNode, in.IsDataNode, clusterID, hostname)
	if err != nil {
		return nil, fmt.Errorf("update node: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, fmt.Errorf("node %q: %w", hostname, ErrNotFound)
	}

	n := &Node{}
	err = r.pool.QueryRow(ctx, `
		SELECT id, cluster_id, hostname, host, port, ssh_port,
		       proxysql_reader_weight, is_backup_node, is_data_node, created_at, updated_at
		FROM cluster_nodes WHERE cluster_id=$1 AND hostname=$2
	`, clusterID, hostname).Scan(&n.ID, &n.ClusterID, &n.Hostname, &n.Host, &n.Port,
		&n.SSHPort, &n.ProxySQLReaderWeight, &n.IsBackupNode, &n.IsDataNode,
		&n.CreatedAt, &n.UpdatedAt)
	return n, err
}

func (r *pgClusterRepo) DeleteNode(ctx context.Context, clusterID uuid.UUID, hostname string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM cluster_nodes WHERE cluster_id=$1 AND hostname=$2`,
		clusterID, hostname)
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("node %q: %w", hostname, ErrNotFound)
	}
	return nil
}

// ── Encrypted Passwords ───────────────────────────────────────────────────────

func (r *pgClusterRepo) SetEncryptedReplicationPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE clusters SET repl_pwd_enc=$1, updated_at=NOW() WHERE id=$2`, enc, clusterID)
	return err
}

func (r *pgClusterRepo) SetEncryptedManagementPassword(ctx context.Context, clusterID uuid.UUID, enc []byte) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE clusters SET mgmt_pwd_enc=$1, updated_at=NOW() WHERE id=$2`, enc, clusterID)
	return err
}

func (r *pgClusterRepo) GetEncryptedPasswords(ctx context.Context, clusterID uuid.UUID) (replEnc, mgmtEnc []byte, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT repl_pwd_enc, mgmt_pwd_enc FROM clusters WHERE id=$1`, clusterID,
	).Scan(&replEnc, &mgmtEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("cluster id %s: %w", clusterID, ErrNotFound)
	}
	return replEnc, mgmtEnc, err
}

// ── Variable Changes (Audit Trail) ────────────────────────────────────────────

func (r *pgClusterRepo) InsertVariableChange(ctx context.Context, vc *VariableChange) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO variable_changes (cluster_name, node_hostname, variable_name, old_value, new_value, changed_by, changed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, vc.ClusterName, vc.NodeHostname, vc.VariableName, vc.OldValue, vc.NewValue, vc.ChangedBy, vc.ChangedAt)
	return err
}

func (r *pgClusterRepo) ListVariableChanges(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*VariableChange, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, node_hostname, variable_name, old_value, new_value, changed_by, changed_at
		FROM variable_changes
		WHERE cluster_name = $1 AND node_hostname = $2
		ORDER BY changed_at DESC
		LIMIT $3
	`, clusterName, nodeHostname, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var changes []*VariableChange
	for rows.Next() {
		vc := &VariableChange{}
		if err := rows.Scan(&vc.ID, &vc.ClusterName, &vc.NodeHostname, &vc.VariableName, &vc.OldValue, &vc.NewValue, &vc.ChangedBy, &vc.ChangedAt); err != nil {
			return nil, err
		}
		changes = append(changes, vc)
	}
	return changes, rows.Err()
}

// ── Slow Query Snapshots ──────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertSlowQuerySnapshot(ctx context.Context, s *SlowQuerySnapshot) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO slow_query_snapshots (cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
										  exec_count, total_latency_ms, avg_latency_ms, max_latency_ms, avg_rows_examined, avg_rows_sent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, s.ClusterName, s.NodeHostname, s.SnapshotAt, s.Digest, s.SchemaName, s.QuerySample,
		s.ExecCount, s.TotalLatencyMs, s.AvgLatencyMs, s.MaxLatencyMs, s.AvgRowsExamined, s.AvgRowsSent)
	return err
}

func (r *pgClusterRepo) ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*SlowQuerySnapshot, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
			   exec_count, total_latency_ms, avg_latency_ms, max_latency_ms, avg_rows_examined, avg_rows_sent
		FROM slow_query_snapshots
		WHERE cluster_name = $1 AND node_hostname = $2 AND snapshot_at >= $3
		ORDER BY snapshot_at DESC
	`, clusterName, nodeHostname, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snapshots []*SlowQuerySnapshot
	for rows.Next() {
		s := &SlowQuerySnapshot{}
		if err := rows.Scan(&s.ID, &s.ClusterName, &s.NodeHostname, &s.SnapshotAt, &s.Digest, &s.SchemaName, &s.QuerySample,
			&s.ExecCount, &s.TotalLatencyMs, &s.AvgLatencyMs, &s.MaxLatencyMs, &s.AvgRowsExamined, &s.AvgRowsSent); err != nil {
			return nil, err
		}
		snapshots = append(snapshots, s)
	}
	return snapshots, rows.Err()
}

// ── Jobs (Persistence) ───────────────────────────────────────────────────────
// These methods implement the jobs.Store interface for persisting job data to PostgreSQL.

// JobRow represents a job row in the database (for type compatibility).
type JobRow struct {
	ID        string
	Type      string
	Cluster   string
	Status    string
	StartedAt time.Time
	UpdatedAt time.Time
	FinishedAt *time.Time
	ErrorMsg  *string
	Result    *string
	CreatedAt time.Time
}

// StepRow represents a job step row in the database (for type compatibility).
type StepRow struct {
	Number    int
	Name      string
	Target    string
	Status    string
	Detail    *string
	Timestamp time.Time
}

func (r *pgClusterRepo) InsertJob(ctx context.Context, jobID, jobType, cluster string, startedAt time.Time) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO jobs (id, job_type, cluster_name, status, started_at, updated_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, jobID, jobType, cluster, "pending", startedAt, startedAt, startedAt)
	return err
}

func (r *pgClusterRepo) UpdateJob(ctx context.Context, jobID, status, errorMsg string, finishedAt *time.Time, resultJSON []byte, updatedAt time.Time) error {
	var resultVal interface{} = nil
	if len(resultJSON) > 0 {
		resultVal = resultJSON
	}

	errorPtr := (*string)(nil)
	if errorMsg != "" {
		errorPtr = &errorMsg
	}

	_, err := r.pool.Exec(ctx, `
		UPDATE jobs
		SET status = $1, updated_at = $2, finished_at = $3, error_msg = $4, result = $5
		WHERE id = $6
	`, status, updatedAt, finishedAt, errorPtr, resultVal, jobID)
	return err
}

func (r *pgClusterRepo) AppendJobStep(ctx context.Context, jobID string, stepNumber int, stepName, target, status, detail string, ts time.Time) error {
	detailPtr := (*string)(nil)
	if detail != "" {
		detailPtr = &detail
	}

	_, err := r.pool.Exec(ctx, `
		INSERT INTO job_steps (job_id, step_number, name, target, status, detail, ts)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, jobID, stepNumber, stepName, target, status, detailPtr, ts)
	return err
}
