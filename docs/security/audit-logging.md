# Audit Logging

## What Gets Logged

Every request through the `/api/v1` subrouter is logged. By default, only state-changing requests (POST, PUT, DELETE, PATCH) are audited. GET/HEAD requests are included when `audit.log_reads: true`.

Every log entry captures: who did what, to which resource, from where, and whether it succeeded.

---

## Log Entry Schema

| Field | Type | Description |
|---|---|---|
| `id` | UUID | Unique entry ID |
| `timestamp` | timestamptz | UTC time of the request |
| `username` | text | Authenticated user (from JWT `sub` or API key identity) |
| `ip_address` | text | Client IP resolved from `X-Forwarded-For` → `X-Real-IP` → `RemoteAddr`; IPv6 `::1` normalized to `127.0.0.1` |
| `http_method` | text | GET, POST, PUT, DELETE |
| `api_path` | text | Request path (e.g. `/api/v1/clusters/prod/replication/change-master`) |
| `action` | text | Derived semantic label (see table below) |
| `cluster` | text | Cluster name from `{cluster}` path param (if present) |
| `node` | text | Node hostname from `{hostname}` path param (if present) |
| `details` | jsonb | Handler-enriched additional context (query text, job ID, affected user, etc.) |
| `result` | text | `success` (status < 400) or `error` |
| `error` | text | Error message provided by the handler on failure |
| `status_code` | int | HTTP response status code |
| `duration_ms` | int | Request duration in milliseconds |
| `request_id` | text | chi request ID (from `X-Request-ID` header) |

---

## Action Labels

The audit middleware derives a semantic `action` label from the HTTP method + path. Examples:

| Path Pattern | HTTP Method | Action Label |
|---|---|---|
| `/api/v1/auth/login` | POST | `auth.login` |
| `/api/v1/auth/logout` | POST | `auth.logout` |
| `/api/v1/clusters` | POST | `cluster.create` |
| `/api/v1/clusters/{c}` | PUT | `cluster.update` |
| `/api/v1/clusters/{c}` | DELETE | `cluster.delete` |
| `/api/v1/clusters/{c}/nodes` | POST | `node.create` |
| `/api/v1/clusters/{c}/replication/change-master` | POST | `replication.change_master` |
| `/api/v1/clusters/{c}/nodes/{n}/query` | POST | `query.execute` |
| `/api/v1/clusters/{c}/credentials` | PUT | `credentials.update` |
| `/api/v1/clusters/{c}/users` | POST | `mysql_user.create` |
| `/api/v1/clusters/{c}/users/{u}/grants` | POST | `mysql_user.grant` |
| `/api/v1/clusters/{c}/users/{u}/grants` | DELETE | `mysql_user.revoke` |
| `/api/v1/admin/users` | POST | `account.create` |
| `/api/v1/admin/users/{id}` | DELETE | `account.delete` |

---

## Dual-Write Architecture

```
Request completes
  │
  AuditMiddleware
  │
  ├─ build Entry (username, ip, action, cluster, node, status, duration, ...)
  ├─ sanitize user-controlled fields: escape \n \r \t (CWE-117 log injection)
  │
  ├─ [async goroutine, 5-second timeout]
  │     INSERT INTO audit_log VALUES (...)
  │     ─── on success: done ───
  │     ─── on failure: append to ring buffer ───
  │
  └─ return immediately (never blocks the HTTP response)

Ring buffer: max 10,000 entries (FIFO eviction on overflow)
```

The ring buffer ensures `GET /audit/log` always returns data even when PostgreSQL is temporarily unavailable. This is best-effort — entries in the ring buffer are lost on process restart.

---

## Handler Enrichment

Handlers can add structured context to the audit entry for the current request:

```go
// Inside a handler
ctx := r.Context()
if ac := audit.GetAuditCtx(ctx); ac != nil {
    ac.SetDetail("query", sanitizedQuery)
    ac.SetDetail("rows_returned", rowCount)
}
```

This enriches the `details` JSONB column without changing the handler's response.

---

## Querying the Audit Log

```
GET /api/v1/audit/log
```

**Filter parameters**:

| Parameter | Description |
|---|---|
| `username` | Filter by username |
| `action` | Filter by action label (e.g. `query.execute`) |
| `cluster` | Filter by cluster name |
| `node` | Filter by node hostname |
| `ip` | Filter by IP address |
| `result` | `success` or `error` |
| `from` | Start time (RFC3339) |
| `to` | End time (RFC3339) |
| `limit` | Max entries per page (default: 50) |
| `offset` | Pagination offset |

**Example** — find all failed query executions on cluster `prod` in the last hour:
```bash
curl "http://localhost:8081/api/v1/audit/log?cluster=prod&action=query.execute&result=error&from=$(date -u -v-1H +%Y-%m-%dT%H:%M:%SZ)" \
  -H "Authorization: Bearer $TOKEN"
```

---

## Retention

Audit entries are retained for `audit.retention_days` (default: 90 days). The scheduler's `cleanup_tasks` probe runs daily and issues:

```sql
DELETE FROM audit_log WHERE timestamp < NOW() - INTERVAL '90 days'
```

Per-type retention override:
```yaml
collector:
  retention_per_type:
    "cleanup.audit_log": 365   # keep audit log for 1 year
```

---

## Log Injection Protection

User-controlled fields written to the audit log have `\n`, `\r`, and `\t` characters escaped before storage. This prevents log injection (CWE-117) where a malicious username or action could corrupt log parsers:

```go
func sanitize(s string) string {
    s = strings.ReplaceAll(s, "\n", "\\n")
    s = strings.ReplaceAll(s, "\r", "\\r")
    s = strings.ReplaceAll(s, "\t", "\\t")
    return s
}
```

Fields sanitized: `username`, `ip_address`, `action`, `error`.

---

## Configuration

```yaml
audit:
  enabled: true         # toggle audit middleware
  log_reads: false      # also audit GET/HEAD requests (high volume)
  retention_days: 90    # days to keep entries in PostgreSQL
```

Disable read logging in environments with high query volume — each `GET /clusters/{c}/status` call from the UI polling loop would generate an entry.

---

## Compliance Notes

- Audit entries are **not append-only** — they can be deleted via the retention mechanism. For strict compliance requirements (SOC 2, ISO 27001), ship audit events to an external immutable log system (e.g., CloudWatch Logs, Splunk, Elastic) via log forwarding from the application's stdout or PostgreSQL WAL.
- The `duration_ms` field enables SLA and latency auditing alongside access control auditing.
- The `request_id` field correlates audit entries with application log lines for incident investigation.
