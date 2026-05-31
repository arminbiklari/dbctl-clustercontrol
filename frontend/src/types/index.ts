// API Response envelope
export interface APIResponse<T> {
  data: T;
  error?: string;
  timestamp: string;
}

// Cluster configuration — mirrors the Go ClusterSummary struct returned by GET /clusters
export interface ClusterConfig {
  id?: string;
  name: string;
  instance_name?: string;
  node_count: number;
  database_count?: number; // not returned by the current API; kept for forward-compat
  replication_user: string;
  cred_backend?: string;
  created_at?: string;
}

// Node/Instance information
export interface Node {
  hostname: string;
  host: string;
  port: number;
}

export interface InstanceStatus {
  hostname: string;
  host: string;
  port: number;
  reachable: boolean;
  /** "master" | "replica" | "unknown" */
  role: string;
  is_master: boolean;
  server_version: string;
  uptime: number;
  connect_error?: string;
  replica_status?: ReplicaStatus;
  binlog_coordinates?: BinlogCoordinates;
}

export interface ReplicaStatus {
  io_running: 'Yes' | 'No';
  sql_running: 'Yes' | 'No';
  seconds_behind_source: number;
  gtid_caught_up: boolean;
  relay_log_file?: string;
  relay_log_pos?: number;
  executed_gtid_set?: string;
  retrieved_gtid_set?: string;
}

export interface BinlogCoordinates {
  binlog_file: string;
  binlog_pos: number;
  gtid_set?: string;
}

export interface ClusterStatus {
  cluster_name: string;
  instance_name?: string;
  nodes: InstanceStatus[];
  timestamp: string;
}

// Metrics
export interface ReplicaLagEntry {
  hostname: string;
  lag_seconds: number;
}

/** Per-node live counters from SHOW GLOBAL STATUS. */
export interface NodeMetrics {
  hostname: string;
  role: string;            // master | replica | unknown
  reachable: boolean;
  uptime: number;          // seconds; -1 = unavailable
  connection_count: number;// -1 = unavailable
  threads_running: number;
  qps: number;             // -1 = unavailable
  slow_queries: number;
  replica_lag: number;     // seconds behind source; -1 = master/unavailable
}

export interface ClusterMetrics {
  cluster_name: string;
  /** Master node uptime in seconds; -1 = unavailable */
  master_uptime: number;
  avg_replica_lag: number;
  max_replica_lag: number;
  /** Cluster-wide total connections; -1 = unavailable */
  connection_count: number;
  threads_running: number;
  /** Cluster-wide total QPS; -1 = unavailable */
  qps: number;
  slow_queries: number;
  health_percentage: number;
  /** Current lag snapshot per replica (not historical) */
  replica_lag: ReplicaLagEntry[];
  /** Per-node breakdown of all counters */
  nodes: NodeMetrics[];
  timestamp: string;
}

// Binlog
export interface BinlogStatus {
  master_binlog_file: string;
  master_binlog_pos: number;
  master_gtid?: string;
  replica_lag_per_node: Record<string, number>;
  timestamp: string;
}

export interface BinlogEvent {
  timestamp: string;
  log_file: string;
  log_pos: number;
  event_type: string;
  user?: string;
  database?: string;
  query?: string;
}

// Node management
export interface NodeDetail {
  hostname: string;
  host: string;
  port: number;
  is_master: boolean;
  server_version: string;
  uptime: number;
  status: InstanceStatus;
  variables: Record<string, string>;
  grants?: string[];
}

export type NodeAction = 'maintenance' | 'promote' | 'drain';

// User accounts
export interface UserAccount {
  username: string;
  host: string;
  account_locked: boolean;
  password_expired: boolean;
}

// Replication
export interface ReplicationCandidate {
  node_status?: InstanceStatus;
  eligible: boolean;
  score: number;
  reasons?: string[];
  disqualifications?: string[];
}

// Jobs — mirror the Go jobs.Job / jobs.Step structs exactly.
export type JobStatus = 'pending' | 'running' | 'done' | 'failed' | 'canceled';

export interface Job {
  id: string;
  type: string;
  cluster: string;
  status: JobStatus;
  started_at: string;
  updated_at?: string;
  finished_at?: string;
  error?: string;
  result?: any;
  steps?: JobStep[];
}

export interface JobStep {
  number: number;
  name: string;
  status: 'ok' | 'failed' | 'running';
  target?: string;
  detail?: string;
  timestamp?: string;
}

// Query execution
export interface QueryRequest {
  query: string;
  timeout?: number;
  is_whitelist?: boolean;
}

export interface QueryResult {
  rows: Record<string, any>[];
  columns: string[];
  execution_time_ms: number;
  audit_id: string;
  rows_affected?: number;
}

// Audit log
export interface AuditEntry {
  id: string;
  timestamp: string;
  user: string;
  action: 'query' | 'promote' | 'failover' | 'create_user' | 'drop_user' | 'change_config';
  cluster: string;
  node?: string;
  details?: Record<string, any>;
  result: string;
  error?: string;
}

// Auth
export interface AuthUser {
  username: string;
  role: 'viewer' | 'operator' | 'admin' | 'dba';
  clusters: string[];
}

export interface AuthToken {
  token: string;
  expires_at: string;
}

// ── Cluster Management (CRUD) ─────────────────────────────────────────────────

export type CredBackend = 'store' | 'vault_db_engine';

export interface ClusterFull {
  id: string;
  name: string;
  instance_name: string;
  mysql_port: number;
  replication_user: string;
  management_user: string;
  cred_backend: CredBackend;
  vault_db_repl_role?: string;
  vault_db_mgmt_role?: string;
  nodes?: NodeRecord[];
  created_at: string;
  updated_at: string;
}

export interface NodeRecord {
  id: string;
  cluster_id: string;
  hostname: string;
  host: string;
  port: number;
  ssh_port: number;
  proxysql_reader_weight: number;
  is_backup_node: boolean;
  is_data_node: boolean;
  created_at: string;
  updated_at: string;
}

export interface ClusterCreateInput {
  name: string;
  instance_name?: string;
  mysql_port?: number;
  replication_user?: string;
  management_user?: string;
  cred_backend: CredBackend;
  vault_db_repl_role?: string;
  vault_db_mgmt_role?: string;
}

export interface ClusterUpdateInput {
  instance_name?: string;
  mysql_port?: number;
  replication_user?: string;
  management_user?: string;
  cred_backend?: CredBackend;
  vault_db_repl_role?: string;
  vault_db_mgmt_role?: string;
}

export interface NodeInput {
  hostname: string;
  host: string;
  port?: number;
  ssh_port?: number;
  proxysql_reader_weight?: number;
  is_backup_node?: boolean;
  is_data_node?: boolean;
}

export interface CredentialInput {
  cred_backend: CredBackend;
  /** null/omit = don't change; "" = empty password (passwordless MySQL) */
  replication_password?: string | null;
  management_password?: string | null;
  vault_db_repl_role?: string;
  vault_db_mgmt_role?: string;
}

export interface CredentialTestResult {
  cluster: string;
  backend: CredBackend;
  node?: string;
  user?: string;
  status: 'ok' | 'credential_error' | 'connection_failed';
  error?: string;
}

export interface AdminStatus {
  db: string;
  vault: string;
}

// Filter/Search
export interface ClusterFilter {
  search?: string;
  health_min?: number;
  node_count_min?: number;
  node_count_max?: number;
}

export interface NodeFilter {
  search?: string;
  role?: 'master' | 'replica';
  status?: 'healthy' | 'lagging' | 'down';
}

// ── DBA Operations ────────────────────────────────────────────────────

// Process Management
export interface ProcessEntry {
  id: number;
  user: string;
  host: string;
  db: string;
  command: string;
  time_sec: number;
  state: string;
  info: string;
  time_ms: number;
  rows_sent: number;
  rows_examined: number;
}

// Schema Browser
export interface SchemaInfo {
  name: string;
}

export interface TableStat {
  name: string;
  engine: string;
  row_count: number;
  avg_row_length: number;
  data_length_mb: number;
  index_length_mb: number;
  free_length_mb: number;
  collation: string;
  comment: string;
}

export interface IndexInfo {
  table: string;
  non_unique: number;
  key_name: string;
  seq_in_index: number;
  column_name: string;
  collation: string;
  cardinality: number;
  index_type: string;
  comment: string;
  visible: string;
}

export interface TableDDL {
  table: string;
  ddl: string;
}

// Slow Query Analysis
export interface SlowQueryDigest {
  digest: string;
  schema_name: string;
  query_sample: string;
  exec_count: number;
  total_latency_ms: number;
  avg_latency_ms: number;
  max_latency_ms: number;
  avg_rows_examined: number;
  avg_rows_sent: number;
}

export interface SlowQuerySnapshot {
  id: number;
  cluster_name: string;
  node_hostname: string;
  snapshot_at: string;
  digest: string;
  schema_name?: string;
  query_sample?: string;
  exec_count?: number;
  total_latency_ms?: number;
  avg_latency_ms?: number;
  max_latency_ms?: number;
  avg_rows_examined?: number;
  avg_rows_sent?: number;
}

// Variables Management
export interface VariableChange {
  id: number;
  cluster_name: string;
  node_hostname: string;
  variable_name: string;
  old_value?: string;
  new_value: string;
  changed_by: string;
  changed_at: string;
}
