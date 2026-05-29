// API Response envelope
export interface APIResponse<T> {
  data: T;
  error?: string;
  timestamp: string;
}

// Cluster configuration
export interface ClusterConfig {
  name: string;
  instance_name?: string;
  node_count: number;
  database_count: number;
  replication_user: string;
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
export interface ClusterMetrics {
  cluster_name: string;
  master_uptime: number;
  avg_replica_lag: number;
  max_replica_lag: number;
  connection_count: number;
  qps: number;
  health_percentage: number;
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

// Jobs
export interface Job {
  id: string;
  type: string;
  cluster: string;
  status: 'pending' | 'running' | 'done' | 'failed';
  started_at: string;
  completed_at?: string;
  error?: string;
  steps?: JobStep[];
}

export interface JobStep {
  number: number;
  name: string;
  status: 'pending' | 'ok' | 'failed';
  target?: string;
  detail?: string;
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
