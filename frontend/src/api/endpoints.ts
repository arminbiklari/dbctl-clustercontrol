import apiClient from './client';
import {
  ClusterConfig,
  ClusterStatus,
  InstanceStatus,
  ClusterMetrics,
  InsightOverview,
  InsightRange,
  InsightSlowQueriesResponse,
  InsightGrowthResponse,
  InsightJobsResponse,
  AuthInsightResponse,
  MetricTimeseriesResponse,
  BinlogStatus,
  BinlogEvent,
  BinlogCheckpoint,
  GTIDGapResult,
  SemiSyncNodeStatus,
  ChangeMasterRequest,
  NodeDetail,
  NodeAction,
  UserAccount,
  ReplicationCandidate,
  Job,
  ScheduledRun,
  ScheduledTask,
  Report,
  QueryRequest,
  QueryResult,
  AuditListResponse,
  ProcessEntry,
  SchemaInfo,
  TableStat,
  IndexInfo,
  TableDDL,
  SlowQueryDigest,
  SlowQuerySnapshot,
  VariableChange,
  TableStatSnapshot,
  AdvisorResponse,
  AITopic,
  AIAdviceResponse,
  AIScoreResponse,
  AnomaliesResponse,
  IncidentsResponse,
  AdvisorSettings,
  ModuleSettings,
  MetricDefinition,
  PMMSettings,
  PMMSettingsUpdate,
  QueryAnalyticsResponse,
  QueryTimeseriesResponse,
  AlertContactPoint,
  AlertRule,
  AlertEvent,
  AlertNotification,
  AlertRuleTypeDefinition,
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
    port: node?.port ?? node?.Port ?? 0,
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
    captured_at: raw?.captured_at,
    data_age_seconds: raw?.data_age_seconds,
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

export const insightsAPI = {
  overview: (cluster: string, range: InsightRange = '24h') =>
    apiClient.get<InsightOverview>(`/clusters/${cluster}/insights/overview?range=${range}`),
  metricsTimeseries: (cluster: string, range: InsightRange = '24h', node = 'all') => {
    const p = new URLSearchParams({ range, node });
    return apiClient.get<MetricTimeseriesResponse>(`/clusters/${cluster}/metrics/timeseries?${p.toString()}`);
  },
  slowQueries: (cluster: string, range: InsightRange = '24h', limit = 5) => {
    const p = new URLSearchParams({ range, limit: String(limit) });
    return apiClient.get<InsightSlowQueriesResponse>(`/clusters/${cluster}/insights/slow-queries?${p.toString()}`);
  },
  jobs: (cluster: string, limit = 8) =>
    apiClient.get<InsightJobsResponse>(`/clusters/${cluster}/insights/jobs?limit=${limit}`),
  growth: (cluster: string, range: InsightRange = '24h', limit = 10) => {
    const p = new URLSearchParams({ range, limit: String(limit) });
    return apiClient.get<InsightGrowthResponse>(`/clusters/${cluster}/insights/growth?${p.toString()}`);
  },
  auth: (range: InsightRange = '24h') =>
    apiClient.get<AuthInsightResponse>(`/admin/insights/auth?range=${range}`),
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
  getVariableHistory: (cluster: string, hostname: string, limit: number = 100) =>
    apiClient.get<VariableChange[]>(
      `/clusters/${cluster}/nodes/${hostname}/variables/history?limit=${limit}`
    ),
  ping: (cluster: string, hostname: string) =>
    apiClient.get<{ ok: boolean; latency_ms?: number; error?: string }>(
      `/clusters/${cluster}/nodes/${hostname}/ping`
    ),
};

// Binlog API
export const binlogAPI = {
  status: (cluster: string) => apiClient.get<BinlogStatus>(`/clusters/${cluster}/binlog/status`),
  events: (cluster: string, limit: number = 50, offset: number = 0) =>
    apiClient.get<{ events: BinlogEvent[]; total_count: number }>(
      `/clusters/${cluster}/binlog/events?limit=${limit}&offset=${offset}`
    ),
  checkpoints: (cluster: string, hours: number = 2) =>
    apiClient.get<BinlogCheckpoint[]>(`/clusters/${cluster}/binlog/checkpoints?hours=${hours}`),
  gtidGap: (cluster: string, candidate: string) =>
    apiClient.get<GTIDGapResult>(`/clusters/${cluster}/binlog/gtid-gap?candidate=${encodeURIComponent(candidate)}`),
};

// Semi-sync API
export const semiSyncAPI = {
  status: (cluster: string) =>
    apiClient.get<SemiSyncNodeStatus[]>(`/clusters/${cluster}/semi-sync/status`),
  configure: (cluster: string, masterHost: string, replicaHost: string, enabled: boolean) =>
    apiClient.post(`/clusters/${cluster}/semi-sync/configure`, {
      master_host: masterHost,
      replica_host: replicaHost,
      enabled,
    }),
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
  changeMaster: (cluster: string, data: ChangeMasterRequest) =>
    apiClient.post<Job>(`/clusters/${cluster}/replication/change-master`, data),
  changeMasterDryRun: (cluster: string, data: ChangeMasterRequest) =>
    apiClient.post<Job>(`/clusters/${cluster}/replication/change-master/dry-run`, data),
};

// Users API
export interface PrivilegeSpec {
  db: string;
  table: string;
  privileges: string[];
}

export const usersAPI = {
  list: (cluster: string) =>
    apiClient.get<UserAccount[]>(`/clusters/${cluster}/users`),
  create: (cluster: string, username: string, host: string, password: string, maxUserConnections = 0) =>
    apiClient.post(`/clusters/${cluster}/users`, { username, host, password, max_user_connections: maxUserConnections }),
  drop: (cluster: string, username: string, host: string) =>
    apiClient.delete(`/clusters/${cluster}/users/${encodeURIComponent(username)}?host=${encodeURIComponent(host)}`),
  grants: (cluster: string, username: string, host: string) =>
    apiClient.get<Array<{ grant_sql: string }>>(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/grants?host=${encodeURIComponent(host)}`
    ),
  grant: (cluster: string, username: string, host: string, privSpecs: PrivilegeSpec[]) =>
    apiClient.post(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/grants`,
      { host, privileges: privSpecs }
    ),
  revoke: (cluster: string, username: string, host: string, privSpecs: PrivilegeSpec[]) =>
    apiClient.delete(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/grants`,
      { data: { host, privileges: privSpecs } }
    ),
  changePassword: (cluster: string, username: string, host: string, newPassword: string) =>
    apiClient.put(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/password`,
      { host, new_password: newPassword }
    ),
  lock: (cluster: string, username: string, host: string, lock: boolean) =>
    apiClient.put(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/lock`,
      { host, lock }
    ),
  setLimits: (cluster: string, username: string, host: string, maxUserConnections: number) =>
    apiClient.put(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}/limits`,
      { host, max_user_connections: maxUserConnections }
    ),
  rename: (cluster: string, username: string, host: string, newUsername: string, newHost: string) =>
    apiClient.put(
      `/clusters/${cluster}/users/${encodeURIComponent(username)}`,
      { host, new_username: newUsername, new_host: newHost }
    ),
};

// ── Authentication & local accounts ──────────────────────────────────────────

export interface DbctlAccount {
  id: string;
  username: string;
  role: 'viewer' | 'operator' | 'dba' | 'admin';
  clusters: string[];
  must_change_password: boolean;
  is_active: boolean;
  last_login_at?: string | null;
  created_at: string;
  updated_at: string;
}

export const authAPI = {
  // self-service: change own password
  changeMyPassword: (currentPassword: string, newPassword: string) =>
    apiClient.put('/auth/me/password', {
      current_password: currentPassword,
      new_password: newPassword,
    }),
};

// Admin management of dbctl login accounts (distinct from MySQL users).
export const accountsAPI = {
  list: () => apiClient.get<DbctlAccount[]>(`/admin/users`),
  create: (body: { username: string; password: string; role: string; clusters: string[] }) =>
    apiClient.post<DbctlAccount>(`/admin/users`, body),
  update: (id: string, body: { role: string; clusters: string[]; is_active: boolean }) =>
    apiClient.put(`/admin/users/${id}`, body),
  remove: (id: string) => apiClient.delete(`/admin/users/${id}`),
  resetPassword: (id: string, newPassword: string) =>
    apiClient.post(`/admin/users/${id}/reset-password`, { new_password: newPassword }),
};

// Jobs API
export const jobsAPI = {
  list: () => apiClient.get<Job[]>(`/jobs`),
  get: (jobId: string) => apiClient.get<Job>(`/jobs/${jobId}`),
  scheduled: (limit = 50) => apiClient.get<ScheduledRun[]>(`/jobs/scheduled?limit=${limit}`),
  delete: (id: string) => apiClient.delete(`/jobs/${encodeURIComponent(id)}`),
  purge: (statuses?: string[]) => {
    const qs = statuses?.length ? `?status=${statuses.join(',')}` : '';
    return apiClient.delete(`/jobs${qs}`);
  },
};

// Scheduled Tasks API — list/edit/run the recurring scheduler tasks.
export const tasksAPI = {
  list: () => apiClient.get<ScheduledTask[]>(`/jobs/scheduled/tasks`),
  update: (key: string, body: { enabled?: boolean; interval_seconds?: number }) =>
    apiClient.put(`/jobs/scheduled/tasks/${encodeURIComponent(key)}`, body),
  run: (key: string) =>
    apiClient.post(`/jobs/scheduled/tasks/${encodeURIComponent(key)}/run`, {}),
  runs: (key: string, limit = 50) =>
    apiClient.get<ScheduledRun[]>(`/jobs/scheduled/tasks/${encodeURIComponent(key)}/runs?limit=${limit}`),
};

// Reports API
export const reportsAPI = {
  list: (cluster?: string, limit = 100) => {
    const params = new URLSearchParams();
    if (cluster) params.append('cluster', cluster);
    params.append('limit', limit.toString());
    return apiClient.get<Report[]>(`/reports?${params.toString()}`);
  },
  get: (id: number) => apiClient.get<Report>(`/reports/${id}`),
  listCluster: (cluster: string, limit = 100) =>
    apiClient.get<Report[]>(`/clusters/${cluster}/reports?limit=${limit}`),
  runCluster: (cluster: string) =>
    apiClient.post<Report>(`/clusters/${cluster}/reports/run`, {}),
  getCluster: (cluster: string, id: number) =>
    apiClient.get<Report>(`/clusters/${cluster}/reports/${id}`),
};

export const incidentsAPI = {
  list: (
    cluster: string,
    params: { since?: string; active?: boolean; severity?: string; limit?: number } = {}
  ) => {
    const qs = new URLSearchParams();
    if (params.since) qs.append('since', params.since);
    if (params.active !== undefined) qs.append('active', String(params.active));
    if (params.severity) qs.append('severity', params.severity);
    if (params.limit) qs.append('limit', String(params.limit));
    return apiClient.get<IncidentsResponse>(
      `/clusters/${cluster}/incidents${qs.toString() ? '?' + qs.toString() : ''}`
    );
  },
};

export const alertingAPI = {
  catalog: () => apiClient.get<AlertRuleTypeDefinition[]>('/alerting/catalog'),
  contactPoints: () => apiClient.get<AlertContactPoint[]>('/admin/alerting/contact-points'),
  ruleContactPoints: () => apiClient.get<AlertContactPoint[]>('/alerting/contact-points'),
  createContactPoint: (body: {
    name: string;
    kind: string;
    config: Record<string, any>;
    secret?: string;
    enabled: boolean;
  }) => apiClient.post<AlertContactPoint>('/admin/alerting/contact-points', body),
  updateContactPoint: (id: string, body: {
    name: string;
    kind: string;
    config: Record<string, any>;
    secret?: string;
    enabled: boolean;
  }) => apiClient.put<AlertContactPoint>(`/admin/alerting/contact-points/${id}`, body),
  deleteContactPoint: (id: string) => apiClient.delete(`/admin/alerting/contact-points/${id}`),
  testContactPoint: (id: string) => apiClient.post(`/admin/alerting/contact-points/${id}/test`, {}),
  rules: (cluster: string) => apiClient.get<AlertRule[]>(`/clusters/${cluster}/alert-rules`),
  createRule: (cluster: string, body: AlertRule) =>
    apiClient.post<AlertRule>(`/clusters/${cluster}/alert-rules`, body),
  updateRule: (cluster: string, id: string, body: AlertRule) =>
    apiClient.put<AlertRule>(`/clusters/${cluster}/alert-rules/${id}`, body),
  deleteRule: (cluster: string, id: string) =>
    apiClient.delete(`/clusters/${cluster}/alert-rules/${id}`),
  events: (cluster: string, active = false, limit = 100) =>
    apiClient.get<AlertEvent[]>(`/clusters/${cluster}/alerts/events?active=${active}&limit=${limit}`),
  notifications: (cluster: string, limit = 100) =>
    apiClient.get<AlertNotification[]>(`/clusters/${cluster}/alerts/notifications?limit=${limit}`),
};

// ── Teams API ─────────────────────────────────────────────────────────────────

export interface Team {
  id: string;
  name: string;
  description: string;
  parent_id?: string | null;
  created_at: string;
  updated_at: string;
  sub_teams?: Team[];
  members?: TeamMember[];
}

export interface TeamMember {
  user_id: string;
  username: string;
  role: string;
}

export interface TeamClusterAccess {
  team_id: string;
  cluster_id: string;
  cluster_name: string;
  role: string;
}

export interface TeamSchemaAccess {
  team_id: string;
  cluster_id: string;
  cluster_name: string;
  schemas: string[];
}

export interface MyTeamsResponse {
  memberships: Array<{ team_id: string; team_name: string; parent_id?: string | null }>;
  cluster_roles: Record<string, string>;
  allowed_schemas: Record<string, string[]>;
}

export const teamsAPI = {
  list: () => apiClient.get<Team[]>('/admin/teams'),
  get: (id: string) => apiClient.get<Team>(`/admin/teams/${id}`),
  create: (body: { name: string; description: string; parent_id?: string | null }) =>
    apiClient.post<Team>('/admin/teams', body),
  update: (id: string, body: { name: string; description: string }) =>
    apiClient.put<Team>(`/admin/teams/${id}`, body),
  remove: (id: string) => apiClient.delete(`/admin/teams/${id}`),

  listMembers: (teamId: string) =>
    apiClient.get<TeamMember[]>(`/admin/teams/${teamId}/members`),
  addMember: (teamId: string, userId: string) =>
    apiClient.post(`/admin/teams/${teamId}/members`, { user_id: userId }),
  removeMember: (teamId: string, userId: string) =>
    apiClient.delete(`/admin/teams/${teamId}/members/${userId}`),

  listClusterAccess: (teamId: string) =>
    apiClient.get<TeamClusterAccess[]>(`/admin/teams/${teamId}/cluster-access`),
  setClusterAccess: (teamId: string, clusterId: string, role: string) =>
    apiClient.put(`/admin/teams/${teamId}/cluster-access/${clusterId}`, { role }),
  deleteClusterAccess: (teamId: string, clusterId: string) =>
    apiClient.delete(`/admin/teams/${teamId}/cluster-access/${clusterId}`),

  listSchemaAccess: (teamId: string) =>
    apiClient.get<TeamSchemaAccess[]>(`/admin/teams/${teamId}/schema-access`),
  setSchemaAccess: (teamId: string, clusterId: string, schemas: string[]) =>
    apiClient.put(`/admin/teams/${teamId}/schema-access`, { cluster_id: clusterId, schemas }),
  deleteSchemaAccess: (teamId: string, clusterId: string, schema: string) =>
    apiClient.delete(`/admin/teams/${teamId}/schema-access/${clusterId}/${encodeURIComponent(schema)}`),

  myTeams: () => apiClient.get<MyTeamsResponse>('/auth/me/teams'),
};

// Audit API
export const auditAPI = {
  list: (filters?: {
    cluster?: string;
    action_type?: string;
    username?: string;
    result?: string;
    ip?: string;
    since?: string;
    until?: string;
    page?: number;
    per_page?: number;
  }) => {
    const params = new URLSearchParams();
    if (filters?.cluster) params.append('cluster', filters.cluster);
    if (filters?.action_type) params.append('action_type', filters.action_type);
    if (filters?.username) params.append('username', filters.username);
    if (filters?.result) params.append('result', filters.result);
    if (filters?.ip) params.append('ip', filters.ip);
    if (filters?.since) params.append('since', filters.since);
    if (filters?.until) params.append('until', filters.until);
    if (filters?.page) params.append('page', filters.page.toString());
    if (filters?.per_page) params.append('per_page', filters.per_page.toString());
    return apiClient.get<AuditListResponse>(
      `/audit/log${params.toString() ? '?' + params.toString() : ''}`
    );
  },
  exportCSV: (filters?: {
    cluster?: string;
    action_type?: string;
    username?: string;
    result?: string;
    since?: string;
    until?: string;
  }) => {
    const params = new URLSearchParams({ export: 'csv' });
    if (filters?.cluster) params.append('cluster', filters.cluster);
    if (filters?.action_type) params.append('action_type', filters.action_type);
    if (filters?.username) params.append('username', filters.username);
    if (filters?.result) params.append('result', filters.result);
    if (filters?.since) params.append('since', filters.since);
    if (filters?.until) params.append('until', filters.until);
    return apiClient.get<Blob>(`/audit/log?${params.toString()}`);
  },
};

// ── DBA Operations APIs ────────────────────────────────────────────────

// Process List API
export const processlistAPI = {
  list: (cluster: string, hostname: string) =>
    apiClient.get<{ processes: ProcessEntry[]; count: number }>(
      `/clusters/${cluster}/nodes/${hostname}/processlist`
    ),
  kill: (cluster: string, hostname: string, id: number, killType: 'connection' | 'query') =>
    apiClient.post<Job>(
      `/clusters/${cluster}/nodes/${hostname}/processlist/${id}/kill`,
      { kill_type: killType }
    ),
};

// Schema API
export const schemaAPI = {
  listSchemas: (cluster: string, hostname: string) =>
    apiClient.get<SchemaInfo[]>(
      `/clusters/${cluster}/nodes/${hostname}/schemas`
    ),
  listTables: (cluster: string, hostname: string, db: string) =>
    apiClient.get<TableStat[]>(
      `/clusters/${cluster}/nodes/${hostname}/schemas/${db}/tables`
    ),
  getIndexes: (cluster: string, hostname: string, db: string, table: string) =>
    apiClient.get<IndexInfo[]>(
      `/clusters/${cluster}/nodes/${hostname}/schemas/${db}/tables/${table}/indexes`
    ),
  getTableDDL: (cluster: string, hostname: string, db: string, table: string) =>
    apiClient.get<TableDDL>(
      `/clusters/${cluster}/nodes/${hostname}/schemas/${db}/tables/${table}/ddl`
    ),
  snapshotTables: (cluster: string, hostname: string, db: string) =>
    apiClient.post(
      `/clusters/${cluster}/nodes/${hostname}/schemas/${db}/tables/snapshot`,
      {}
    ),
  tableHistory: (cluster: string, hostname: string, db: string, table?: string, days?: number) => {
    const params = new URLSearchParams();
    if (table) params.append('table', table);
    if (days) params.append('days', days.toString());
    return apiClient.get<TableStatSnapshot[]>(
      `/clusters/${cluster}/nodes/${hostname}/schemas/${db}/tables/history${params.toString() ? '?' + params.toString() : ''}`
    );
  },
};

// Performance Advisor API
export const advisorAPI = {
  get: (cluster: string, hostname: string, db?: string) => {
    const params = new URLSearchParams();
    if (db) params.append('db', db);
    return apiClient.get<AdvisorResponse>(
      `/clusters/${cluster}/nodes/${hostname}/advisor${params.toString() ? '?' + params.toString() : ''}`
    );
  },
};

// Smart Performance Advisor (AI-powered, phase 2)
export const aiAdvisorAPI = {
  // AI advice can take 1-3 minutes on slow local models (Ollama, freellmapi).
  // Override the global 30s axios timeout with 3 minutes for this call only.
  getAdvice: (cluster: string, hostname: string, topic: AITopic) =>
    apiClient.post<AIAdviceResponse>(
      `/clusters/${cluster}/nodes/${hostname}/ai-advice`,
      { topic },
      { timeout: 180_000 }
    ),
  getScore: (cluster: string, hostname: string) =>
    apiClient.get<AIScoreResponse>(`/clusters/${cluster}/nodes/${hostname}/ai-score`),
  getAnomalies: (cluster: string, hostname: string) =>
    apiClient.get<AnomaliesResponse>(`/clusters/${cluster}/nodes/${hostname}/anomalies`),
};

export const queryAnalyticsAPI = {
  get: (
    cluster: string,
    hostname: string,
    params: { time_range?: string; group_by?: 'query' | 'db' | 'user' }
  ) => {
    const p = new URLSearchParams();
    if (params.time_range) p.append('time_range', params.time_range);
    if (params.group_by) p.append('group_by', params.group_by);
    return apiClient.get<QueryAnalyticsResponse>(
      `/clusters/${cluster}/nodes/${hostname}/query-analytics${p.toString() ? '?' + p.toString() : ''}`
    );
  },
  timeseries: (
    cluster: string,
    hostname: string,
    params: { dimension: 'query' | 'db' | 'user'; key?: string; time_range?: string; bucket?: number }
  ) => {
    const p = new URLSearchParams();
    p.append('dimension', params.dimension);
    if (params.key) p.append('key', params.key);
    if (params.time_range) p.append('time_range', params.time_range);
    if (params.bucket) p.append('bucket', String(params.bucket));
    return apiClient.get<QueryTimeseriesResponse>(
      `/clusters/${cluster}/nodes/${hostname}/query-analytics/timeseries?${p.toString()}`
    );
  },
};

// Application settings — PMM observability integration
export const settingsAPI = {
  getPMM: () => apiClient.get<PMMSettings>(`/admin/settings/pmm`),
  updatePMM: (body: PMMSettingsUpdate) =>
    apiClient.put<PMMSettings>(`/admin/settings/pmm`, body),
  testPMM: (body: Partial<PMMSettingsUpdate>) =>
    apiClient.post<{ ok: boolean; error?: string }>(`/admin/settings/pmm/test`, body),
  getAdvisor: () => apiClient.get<AdvisorSettings>(`/admin/settings/advisor`),
  updateAdvisor: (body: AdvisorSettings) =>
    apiClient.put<AdvisorSettings>(`/admin/settings/advisor`, body),
  getModules: () => apiClient.get<ModuleSettings>(`/admin/settings/modules`),
  updateModules: (body: ModuleSettings) =>
    apiClient.put<ModuleSettings>(`/admin/settings/modules`, body),
};

export const observabilityAPI = {
  catalog: () => apiClient.get<MetricDefinition[]>(`/observability/catalog`),
};

// Slow Query API
export const slowQueryAPI = {
  list: (cluster: string, hostname: string, sort?: string, limit?: number) => {
    const params = new URLSearchParams();
    if (sort) params.append('sort', sort);
    if (limit) params.append('limit', limit.toString());
    return apiClient.get<SlowQueryDigest[]>(
      `/clusters/${cluster}/nodes/${hostname}/slow-queries${params.toString() ? '?' + params.toString() : ''}`
    );
  },
  takeSnapshot: (cluster: string, hostname: string) =>
    apiClient.post(
      `/clusters/${cluster}/nodes/${hostname}/slow-queries/snapshot`,
      {}
    ),
  history: (cluster: string, hours?: number) => {
    const params = new URLSearchParams();
    if (hours) params.append('hours', hours.toString());
    return apiClient.get<SlowQuerySnapshot[]>(
      `/clusters/${cluster}/slow-queries/history${params.toString() ? '?' + params.toString() : ''}`
    );
  },
};

// Health check
export const healthAPI = {
  check: () => apiClient.get(`/health`),
};
