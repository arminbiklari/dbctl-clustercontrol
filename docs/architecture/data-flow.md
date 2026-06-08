# Data Flow

## API Request Lifecycle

Every authenticated API request passes through a 10-layer middleware stack before reaching a handler.

```
Client (browser / dbctl CLI / automation)
  │
  │  HTTP/HTTPS
  ▼
Chi Router  /api/v1/*
  │
  ├─ 1. RequestID          → adds X-Request-ID to context + response header
  ├─ 2. RealIP             → resolves client IP from X-Forwarded-For / X-Real-IP
  ├─ 3. Recoverer          → catches panics, returns 500, logs stack trace
  ├─ 4. SecurityHeaders    → X-Content-Type-Options, X-Frame-Options, Cache-Control
  ├─ 5. CORS               → preflight handling (when allowed_origins is set)
  ├─ 6. Timeout            → 55-second request deadline
  ├─ 7. loggingMiddleware  → structured access log (method, path, status, duration)
  ├─ 8. Authenticator      → validates Bearer JWT (HS256) or X-API-Key (constant-time)
  ├─ 9. RateLimit          → per-principal token bucket (username or API key or IP)
  ├─ 10. AuditMiddleware   → records request to PostgreSQL audit_log + ring buffer
  │
  ├─ [per-route] RBACMiddleware    → checks user role against required tier
  ├─ [per-route] ClusterAccess     → checks user's cluster ACL against {cluster} param
  │
  ▼
Handler (business logic)
  │
  ├─ reads/writes PostgreSQL (via store.ClusterRepo, JobStore, etc.)
  ├─ connects to MySQL (via mysql.NodeClientFactory + credentials.Provider)
  ├─ may enrich audit context (GetAuditCtx().SetDetail(...))
  │
  ▼
JSON response
```

---

## Authentication Flow

```
POST /api/v1/auth/login
  │
  ├─ verify username exists (constant-time even on miss → bcrypt dummy hash)
  ├─ bcrypt.CompareHashAndPassword(storedHash, inputPassword)
  ├─ generate access token (JWT HS256, 15-minute TTL)
  ├─ generate refresh token (random 32-byte, store SHA256 hash in PostgreSQL)
  └─ return {access_token} + set httpOnly refresh cookie

Subsequent requests:
  Authorization: Bearer <access-token>
  │
  ├─ parseToken(secret, token): verify algorithm=HS256, recompute HMAC, check expiry
  ├─ extract claims: sub=username, role, clusters
  └─ inject *middleware.User into request context

POST /api/v1/auth/refresh
  │
  ├─ read refresh token from httpOnly cookie
  ├─ hash token, look up in PostgreSQL
  ├─ delete old hash (single-use — prevents replay)
  ├─ generate new token pair
  └─ return new access_token + new refresh cookie
```

---

## Metrics Collection Pipeline

```
scheduler (every 30s per probe default)
  │
  ├─ for each cluster in PostgreSQL:
  │     for each node:
  │       connect(node, credential)
  │       run probe SQL
  │       INSERT snapshot into PostgreSQL
  │
  │  Probe → Table
  │  ─────────────────────────────────────────────────────
  │  cluster_poll       → node_status_samples, metrics_samples
  │  innodb_health      → innodb_samples
  │  lock_monitor       → lock_snapshots
  │  replication_lag    → (monitoring only, no persistent storage)
  │  slow_query         → slow_query_snapshots
  │  long_running       → long_running_query_snapshots
  │  table_stat         → table_stat_snapshots
  │  index_usage        → index_usage_snapshots
  │  query_analytics    → query_analytics_snapshots
  │  pmm_collector      → pmm_samples
  │
  └─ cleanup_tasks (daily) → DELETE WHERE captured_at < NOW() - retention
```

---

## Performance Advisor Pipeline

```
analyzer (every 5 minutes)
  │
  ├─ list all clusters from PostgreSQL
  ├─ for each cluster, for each node:
  │     │
  │     ├─ read snapshots from PostgreSQL
  │     │     slow_query_snapshots → missing indexes, slow query top-5
  │     │     table_stat_snapshots → fragmentation, growth trends
  │     │     index_usage_snapshots → unused/write-only indexes
  │     │     lock_snapshots → deadlock rate, wait ratio
  │     │
  │     ├─ live MySQL queries (management user)
  │     │     information_schema.TABLES → fragmentation, large tables, missing PK
  │     │     performance_schema → redundant indexes, workload profile
  │     │     mysql.user → security account audit
  │     │     SHOW VARIABLES/STATUS → InnoDB log size
  │     │
  │     ├─ PMM Prometheus API (optional)
  │     │     CPU, memory, disk I/O, buffer pool hit ratio, thread peaks
  │     │
  │     ├─ filter disabled categories (AppSettings.AnalyzerDisabled)
  │     ├─ sort by severity (critical → warning → info)
  │     ├─ UpsertRecommendations(cluster, node, recs)   ← replaces previous set
  │     └─ UpsertAdvisorMeta(cluster, node, hostMetrics, pmmStatus)
  │
  └─ wait for next tick

GET /api/v1/clusters/{c}/nodes/{n}/advisor
  │
  └─ reads recommendations + advisor_meta from PostgreSQL (no live MySQL query)
       └─ returns {recommendations, host_metrics, pmm_status}
```

---

## Failover Workflow

```
POST /api/v1/clusters/{cluster}/replication/change-master
  │
  ├─ create Job in PostgreSQL (status: pending)
  ├─ return 202 Accepted {job_id}
  │
  │  [async goroutine]
  ├─ Job.AppendStep("Inspecting nodes")
  ├─ manager.Inspect() → connect to all nodes concurrently
  ├─ replication.RankCandidates() → score replicas (GTID lag, eligibility, preferences)
  ├─ Job.AppendStep("Stopping replication on candidates")
  ├─ STOP REPLICA on all replicas
  ├─ Job.AppendStep("Selecting new master")
  ├─ pick highest-scored candidate
  ├─ Job.AppendStep("Promoting new master")
  ├─ RESET SLAVE ALL on new master
  ├─ Job.AppendStep("Redirecting replicas")
  ├─ CHANGE MASTER TO ... on remaining replicas
  ├─ START REPLICA on all redirected replicas
  ├─ Job.MarkDone()
  │
  └─ caller polls: GET /api/v1/jobs/{job_id}
       returns {status, steps[{name, status, detail, timestamp}]}
```

---

## Credential Resolution

```
API handler needs MySQL connection
  │
  └─ credentials.Provider.GetManagementPassword(ctx, cluster)
       │
       ├─ [store backend]
       │     decrypt AES-256-GCM ciphertext from PostgreSQL
       │     return (user, plaintext_password)
       │     [plaintext zeroed after use via credentials.ZeroBytes()]
       │
       └─ [vault_db_engine backend]
             GET /v1/{mount}/creds/{cluster-management-role}
             return (dynamic_user, dynamic_password, lease_id)
             [lease_id managed for renewal/revocation]

MySQL client factory
  ├─ [store backend] → CachingNodeClientFactory
  │     reuse connection pool per node address
  │
  └─ [vault_db_engine backend] → NodeClientFactory
        new connection per request (credentials are ephemeral)
```

---

## Audit Log Write Path

```
HTTP request completes
  │
  AuditMiddleware.ServeHTTP (wrapped response writer records status + duration)
  │
  ├─ build Entry{username, ip, method, path, action, cluster, node, status, duration, ...}
  ├─ sanitize user-controlled fields (escape \n \r \t)
  │
  ├─ [async goroutine, 5s timeout]
  │     INSERT INTO audit_log (...) VALUES (...)
  │     on failure: append to ring buffer (max 10k entries, FIFO eviction)
  │
  └─ continue response (non-blocking — caller never waits for audit write)

GET /api/v1/audit/log
  │
  ├─ query PostgreSQL with filters + pagination
  └─ on DB error: fall back to ring buffer (UI always shows something)
```
