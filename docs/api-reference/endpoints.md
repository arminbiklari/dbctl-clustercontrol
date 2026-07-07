# API Endpoints Reference

**Base URL**: `/api/v1`  
**Source**: `internal/api/server.go` — all routes registered in `New(cfg, deps)`

Authentication is mandatory on all `/api` paths except public ones. Two methods:
- `Authorization: Bearer <access-token>` — JWT from `POST /auth/login`
- `X-API-Key: <key>` — static machine key scoped by `server.api_key_role` and `server.api_key_clusters` (defaults to admin/all clusters for backward compatibility)

---

## Middleware Chain

Every `/api/v1` request passes through (in order):

| # | Middleware | Source |
|---|---|---|
| 1 | `middleware.RequestID` | chi/v5 stdlib |
| 2 | `middleware.RealIP` | chi/v5 stdlib |
| 3 | `middleware.Recoverer` | chi/v5 stdlib |
| 4 | `apimiddleware.SecurityHeaders` | `internal/api/middleware/security.go` |
| 5 | `apimiddleware.CORS(allowedOrigins)` | `internal/api/middleware/security.go` (if configured) |
| 6 | `middleware.Timeout(55s)` | chi/v5 stdlib |
| 7 | `loggingMiddleware` | `internal/api/server.go` |
| 8 | `apimiddleware.Authenticator(apiKey, verifier)` | `internal/api/middleware/auth.go` |
| 9 | `apimiddleware.RateLimit(rps, burst)` | `internal/api/middleware/security.go` (if rps > 0) |
| 10 | `apimiddleware.AuditMiddleware(auditLog, logReads)` | `internal/api/middleware/audit.go` |

Per-route middleware (applied after the above):
- `adminOnly` = `RBACMiddleware(RoleAdmin)`
- `dbaUp` = `RBACMiddleware(RoleDBA, RoleAdmin)`
- `opUp` = `RBACMiddleware(RoleOperator, RoleDBA, RoleAdmin)`
- `clusterAccess` = `ClusterAccessMiddleware(log)` — checks user's `Clusters` ACL against `{cluster}` path param

---

## Health

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/health` | No | — | Liveness probe | — | `{"status":"ok","version":"v0.4.0-3"}` |
| GET | `/server/capabilities` | Yes | any | Runtime capability registry. Panel-managed module settings override top-level bootstrap config (`observability`, `alerting`, `proxy`, etc.). Frontend uses this to hide disabled modules and read-only write surfaces. | — | `{"write_mode":true,"features":{"observability":true,"alerting":false,...}}` |
| GET | `/observability/catalog` | Yes | any | Stable metric catalog for dashboards, reporting rules, incident evidence and future exports. | — | `[{name, display_name, unit, source, table, dimensions, description}]` |

---

## Authentication

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| POST | `/auth/login` | No | — | Authenticate user. Sets `refresh_token` httpOnly cookie. | `{"username":"alice","password":"..."}` | `{"access_token":"eyJ..."}` |
| POST | `/auth/refresh` | No | — | Rotate refresh token (reads httpOnly cookie, single-use). | — | `{"access_token":"eyJ..."}` |
| POST | `/auth/logout` | Yes | any | Invalidate current refresh token. | — | `204` |
| GET | `/auth/me` | Yes | any | Current user identity and permissions. | — | `{"username":"alice","role":"dba","clusters":["prod"]}` |
| PUT | `/auth/me/password` | Yes | any | Change own password (requires current password; invalidates all sessions). | `{"current_password":"...","new_password":"..."}` | `204` |

---

## Admin — User Accounts

Routes at `/admin/users`. All require `adminOnly` middleware.

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/admin/users` | Yes | admin | List all dbctld user accounts. | — | `[{id, username, role, clusters, is_active, last_login_at}]` |
| POST | `/admin/users` | Yes | admin | Create a new user. Password minimum 12 characters. | `{"username":"bob","password":"...","role":"dba","clusters":["prod"]}` | `{id, username, role, clusters}` |
| PUT | `/admin/users/{id}` | Yes | admin | Update user. Blocked if demoting/disabling the last active admin (409). | `{"role":"viewer","clusters":["staging"],"is_active":true}` | `{user}` |
| DELETE | `/admin/users/{id}` | Yes | admin | Delete user. Blocked if last active admin (409). | — | `204` |
| POST | `/admin/users/{id}/reset-password` | Yes | admin | Generate new random password. Sets `must_change_password=true`. | — | `{"new_password":"..."}` |

---

## Admin — Status & Settings

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/admin/status` | Yes | any | System status: DB connectivity, Vault reachability, component versions. | — | `{"database":"connected","vault":"connected","version":"..."}` |
| GET | `/admin/settings/pmm` | Yes | any | Get PMM integration settings (password redacted). | — | `{"address":"...","enabled":true,"analyzer_enabled":true}` |
| PUT | `/admin/settings/pmm` | Yes | admin | Update PMM settings. Password encrypted with AES-256-GCM before storage. | `{"address":"https://pmm.example.com","username":"admin","password":"...","enabled":true,"analyzer_enabled":true}` | `204` |
| POST | `/admin/settings/pmm/test` | Yes | admin | Test PMM connectivity by running a PromQL query. | — | `{"ok":true}` or `{"ok":false,"error":"..."}` |
| GET | `/admin/settings/advisor` | Yes | any | Analyzer settings (disabled categories). | — | `{"analyzer_disabled":["unused_index"],"lookback_days":7}` |
| PUT | `/admin/settings/advisor` | Yes | admin | Update analyzer settings. | `{"analyzer_disabled":["workload","redundant_index"],"lookback_days":14}` | `204` |
| GET | `/admin/settings/modules` | Yes | any | Panel-managed rollout settings for dbctl modules. Config file values remain bootstrap defaults. | — | `{"observability":{"enabled":true},"alerting":{"enabled":false,"mode":"reports"},"proxy":{"enabled":false,"kind":"proxysql"}}` |
| PUT | `/admin/settings/modules` | Yes | admin | Update module rollout settings. Current phase only changes API/UI capabilities; action engines still require later phases. | `{"observability":{"enabled":true},"alerting":{"enabled":true,"mode":"reports"},"proxy":{"enabled":true,"kind":"proxysql"},...}` | `204` |

---

## Clusters

Routes at `/clusters`. `clusterAccess` middleware applied to all `/{cluster}/` sub-routes.

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters` | Yes | any | List clusters accessible to current user (filtered by user's `clusters` ACL). | — | `[{id, name, instance_name, mysql_port, cred_backend, node_count}]` |
| POST | `/clusters` | Yes | admin | Create cluster. Store backend clusters require a monitor user for read-only MySQL operations. Management credentials are never stored. | `{"name":"prod","instance_name":"prod-01","mysql_port":3306,"monitor_user":"dbctl_monitor","cred_backend":"store"}` | `{cluster}` |
| GET | `/clusters/{cluster}` | Yes | any | Cluster configuration detail. | — | `{id, name, instance_name, mysql_port, monitor_user, cred_backend, nodes, created_at}` |
| PUT | `/clusters/{cluster}` | Yes | admin | Update cluster configuration. | `{"instance_name":"prod-02"}` | `{cluster}` |
| DELETE | `/clusters/{cluster}` | Yes | admin | Delete cluster and all associated nodes. | — | `204` |
| GET | `/clusters/{cluster}/status` | Yes | any | Live concurrent probe: connects to all nodes and returns replication status. | — | `{cluster_name, nodes:[{hostname, role, reachable, replication_running, seconds_behind_master, gtid_set}]}` |
| GET | `/clusters/{cluster}/metrics` | Yes | any | Latest metrics snapshot (QPS, threads, connections, uptime) for all nodes. | — | `{nodes:[{hostname, qps, threads_running, connections, uptime_seconds}]}` |
| PUT | `/clusters/{cluster}/credentials` | Yes | admin | Set stored monitor credentials. Encrypted with `pkg/core/crypto` AES-256-GCM before storage. Write/admin MySQL operations require per-request `X-DB-Username` / `X-DB-Password` instead. | `{"monitor_user":"dbctl_monitor","monitor_password":"..."}` | `204` |
| GET | `/clusters/{cluster}/credentials/test` | Yes | admin | Test configured credentials against all nodes. | — | `{nodes:[{hostname, monitor_ok, error}]}` |
| GET | `/clusters/{cluster}/binlog/status` | Yes | dba/admin | Master binary log position and GTID set. | — | `{file, position, gtid_set, binlog_do_db, binlog_ignore_db}` |
| GET | `/clusters/{cluster}/binlog/events` | Yes | dba/admin | Binary log events. Query params: `?file=&start_pos=&limit=`. | — | `[{log_name, pos, event_type, server_id, end_log_pos, info}]` |

---

## Nodes

Sub-routes of `/clusters/{cluster}/nodes`. All inherit `clusterAccess`.

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters/{cluster}/nodes` | Yes | any | List nodes with role and connectivity status. | — | `[{id, hostname, host, port, is_backup_node, is_data_node}]` |
| POST | `/clusters/{cluster}/nodes` | Yes | admin | Add node to cluster. | `{"hostname":"db-r1.example.com","host":"10.0.0.11","port":3306,"is_backup_node":false}` | `{node}` |
| GET | `/clusters/{cluster}/nodes/{hostname}` | Yes | any | Full node detail: role, version, InnoDB summary, replication state. | — | `{hostname, role, server_version, reachable, replication:{...}, innodb:{...}}` |
| PUT | `/clusters/{cluster}/nodes/{hostname}` | Yes | admin | Update node config. | `{"host":"10.0.0.12","port":3306,"is_backup_node":true}` | `{node}` |
| DELETE | `/clusters/{cluster}/nodes/{hostname}` | Yes | admin | Remove node. | — | `204` |
| POST | `/clusters/{cluster}/nodes/{hostname}/action` | Yes | admin | Node action. Requires live MySQL admin credentials in `X-DB-Username` / `X-DB-Password`. | `{"action":"restart_mysql"}` | `{job_id}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/variables` | Yes | any | MySQL system variables. Query param: `?filter=innodb`. | — | `[{name, value}]` |
| POST | `/clusters/{cluster}/nodes/{hostname}/variables` | Yes | admin | Set variable. Requires live MySQL admin credentials and records `variable_changes`. | `{"name":"innodb_flush_log_at_trx_commit","value":"2","scope":"global"}` | `204` |
| GET | `/clusters/{cluster}/nodes/{hostname}/variables/history` | Yes | any | Variable change history (who changed what, when). | — | `[{variable_name, old_value, new_value, changed_by, changed_at}]` |
| POST | `/clusters/{cluster}/nodes/{hostname}/query` | Yes | dba | Execute query. Validated by `internal/query/executor.go` before execution. SELECT without LIMIT gets LIMIT 1000. | `{"query":"SELECT * FROM users"}` | `{"rows":[...],"columns":[...],"execution_time_ms":12}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/processlist` | Yes | any | Current processlist. | — | `[{id, user, host, db, command, time, state, info}]` |
| POST | `/clusters/{cluster}/nodes/{hostname}/processlist/{id}/kill` | Yes | admin | Kill process by connection ID. Requires live MySQL admin credentials. | — | `204` |
| GET | `/clusters/{cluster}/nodes/{hostname}/schemas` | Yes | any | List databases on node. | — | `[{schema_name, table_count, total_size_mb}]` |
| GET | `/clusters/{cluster}/nodes/{hostname}/innodb-status` | Yes | any | Full SHOW ENGINE INNODB STATUS text. | — | `{"status":"..."}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/slow-queries` | Yes | any | Slow query snapshots from PostgreSQL. Params: `?from=&to=&limit=`. | — | `[{digest, avg_latency_ms, call_count, rows_examined, no_index_count, last_seen}]` |
| POST | `/clusters/{cluster}/nodes/{hostname}/slow-queries/snapshot` | Yes | operator | Trigger immediate slow query collection using monitor credentials. | — | `{rows_collected}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/advisor` | Yes | dba/admin | Performance recommendations. Reads from `recommendations` table — no live MySQL query. | — | `{"recommendations":[{severity, category, object, message, suggested_action}],"host_metrics":{...},"pmm_status":{...}}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/query-analytics` | Yes | any | Query analytics digest. | — | `[{digest_text, calls, avg_latency_ms, p95_latency_ms, rows_examined}]` |

---

## Schema

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters/{cluster}/nodes/{hostname}/schemas/{db}/tables` | Yes | any | Tables with engine, row count, sizes. | — | `[{table_name, engine, row_count, data_size_mb, index_size_mb, free_size_mb}]` |
| POST | `/clusters/{cluster}/nodes/{hostname}/schemas/{db}/tables/snapshot` | Yes | operator | Capture table statistics snapshot now. | — | `{rows_collected}` |
| GET | `/clusters/{cluster}/nodes/{hostname}/schemas/{db}/tables/history` | Yes | any | Historical table size from snapshots. | — | `[{captured_at, table_name, row_count, data_size_mb}]` |
| GET | `/clusters/{cluster}/nodes/{hostname}/schemas/{db}/tables/{table}/indexes` | Yes | any | Index list with usage stats. | — | `[{index_name, columns, unique, reads, writes}]` |
| GET | `/clusters/{cluster}/nodes/{hostname}/schemas/{db}/tables/{table}/ddl` | Yes | any | SHOW CREATE TABLE output. | — | `{"ddl":"CREATE TABLE ..."}` |
| GET | `/clusters/{cluster}/slow-queries/history` | Yes | any | Cross-node slow query history for cluster. | — | `[{node_hostname, digest, avg_latency_ms, captured_at}]` |

---

## Replication

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters/{cluster}/replication` | Yes | any | Replication status all nodes (role, lag, GTID, IO/SQL thread state). | — | `{nodes:[{hostname, role, io_running, sql_running, seconds_behind_master, executed_gtid_set}]}` |
| GET | `/clusters/{cluster}/replication/candidates` | Yes | any | Ranked replica candidates (`internal/mysql/replication/analyzer.go:RankCandidates`). | — | `[{hostname, score, eligible, reasons, disqualifications}]` |
| POST | `/clusters/{cluster}/replication/change-master` | Yes | admin | Initiate failover (async job). Requires live MySQL admin credentials; dry-run remains available to any authenticated user with cluster access. | `{"preferred_master":"db-r1.example.com","dry_run":false,"wait_replica_timeout_seconds":30}` | `{"job_id":"uuid"}` |
| POST | `/clusters/{cluster}/replication/change-master/dry-run` | Yes | any | Dry-run failover — returns planned steps without executing. | `{"preferred_master":"db-r1.example.com"}` | `{"steps":[{name, target, detail}],"new_master":"db-r1.example.com"}` |
| POST | `/clusters/{cluster}/nodes/{hostname}/replication/delay` | Yes | admin | Set `CHANGE MASTER TO MASTER_DELAY=N`. Requires live MySQL admin credentials. | `{"delay_seconds":60}` | `204` |
| POST | `/clusters/{cluster}/nodes/{hostname}/replication/stop` | Yes | admin | STOP REPLICA on this node. Requires live MySQL admin credentials. | — | `204` |
| POST | `/clusters/{cluster}/nodes/{hostname}/replication/start` | Yes | admin | START REPLICA on this node. Requires live MySQL admin credentials. | — | `204` |

---

## MySQL Users (per cluster)

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters/{cluster}/users` | Yes | any | List MySQL user accounts on master. | — | `[{username, host, account_locked, password_expired, max_user_connections}]` |
| POST | `/clusters/{cluster}/users` | Yes | admin | Create MySQL user. Requires live MySQL admin credentials. | `{"username":"app_user","host":"%","password":"...","privileges":[{"db":"myapp","table":"*","privs":["SELECT","INSERT"]}]}` | `204` |
| GET | `/clusters/{cluster}/users/{username}/grants` | Yes | any | GRANT statements for user. | — | `[{"grant":"GRANT SELECT ON myapp.* TO 'app_user'@'%'"}]` |
| PUT | `/clusters/{cluster}/users/{username}` | Yes | admin | Rename MySQL user. Requires live MySQL admin credentials. | `{"new_username":"app_user_v2","new_host":"%"}` | `204` |
| DELETE | `/clusters/{cluster}/users/{username}` | Yes | admin | DROP USER on master. Requires live MySQL admin credentials. | — | `204` |
| POST | `/clusters/{cluster}/users/{username}/grants` | Yes | admin | Grant privileges. Requires live MySQL admin credentials. | `{"privileges":[{"db":"myapp","table":"orders","privs":["SELECT","UPDATE"]}]}` | `204` |
| DELETE | `/clusters/{cluster}/users/{username}/grants` | Yes | admin | Revoke privileges. Requires live MySQL admin credentials. | `{"privileges":[{"db":"myapp","table":"orders","privs":["UPDATE"]}]}` | `204` |
| PUT | `/clusters/{cluster}/users/{username}/password` | Yes | admin | Change MySQL user password. Requires live MySQL admin credentials. | `{"new_password":"..."}` | `204` |
| PUT | `/clusters/{cluster}/users/{username}/lock` | Yes | admin | Lock or unlock MySQL account. Requires live MySQL admin credentials. | `{"locked":true}` | `204` |
| PUT | `/clusters/{cluster}/users/{username}/limits` | Yes | admin | Set MySQL resource limits. Requires live MySQL admin credentials. | `{"max_connections":10,"max_queries_per_hour":1000}` | `204` |

---

## Query Execution & Validation

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| POST | `/query/validate` | Yes | any | Validate query against safety rules without executing. | `{"query":"DROP TABLE users"}` | `{"valid":false,"reason":"query contains dangerous operations"}` |
| GET | `/query/whitelist` | Yes | any | List predefined safe query templates. | — | `[{name, query, description}]` |

**Query execution safety rules** (enforced by `internal/query/executor.go`):

| Rule | Implementation |
|---|---|
| Allowed prefixes | `SELECT`, `SHOW`, `EXPLAIN`, `DESCRIBE`, `DESC` |
| Blocked patterns | `DROP`, `TRUNCATE`, `DELETE FROM`, `CREATE USER`, `DROP USER`, `GRANT`, `REVOKE`, `ALTER (TABLE\|DATABASE\|USER)` |
| Comments blocked | `/*`, `--`, `#` |
| Multi-statement blocked | `;` separator with >1 non-empty statement |
| Auto-LIMIT | `SELECT` without `LIMIT` gets `LIMIT 1000` appended |
| No bypass flag | Validation always runs — no caller-supplied skip (CWE-284) |

---

## Jobs & Scheduled Tasks

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/jobs` | Yes | any | List async jobs (failover, snapshots, etc.). Params: `?status=&limit=&offset=`. | — | `[{id, type, cluster, status, started_at, finished_at, error}]` |
| DELETE | `/jobs` | Yes | operator/dba/admin | Purge old completed/failed jobs. | — | `{"deleted":12}` |
| GET | `/jobs/{id}` | Yes | any | Job detail with step log. | — | `{"id":"uuid","type":"change_master","status":"done","steps":[{number, name, target, status, detail, timestamp}],"result":{...}}` |
| DELETE | `/jobs/{id}` | Yes | operator/dba/admin | Delete job record. | — | `204` |
| GET | `/jobs/scheduled` | Yes | any | Upcoming scheduled task runs. | — | `[{key, next_run_at}]` |
| GET | `/jobs/scheduled/tasks` | Yes | any | All registered scheduler tasks with interval, last run, next run. | — | `[{key, display_name, description, type, interval, last_run_at, next_run_at}]` |
| PUT | `/jobs/scheduled/tasks/{key}` | Yes | operator/dba/admin | Update task interval. PostgreSQL becomes source of truth after first set. | `{"interval":"1m"}` | `204` |
| POST | `/jobs/scheduled/tasks/{key}/run` | Yes | operator/dba/admin | Trigger task immediately via `store.RequestTaskTrigger()`. | — | `204` |
| GET | `/jobs/scheduled/tasks/{key}/runs` | Yes | any | Run history for a task. | — | `[{id, status, started_at, finished_at, rows_collected, log}]` |

**Scheduler task keys**: `cluster_poll`, `innodb_health`, `lock_monitor`, `replication_lag`, `slow_query`, `long_running_queries`, `table_stat`, `index_usage`, `query_analytics`, `pmm_collector`, `cleanup_tasks`, `monthly_report`

---

## Reports

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/reports` | Yes | any | List generated reports (monthly summaries). | — | `[{id, type, generated_at, cluster}]` |
| GET | `/reports/{id}` | Yes | any | Report content. | — | `{"id":"uuid","type":"monthly","content":{...}}` |
| GET | `/clusters/{cluster}/reports` | Yes | cluster ACL | Cluster-scoped generated reports. | — | `[{id, cluster_name, report_type, period_start, period_end, payload}]` |
| GET | `/clusters/{cluster}/reports/{id}` | Yes | cluster ACL | Cluster-scoped report content; reports from other clusters return 404. | — | `{id, cluster_name, report_type, payload}` |

Monthly report payload v2 includes `node_health`, `replication`, `mysql_load`, `active_anomalies`, `scheduler`, `lag_incidents`, and `collection_failures`. Old report rows remain readable because payload is JSONB.

---

## Incidents

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/clusters/{cluster}/incidents` | Yes | cluster ACL | Cluster anomaly timeline from Incident Radar. Params: `?since=168h&active=true&severity=critical&limit=100`. | — | `{"incidents":[{id,node_hostname,metric,kind,severity,active,last_seen_at,assessment}]}` |

---

## Audit Log

| Method | Path | Auth Required | RBAC Role | Description | Request Body | Response |
|---|---|---|---|---|---|---|
| GET | `/audit/log` | Yes | any | Query audit log. Query params: `?username=&action=&cluster=&node=&ip=&result=success\|error&from=<RFC3339>&to=<RFC3339>&limit=&offset=`. | — | `{"items":[{id, timestamp, username, ip_address, http_method, api_path, action, cluster, node, details, result, status_code, duration_ms}],"total":123,"limit":50,"offset":0}` |

Audit log reads from PostgreSQL primary; falls back to in-memory ring buffer (10,000 entries max) on DB error — always returns data.

---

## Common Response Shapes

### Success (paginated list)
```json
{
  "items": [...],
  "total": 123,
  "limit": 50,
  "offset": 0
}
```

### Error
```json
{
  "error": "human-readable message",
  "code": "machine_readable_code"
}
```

### HTTP Status Codes

| Code | Meaning |
|---|---|
| 200 | Success |
| 201 | Created |
| 202 | Accepted (async job started) |
| 204 | No content (success, no body) |
| 400 | Bad request / JSON decode failure / validation error |
| 401 | Missing or invalid authentication credentials |
| 403 | Insufficient role or cluster access denied |
| 404 | Resource not found |
| 409 | Conflict (duplicate cluster name, last-admin guard triggered) |
| 422 | Semantic validation failure (weak password, invalid role name) |
| 429 | Rate limit exceeded |
| 500 | Internal server error |
