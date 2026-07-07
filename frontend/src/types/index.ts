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
  // Freshness of the underlying scheduler samples (data is read from PostgreSQL,
  // not queried live). Absent before the first poll completes.
  captured_at?: string;
  data_age_seconds?: number;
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

export type InsightRange = '1h' | '3h' | '12h' | '24h' | '7d' | '30d';

export interface InsightOverview {
  cluster_name: string;
  range: InsightRange;
  since: string;
  until: string;
  health: {
    total_nodes: number;
    reachable_nodes: number;
    health_percentage: number;
    max_replica_lag: number;
    active_incidents: number;
    critical_incidents: number;
  };
  latest_report?: Report;
}

export interface MetricTimelinePoint {
  ts: string;
  qps?: number;
  threads_connected?: number;
  threads_running?: number;
  slow_queries?: number;
  slow_queries_delta?: number;
  replica_lag?: number;
  reachable?: boolean;
  buffer_pool_hit_ratio?: number;
  rows_read?: number;
  rows_inserted?: number;
  rows_updated?: number;
  rows_deleted?: number;
  deadlocks?: number;
  rows_read_delta?: number;
  rows_inserted_delta?: number;
  rows_updated_delta?: number;
  rows_deleted_delta?: number;
  deadlocks_delta?: number;
}

export interface MetricNodeSeries {
  node_hostname: string;
  points: MetricTimelinePoint[];
}

export interface MetricTimeseriesResponse {
  cluster_name: string;
  range: InsightRange;
  since: string;
  until: string;
  bucket_sec: number;
  series: MetricNodeSeries[];
}

export interface InsightSlowQuery {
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
  sum_no_index_used?: number;
  sum_no_good_index_used?: number;
}

export interface InsightSlowQueriesResponse {
  cluster_name: string;
  range: InsightRange;
  since: string;
  until: string;
  queries: InsightSlowQuery[];
}

export interface InsightGrowthTable {
  cluster_name: string;
  node_hostname: string;
  schema_name: string;
  table_name: string;
  first_seen_at: string;
  last_seen_at: string;
  first_bytes: number;
  last_bytes: number;
  growth_bytes: number;
  first_rows?: number;
  last_rows?: number;
  growth_rows?: number;
}

export interface InsightGrowthResponse {
  cluster_name: string;
  range: InsightRange;
  since: string;
  until: string;
  tables: InsightGrowthTable[];
  coverage?: {
    sample_count: number;
    table_count: number;
    last_sample_at?: string;
    last_probe_at?: string;
    latest_run_rows?: number;
  };
  empty_reason?: string;
}

export interface InsightJobsResponse {
  cluster_name: string;
  latest_jobs: Job[];
  scheduled_runs: ScheduledRun[];
  failed_jobs: number;
  failed_runs: number;
}

export interface AuthUserSummary {
  username: string;
  success: number;
  failed: number;
  total: number;
}

export interface AuthInsightResponse {
  range: InsightRange;
  since: string;
  until: string;
  total_attempts: number;
  failed_attempts: number;
  success_count: number;
  refresh_errors?: number;
  by_user: AuthUserSummary[];
  by_action: Record<string, number>;
  recent_failures: AuditEntry[];
  recent_refresh_failures?: AuditEntry[];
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

export type NodeAction = 'maintenance' | 'unmaintenance' | 'promote' | 'drain';

// User accounts
export interface UserAccount {
  username: string;
  host: string;
  account_locked: boolean;
  password_expired: boolean;
  max_user_connections: number;
}

// Binlog checkpoints and GTID gap (replication improvement, phase 2)
export interface BinlogCheckpoint {
  id: number;
  cluster_name: string;
  node_hostname: string;
  checkpoint_at: string;
  gtid_executed: string;
  binlog_file: string;
  binlog_pos: number;
}

export interface GTIDGapResult {
  candidate: string;
  master_checkpoint_at?: string;
  master_gtid: string;
  candidate_gtid: string;
  gap_gtids: string;
  has_gap: boolean;
}

export interface SemiSyncStatus {
  master_enabled: boolean;
  slave_enabled: boolean;
  master_clients: number;
  wait_no_slave: boolean;
  plugin_loaded: boolean;
}

export interface SemiSyncNodeStatus {
  hostname: string;
  status?: SemiSyncStatus;
  error?: string;
}

export interface ChangeMasterRequest {
  new_master?: string;
  mode?: 'planned' | 'emergency';
  skip_master_check?: boolean;
  allow_backup_node?: boolean;
  allow_data_node?: boolean;
  wait_timeout?: number;
  read_only_timeout_secs?: number;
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

// ScheduledRun is one execution of a recurring background collection probe
// (cluster_poll, slow_query, table_stat, index_usage).
export interface ScheduledRun {
  id: number;
  probe_key: string;
  started_at: string;
  finished_at?: string;
  status: 'running' | 'ok' | 'failed';
  clusters_seen: number;
  nodes_seen: number;
  rows_written: number;
  error_msg?: string;
  log_output?: string;
}

// ScheduledTask mirrors the Go store.ScheduledTaskDefinition enriched by the
// scheduler with last_run / next_run_at / status for the Tasks table.
export type TaskType = 'collection' | 'monitoring' | 'cleanup' | 'report';
export type TaskStatus = 'waiting' | 'running' | 'disabled' | 'error';

export interface ScheduledTask {
  probe_key: string;
  display_name: string;
  description: string;
  task_type: TaskType;
  enabled: boolean;
  interval_seconds: number;
  created_at: string;
  updated_at: string;
  trigger_requested_at?: string;
  last_run?: ScheduledRun;
  next_run_at?: string;
  status?: TaskStatus;
}

// Report is a generated periodic/manual report. payload is the aggregated JSON.
export interface Report {
  id: number;
  cluster_name: string;
  report_type: string;
  period_start?: string;
  period_end?: string;
  generated_at: string;
  payload: Record<string, any>;
}

export type AlertContactKind = 'email' | 'webhook' | 'mattermost';
export type AlertRuleType = 'metric_threshold' | 'incident_threshold' | 'query_advisor' | 'report_delivery';
export type AlertSeverity = 'critical' | 'warning' | 'info';

export interface AlertContactPoint {
  id: string;
  name: string;
  kind: AlertContactKind;
  config: Record<string, any>;
  secret_set: boolean;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface AlertRule {
  id?: string;
  cluster_name: string;
  name: string;
  rule_type: AlertRuleType;
  source: string;
  metric_key: string;
  operator: '>' | '>=' | '<' | '<=' | '==' | '!=';
  threshold?: number;
  duration_seconds: number;
  severity: AlertSeverity;
  window_seconds: number;
  labels: Record<string, any>;
  contact_point_ids: string[];
  enabled: boolean;
  beta: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface AlertEvent {
  id: string;
  rule_id: string;
  cluster_name: string;
  dedupe_key: string;
  status: 'firing' | 'resolved';
  severity: AlertSeverity;
  current_value?: number;
  threshold?: number;
  message: string;
  first_seen_at: string;
  last_seen_at: string;
  resolved_at?: string;
  payload: Record<string, any>;
}

export interface AlertNotification {
  id: string;
  event_id?: string;
  rule_id?: string;
  contact_point_id?: string;
  status: 'pending' | 'sent' | 'failed';
  attempts: number;
  last_error: string;
  response: string;
  sent_at?: string;
  created_at: string;
}

export interface AlertMetricDefinition {
  key: string;
  label: string;
  description: string;
  unit: string;
}

export interface AlertRuleTypeDefinition {
  rule_type: AlertRuleType;
  label: string;
  metrics: AlertMetricDefinition[];
}

export interface IncidentEvent {
  id: number;
  cluster_name: string;
  node_hostname: string;
  metric: string;
  kind: 'spike' | 'drop' | 'trend' | 'saturation' | 'flap';
  severity: 'critical' | 'warning' | 'info';
  score: number;
  observed?: number;
  baseline?: number;
  unit?: string;
  description: string;
  started_at: string;
  last_seen_at: string;
  resolved_at?: string;
  active: boolean;
  assessment?: string;
  assessment_model?: string;
  assessed_at?: string;
}

export interface IncidentsResponse {
  incidents: IncidentEvent[];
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
  ip_address: string;
  http_method: string;
  api_path: string;
  action: string;
  cluster: string;
  node?: string;
  details?: Record<string, any>;
  result: string;
  error?: string;
  status_code: number;
  duration_ms: number;
  request_id: string;
}

export interface AuditListResponse {
  entries: AuditEntry[];
  total: number;
  page: number;
  per_page: number;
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
  monitor_user?: string;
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
  monitor_user?: string;
  cred_backend: CredBackend;
  vault_db_repl_role?: string;
}

export interface ClusterUpdateInput {
  instance_name?: string;
  mysql_port?: number;
  monitor_user?: string;
  cred_backend?: CredBackend;
  vault_db_repl_role?: string;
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
  monitor_user?: string;
  /** null/omit = don't change; "" = empty password (passwordless MySQL for local dev) */
  monitor_password?: string | null;
  vault_db_repl_role?: string;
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

// Schema table-stat history (growth trends / performance advisor)
export interface TableStatSnapshot {
  id: number;
  cluster_name: string;
  node_hostname: string;
  schema_name: string;
  table_name: string;
  captured_at: string;
  engine?: string;
  row_count?: number;
  avg_row_length?: number;
  data_length?: number;
  index_length?: number;
  data_free?: number;
  auto_increment?: number;
}

// Performance Advisor
export type Severity = 'critical' | 'warning' | 'info';

export interface Recommendation {
  severity: Severity;
  category: string;
  object: string;
  message: string;
  suggested_action: string;
}

// Optional PMM-sourced metrics for the analyzed node (any field may be null).
// cpu_busy / mem_used / disk_io_util are fractions 0..1 (rendered as percentages).
export interface HostMetrics {
  source: string;
  qps: number | null;
  threads_running: number | null;
  buffer_pool_hit_ratio: number | null;
  cpu_busy: number | null;
  mem_used: number | null;
  disk_io_util: number | null;
}

// PMM enrichment status for the advisor run — lets the UI explain why PMM data
// is or isn't present instead of silently omitting it.
export interface PMMStatus {
  configured: boolean;
  analyzer_enabled: boolean;
  lookback_days: number;
  matched_series: boolean;
  note?: string;
}

export interface AdvisorResponse {
  recommendations: Recommendation[];
  host_metrics: HostMetrics | null;
  pmm: PMMStatus | null;
}

// Smart Performance Advisor (AI-powered, phase 2).
export type AITopic = 'slow_query' | 'index' | 'security' | 'innodb' | 'metrics' | 'config' | 'all';

export interface AIAdviceResponse {
  topic: string;
  advice: string;
  model: string;
  tokens_used: number;
  redacted_count: number;
  redacted_kinds: string[];
}

export interface AIScorePoint {
  score: number;
  computed_at: string;
}

export interface AIScoreResponse {
  score: number;
  subscores?: Record<string, number>;
  rationale: string;
  model: string;
  computed_at: string;
  history?: AIScorePoint[];
}

// Incident Radar (anomaly detection).
export interface AnomalyEvent {
  metric: string;
  kind: 'spike' | 'drop' | 'trend' | 'saturation' | 'flap';
  severity: 'critical' | 'warning' | 'info';
  score: number;
  observed?: number;
  baseline?: number;
  unit?: string;
  description: string;
  started_at: string;
  last_seen_at: string;
  active: boolean;
  assessment?: string;
  assessment_model?: string;
  assessed_at?: string;
}

export interface AnomaliesResponse {
  anomalies: AnomalyEvent[];
}

export interface IndexUsageSnapshot {
  id: number;
  cluster_name: string;
  node_hostname: string;
  schema_name: string;
  table_name: string;
  index_name: string;
  captured_at: string;
  rows_read?: number;
  rows_inserted?: number;
  rows_updated?: number;
  rows_deleted?: number;
}

// PMM observability integration settings. The password is write-only: reads
// return whether one is stored, not the value.
export interface PMMSettings {
  pmm_enabled: boolean;
  pmm_address: string;
  pmm_username: string;
  pmm_password_set: boolean;
  pmm_tls_skip_verify: boolean;
  pmm_analyzer_enabled: boolean;
  pmm_lookback_days: number;
}

// Per-analyzer enable/disable config for the Performance Advisor. analyzer_disabled
// holds the keys (== recommendation categories) of the checks that are switched off.
export interface AdvisorSettings {
  analyzer_disabled: string[];
}

export interface PMMSettingsUpdate {
  pmm_enabled: boolean;
  pmm_address: string;
  pmm_username: string;
  pmm_password?: string; // omit to leave unchanged; "" to clear
  pmm_tls_skip_verify: boolean;
  pmm_analyzer_enabled: boolean;
  pmm_lookback_days: number;
}

export interface FeatureToggleSettings {
  enabled: boolean;
}

export interface AlertingModuleSettings {
  enabled: boolean;
  mode: 'reports';
}

export interface ProxyModuleSettings {
  enabled: boolean;
  kind: 'proxysql' | 'haproxy' | 'mixed';
}

export interface ModuleSettings {
  observability: FeatureToggleSettings;
  alerting: AlertingModuleSettings;
  incidents: FeatureToggleSettings;
  proxy: ProxyModuleSettings;
  backups: FeatureToggleSettings;
  node_lifecycle: FeatureToggleSettings;
  agent: FeatureToggleSettings;
  governance: FeatureToggleSettings;
}

export interface MetricDefinition {
  name: string;
  display_name: string;
  unit: string;
  source: string;
  table: string;
  dimensions: string[];
  description: string;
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

// Query Analytics (QAN) — aggregated metrics from the query_analytics probe

export interface QueryAnalyticsItem {
  digest?: string;
  schema_name?: string;
  user_name?: string;
  query_sample?: string;
  query_count: number;
  query_time_ms: number;
  query_time_avg_ms?: number;
  query_time_max_ms?: number;
  lock_time_ms: number;
  rows_sent: number;
  rows_examined: number;
  rows_affected: number;
  no_index_used?: number;
  query_time_pct: number;
  stmt_type?: string;
}

export interface QueryAnalyticsResponse {
  group_by: 'query' | 'db' | 'user';
  time_range: string;
  since: string;
  until: string;
  total_query_time_ms: number;
  items: QueryAnalyticsItem[];
}

export interface QueryTimeseriesPoint {
  bucket: string;
  query_count: number;
  query_time_ms: number;
  query_time_avg_ms: number;
  lock_time_ms: number;
  rows_sent: number;
  rows_examined: number;
}

export interface QueryTimeseriesResponse {
  dimension: 'query' | 'db' | 'user';
  key: string;
  since: string;
  until: string;
  bucket_sec: number;
  points: QueryTimeseriesPoint[];
}
