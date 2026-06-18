# Architecture Overview

## Problem Statement

Operating multiple MySQL clusters requires constantly switching between hosts, running the same diagnostic queries repeatedly, and correlating data spread across slow-query logs, `information_schema`, and replication status tables. When something breaks at 2 AM, there is no single place to see: *which replica is lagging*, *what the top slow queries are*, *who changed that variable*, or *which node can safely be promoted*.

**dbctld** solves this by providing:
- A single REST API and embedded web UI that aggregates status, metrics, and recommendations across all clusters
- A background probe loop that continuously collects time-series snapshots so dashboards load instantly without hitting MySQL on every page view
- An offline performance advisor that analyzes collected snapshots and surfaces actionable findings (fragmentation, unused indexes, growth trends, lock contention)
- Safe failover orchestration with ranked candidate selection and dry-run mode
- A full audit trail of every DBA action with user, IP, cluster, and result

---

## System Topology

```mermaid
graph TB
    subgraph Clients
        UI[React SPA<br/>localhost/]
        CLI[dbctl CLI]
        AUTO[Automation<br/>X-API-Key]
    end

    subgraph "dbctld binary (Go 1.22+)"
        direction TB
        HTTP["httpserver<br/>cmd/dbctld/app/httpserver.go<br/>:8081"]
        SCHED["scheduler<br/>cmd/dbctld/app/scheduler.go<br/>10 probes"]
        ANAL["analyzer<br/>cmd/dbctld/app/analyzer.go<br/>11 analysis fns"]
    end

    subgraph "PostgreSQL (internal store)"
        PG[(clusters · nodes · credentials<br/>snapshots · recommendations<br/>audit_log · jobs · tasks)]
    end

    subgraph "MySQL Clusters (managed)"
        C1["Cluster A<br/>primary + replicas"]
        C2["Cluster B<br/>primary + replicas"]
    end

    subgraph "Optional External Services"
        VAULT[HashiCorp Vault<br/>DB Secret Engine]
        PMM[Percona PMM<br/>Prometheus API]
    end

    UI -->|HTTPS / HTTP| HTTP
    CLI -->|direct PG + MySQL| PG
    AUTO -->|X-API-Key| HTTP

    HTTP <-->|pgxpool| PG
    SCHED -->|INSERT snapshots| PG
    ANAL -->|SELECT snapshots<br/>UPSERT recommendations| PG

    HTTP -->|tcp/3306| C1
    HTTP -->|tcp/3306| C2
    SCHED -->|tcp/3306| C1
    SCHED -->|tcp/3306| C2
    ANAL -->|tcp/3306 live queries| C1
    ANAL -->|tcp/3306 live queries| C2

    HTTP -.->|GenerateCredentials| VAULT
    SCHED -.->|GetManagementPassword| VAULT
    ANAL -.->|GetManagementPassword| VAULT
    SCHED -.->|PromQL /api/v1/query| PMM
    ANAL -.->|PromQL /api/v1/query| PMM
```

---

## Major Subsystems

### Go HTTP API (`internal/api/`)

**Entry point**: `internal/api/server.go` — `New(cfg ServerConfig, deps *Dependencies) *Server`

The API server is a [Chi v5](https://github.com/go-chi/chi) router registered in `server.go`. All 60+ routes live in one file so the full surface area is visible at a glance. The `Dependencies` struct (`server.go:49`) is the wiring seam — it holds every shared object (repo, factory, credentials provider, vault client, jobs manager, auth service, audit logger, query executor, cipher) and is injected into each handler group at startup.

Middleware stack (applied in order to all `/api/v1` routes):
```
RequestID → RealIP → Recoverer → SecurityHeaders → [CORS] →
Timeout(55s) → loggingMiddleware → Authenticator → [RateLimit] →
AuditMiddleware → [per-route RBAC] → [per-route ClusterAccess]
```

The handler packages in `internal/api/handlers/` are thin — they decode request bodies, call into `internal/cluster/`, `internal/mysql/`, `internal/store/`, and serialize responses. Business logic does not live in handlers.

### MySQL Cluster Management (`internal/cluster/`, `internal/mysql/`)

`internal/cluster/manager.go` — `Manager` type:
- `Inspect(ctx)` concurrently connects to all nodes in a cluster and aggregates replication status
- `ChangeMaster(ctx, opts)` runs the full failover workflow as a sequence of logged steps

`internal/mysql/replication/analyzer.go` — `RankCandidates(nodes, opts)` scores replicas by GTID position, uptime, eligibility flags (backup node, data node), and preferred host preference. Returns a sorted slice so the change-master workflow always picks the best available candidate.

`internal/mysql/client.go` — `NodeClientFactory` and `NodeClient`:
- `NewCachingNodeClientFactory` — pools connections per node address (used with `store` credential backend)
- `NewNodeClientFactory` — opens a fresh connection per request (used with `vault_db_engine` — credentials are ephemeral)

### Credential Provider (`pkg/core/credentials/`)

Abstracts over two backends behind the `Provider` interface:
- `storeProvider` (`store_provider.go`): decrypts AES-256-GCM ciphertext from PostgreSQL on each call
- `vaultDBProvider` (`vault_db_provider.go`): calls `vault.Client.GenerateCredentials()` → `GET /v1/{mount}/creds/{role}`

The backend is selected by `credentials.backend` config. Passwords are passed as `[]byte` and zeroed with `credentials.ZeroBytes()` after use — they never appear in logs or API responses.

### HashiCorp Vault (`internal/vault/`)

`internal/vault/client.go` — `Client` type:
- Auth: AppRole (env vars `VAULT_ROLE_ID` + `VAULT_SECRET_ID`) preferred; static `VAULT_TOKEN` fallback
- `GenerateCredentials(roleName)` → `GET /v1/{mount}/creds/{role}` — returns `{username, password, lease_id}`
- `RenewLease(leaseID, increment)` / `RevokeLease(leaseID)` for lease lifecycle management
- HTTP client timeout: 15s (request timeout: 10s); TLS configurable via `tls_skip_verify`

### PostgreSQL Store (`internal/store/`)

`internal/store/postgres.go` — `Pool` wraps `pgxpool.Pool`. `DBConfig.DSN()` builds the connection string, resolving credentials from direct config values or env-var indirection.

`internal/store/schema.go`:
- `Migrate(ctx, pool)` — runs `golang-migrate` with embedded SQL migration files
- `WaitForSchema(ctx, pool)` — polls until the schema version matches (used by scheduler + analyzer to wait for httpserver's migration run)
- `TimescaleEnabled(ctx, pool)` — checks for the TimescaleDB extension; when present, hypertables are created for time-series tables

`internal/store/cluster_repo.go` — `ClusterRepo` interface is the main persistence contract. The `pgClusterRepo` implementation uses SQLC-generated query functions from `internal/store/db/`.

### Background Scheduler (`internal/scheduler/`)

`internal/scheduler/scheduler.go` defines the `Task` / `NodeCollector` / `Maintenance` interface hierarchy and the main probe loop. Each probe implements `Cred()` to declare which MySQL credential tier it needs, and `RunNode()` to collect data from a single node.

Probes registered in `cmd/dbctld/app/scheduler.go`:
```go
sched.Register(scheduler.NewClusterPollProbe(...))      // 30s
sched.Register(scheduler.NewInnoDBHealthProbe(...))     // 30s
sched.Register(scheduler.NewLockMonitorProbe(...))      // 30s
sched.Register(scheduler.NewReplicationLagProbe(...))   // 15s
sched.Register(scheduler.NewSlowQueryProbe(...))        // 5m
sched.Register(scheduler.NewLongRunningQueryProbe(...)) // 1m
sched.Register(scheduler.NewTableStatProbe(...))        // 24h
sched.Register(scheduler.NewIndexUsageProbe(...))       // 24h
sched.Register(scheduler.NewQueryAnalyticsProbe(...))   // 5m
sched.Register(scheduler.NewPMMCollectorProbe(...))     // 5m
// cleanup + monthly report
```

### Performance Analyzer (`internal/analyzer/`)

`internal/analyzer/analyzer.go` — `Analyzer.AnalyzeNode(ctx, cluster, node, dbFilter)` runs 11 analysis functions sequentially. Each function reads from PostgreSQL snapshots or issues live queries (declared as analysis constants):

```go
const (
    advFragMinBytes   = 50 * 1024 * 1024  // 50 MB fragmentation floor
    advFragRatio      = 0.20               // 20% free-space ratio
    advLargeBytes     = 100 * 1024 * 1024  // 100 MB large table
    advLargeRows      = 1_000_000
    advGrowthRatio    = 0.20               // 20% growth over 30 days
    advSlowTopN       = 5                  // top-N slow queries to surface
    advIndexMinTableSize = 10 * 1024 * 1024
    advUptimeGuardSecs   = 7 * 24 * 3600  // skip if node restarted < 7d ago
    advExamineRatioWarn  = 100.0           // rows_examined / rows_returned
)
```

Results are written atomically via `store.UpsertRecommendations(cluster, node, recs)` — each analysis pass replaces the full set for that node.

---

## Data Flow Summary

```
Scheduler probes (every 15s–24h per probe)
  └── INSERT into: node_status_samples, metrics_samples, innodb_samples,
                   lock_snapshots, slow_query_snapshots, table_stat_snapshots,
                   index_usage_snapshots, query_analytics_snapshots, pmm_samples

Analyzer (every 5m)
  ├── SELECT from above snapshot tables
  ├── Live MySQL queries (information_schema, performance_schema, mysql.user)
  ├── Optional: PMM PromQL queries
  └── UPSERT into: recommendations, advisor_meta

HTTP API (on demand)
  ├── GET /clusters/{c}/nodes/{n}/advisor → SELECT recommendations (no live MySQL)
  ├── GET /clusters/{c}/status → live SHOW REPLICA STATUS (concurrent, per request)
  └── POST /clusters/{c}/nodes/{n}/query → validated live query → MySQL
```

---

## Key Design Decisions

**PostgreSQL-only coordination**: No Redis, no message broker, no shared memory. The three components (httpserver, scheduler, analyzer) are independent OS processes that share only PostgreSQL rows. This makes the system fully inspectable (`psql`, `\d+ recommendations`), recoverable without ceremony (restart any component), and testable with a real database instead of mocks.

**Single binary, embedded SPA**: `web/ui.go` uses `//go:embed` to bundle the compiled React output. One binary = one deployment artifact. The API and UI are always version-matched.

**Async jobs for destructive operations**: `POST /replication/change-master` creates a `domain.Job` record, returns `202 Accepted {job_id}`, and runs the actual failover in a goroutine managed by `pkg/core/jobs/manager.go`. Callers poll `GET /jobs/{id}` for live step progress. This prevents HTTP timeouts on multi-minute failovers and provides a persistent audit trail.

**Credential backends are swappable at deploy time**: The `credentials.Provider` interface in `pkg/core/credentials/provider.go` means the rest of the system never references Vault or AES directly — it just calls `GetReplicationPassword(ctx, cluster)`. Switching between `store` and `vault_db_engine` requires only a config change.
