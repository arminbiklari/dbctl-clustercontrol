import apiClient from './client';
import {
  ClusterConfig,
  ClusterStatus,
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
  APIResponse,
} from '@/types';

// Clusters API
export const clustersAPI = {
  list: () => apiClient.get<ClusterConfig[]>('/clusters'),
  get: (cluster: string) => apiClient.get<ClusterConfig>(`/clusters/${cluster}`),
  status: (cluster: string) => apiClient.get<ClusterStatus>(`/clusters/${cluster}/status`),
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
  candidates: (cluster: string) =>
    apiClient.get<ReplicationCandidate[]>(`/clusters/${cluster}/replication/candidates`),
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
