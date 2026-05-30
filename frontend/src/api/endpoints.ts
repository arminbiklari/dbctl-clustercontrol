import apiClient from './client';
import {
  ClusterConfig,
  ClusterStatus,
  InstanceStatus,
  ClusterMetrics,
  BinlogStatus,
  BinlogEvent,
  NodeDetail,
  NodeAction,
  UserAccount,
  ReplicationCandidate,
  Job,
  QueryRequest,
  QueryResult,
  AuditEntry,
} from '@/types';

// The dbctld API serializes Go structs with PascalCase keys for the live
// inspection result (InspectResult / NodeStatus / CandidateScore). The UI
// components consume the normalized snake_case shapes declared in types/, so
// these helpers translate the raw payloads at the boundary.
function normalizeInstanceStatus(ni: any): InstanceStatus {
  const node = ni?.node ?? ni?.Node ?? {};
  const s = ni?.status ?? ni?.Status ?? {};
  const rs = s?.ReplicaStatus ?? null;
  const ms = s?.MasterStatus ?? null;
  const isMaster: boolean = s?.IsMaster ?? false;
  const role: string = s?.Role ?? (isMaster ? 'master' : rs ? 'replica' : 'unknown');
  return {
    hostname: s?.Hostname ?? node?.Hostname ?? '',
    host: s?.Host ?? node?.Host ?? '',
    port: node?.Port ?? 0,
    reachable: s?.Reachable ?? false,
    role,
    is_master: isMaster,
    server_version: s?.ServerVersion ?? '',
    uptime: 0,
    connect_error: ni?.connect_error ?? ni?.ConnectError ?? '',
    replica_status: rs
      ? {
          io_running: rs.IORunning,
          sql_running: rs.SQLRunning,
          seconds_behind_source: rs.SecondsBehindSource,
          gtid_caught_up: rs.GTIDCaughtUp,
          relay_log_file: rs.RelayLogFile,
          relay_log_pos: rs.ExecMasterLogPos,
          executed_gtid_set: rs.ExecutedGTIDSet,
          retrieved_gtid_set: rs.RetrievedGTIDSet,
        }
      : undefined,
    binlog_coordinates: ms
      ? { binlog_file: ms.File, binlog_pos: ms.Position, gtid_set: ms.GTIDSet }
      : undefined,
  };
}

function normalizeClusterStatus(raw: any): ClusterStatus {
  const nodes = raw?.Nodes ?? raw?.nodes ?? [];
  return {
    cluster_name: raw?.ClusterName ?? raw?.cluster_name ?? '',
    instance_name: raw?.InstanceName ?? raw?.instance_name,
    nodes: nodes.map(normalizeInstanceStatus),
    timestamp: raw?.timestamp ?? new Date().toISOString(),
  };
}

function normalizeCandidate(raw: any): ReplicationCandidate {
  const ns = raw?.NodeStatus ?? raw?.node_status ?? null;
  return {
    node_status: ns ? normalizeInstanceStatus({ status: ns }) : undefined,
    eligible: raw?.Eligible ?? raw?.eligible ?? false,
    score: raw?.Score ?? raw?.score ?? 0,
    reasons: raw?.Reasons ?? raw?.reasons ?? [],
    disqualifications: raw?.Disqualifications ?? raw?.disqualifications ?? [],
  };
}

// Clusters API
export const clustersAPI = {
  list: () => apiClient.get<ClusterConfig[]>('/clusters'),
  get: (cluster: string) => apiClient.get<ClusterConfig>(`/clusters/${cluster}`),
  status: async (cluster: string): Promise<ClusterStatus> => {
    const raw = await apiClient.get<any>(`/clusters/${cluster}/status`);
    return normalizeClusterStatus(raw);
  },
  metrics: (cluster: string) => apiClient.get<ClusterMetrics>(`/clusters/${cluster}/metrics`),
};

// Nodes API
export const nodesAPI = {
  list: (cluster: string) => apiClient.get(`/clusters/${cluster}/nodes`),
  get: (cluster: string, hostname: string) =>
    apiClient.get<NodeDetail>(`/clusters/${cluster}/nodes/${hostname}`),
  action: (cluster: string, hostname: string, action: NodeAction, data?: any) =>
    apiClient.post<Job>(
      `/clusters/${cluster}/nodes/${hostname}/action`,
      { action, ...data }
    ),
  getVariables: (cluster: string, hostname: string) =>
    apiClient.get<Record<string, string>>(
      `/clusters/${cluster}/nodes/${hostname}/variables`
    ),
  setVariable: (cluster: string, hostname: string, variable: string, value: string) =>
    apiClient.post(`/clusters/${cluster}/nodes/${hostname}/variables`, {
      variable_name: variable,
      new_value: value,
    }),
};

// Binlog API
export const binlogAPI = {
  status: (cluster: string) => apiClient.get<BinlogStatus>(`/clusters/${cluster}/binlog/status`),
  events: (cluster: string, limit: number = 50, offset: number = 0) =>
    apiClient.get<{ events: BinlogEvent[]; total_count: number }>(
      `/clusters/${cluster}/binlog/events?limit=${limit}&offset=${offset}`
    ),
};

// Query Execution API
export const queryAPI = {
  execute: (cluster: string, hostname: string, request: QueryRequest) =>
    apiClient.post<QueryResult>(
      `/clusters/${cluster}/nodes/${hostname}/query`,
      request
    ),
  validateQuery: (query: string) =>
    apiClient.post<{ valid: boolean; error?: string }>(`/query/validate`, { query }),
  getWhitelist: () =>
    apiClient.get<Array<{ name: string; query: string; description?: string }>>(`/query/whitelist`),
};

// Replication API
export const replicationAPI = {
  status: (cluster: string) =>
    apiClient.get(`/clusters/${cluster}/replication`),
  candidates: async (cluster: string): Promise<ReplicationCandidate[]> => {
    const raw = await apiClient.get<any[]>(`/clusters/${cluster}/replication/candidates`);
    return (raw ?? []).map(normalizeCandidate);
  },
  changeMaster: (cluster: string, data: any) =>
    apiClient.post<Job>(`/clusters/${cluster}/replication/change-master`, data),
  changeMasterDryRun: (cluster: string, data: any) =>
    apiClient.post<Job>(`/clusters/${cluster}/replication/change-master/dry-run`, data),
};

// Users API
export const usersAPI = {
  list: (cluster: string) =>
    apiClient.get<UserAccount[]>(`/clusters/${cluster}/users`),
  create: (cluster: string, username: string, host: string, password: string) =>
    apiClient.post(`/clusters/${cluster}/users`, { username, host, password }),
  drop: (cluster: string, username: string, host: string) =>
    apiClient.delete(`/clusters/${cluster}/users/${username}?host=${host}`),
  grants: (cluster: string, username: string, host: string) =>
    apiClient.get<Array<{ grant_sql: string }>>(
      `/clusters/${cluster}/users/${username}/grants?host=${host}`
    ),
  grant: (cluster: string, username: string, host: string, privileges: string, database: string) =>
    apiClient.post(
      `/clusters/${cluster}/users/${username}/grants`,
      { host, privileges, database }
    ),
  revoke: (cluster: string, username: string, host: string, database: string) =>
    apiClient.delete(
      `/clusters/${cluster}/users/${username}/grants?host=${host}&database=${database}`
    ),
};

// Jobs API
export const jobsAPI = {
  list: () => apiClient.get<Job[]>(`/jobs`),
  get: (jobId: string) => apiClient.get<Job>(`/jobs/${jobId}`),
};

// Audit API
export const auditAPI = {
  list: (filters?: {
    cluster?: string;
    action_type?: string;
    limit?: number;
    offset?: number;
  }) => {
    const params = new URLSearchParams();
    if (filters?.cluster) params.append('cluster', filters.cluster);
    if (filters?.action_type) params.append('action_type', filters.action_type);
    if (filters?.limit) params.append('limit', filters.limit.toString());
    if (filters?.offset) params.append('offset', filters.offset.toString());
    return apiClient.get<AuditEntry[]>(
      `/audit/log${params.toString() ? '?' + params.toString() : ''}`
    );
  },
};

// Health check
export const healthAPI = {
  check: () => apiClient.get(`/health`),
};
