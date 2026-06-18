# Components

## httpserver

**Command**: `dbctld httpserver`  
**Source**: `cmd/dbctld/app/httpserver.go`, `internal/api/`

The HTTP component is the only component that talks to users and automation tools. It owns:

- **Chi router** with 60+ REST endpoints under `/api/v1`
- **Embedded React SPA** served from `web/` (compiled via `//go:embed`)
- **Schema migrations** — `golang-migrate` runs on startup; scheduler and analyzer wait for this
- **JWT authentication** — HS256, 15-minute access tokens, 7-day refresh tokens with single-use rotation
- **RBAC middleware** — four roles (viewer / operator / dba / admin) with per-cluster ACL
- **Audit middleware** — dual-write to PostgreSQL + 10k ring-buffer fallback
- **Rate limiter** — per-principal token bucket (50 RPS / burst 100 by default)
- **TLS** — optional in-process with auto-generated self-signed cert, or proxy-terminated
- **Jobs manager** — tracks long-running async operations (failover, credential rotation)
- **pprof endpoint** — off by default, localhost-only when enabled

**Startup sequence**:
1. Connect to PostgreSQL
2. Run schema migrations
3. Detect TimescaleDB
4. Initialize Vault client (if enabled)
5. Build credentials provider
6. Build MySQL client factory
7. Initialize auth service + bootstrap admin (if user table is empty)
8. Initialize audit logger
9. Initialize job manager
10. Start HTTP server

**Wiring** (`app/httpserver.go` → `api.New()`):
```
api.New(cfg, deps)
  └── chi.Router
        ├── Global middleware stack (10 layers)
        ├── /api/v1/auth/*       (public + authenticated)
        ├── /api/v1/admin/*      (admin-only)
        ├── /api/v1/clusters/*   (cluster-scoped RBAC)
        ├── /api/v1/jobs/*       (any auth)
        ├── /api/v1/query/*      (any auth + DBA for execution)
        ├── /api/v1/audit/*      (any auth)
        ├── /api/v1/health       (public)
        └── /*                  (React SPA fallback)
```

---

## scheduler

**Command**: `dbctld scheduler`  
**Source**: `cmd/dbctld/app/scheduler.go`, `internal/scheduler/`

The scheduler is a background probe runner. It has no HTTP surface. It connects to each managed MySQL node on a configurable interval and stores time-series snapshots in PostgreSQL.

**Probe framework**:
- `NodeCollector` interface — runs per-node, uses a specific MySQL credential tier
- `Maintenance` interface — runs cluster-wide (cleanup, reports)
- Scheduler loop: iterates all registered tasks → checks if interval elapsed → runs task

**Registered probes** (12 total):

| Key | Type | Default Interval |
|---|---|---|
| `cluster_poll` | NodeCollector | 30s |
| `innodb_health` | NodeCollector | 30s |
| `lock_monitor` | NodeCollector | 30s |
| `replication_lag` | NodeCollector | 15s |
| `slow_query` | NodeCollector | 5m |
| `long_running_queries` | NodeCollector | 1m |
| `table_stat` | NodeCollector | 24h |
| `index_usage` | NodeCollector | 24h |
| `query_analytics` | NodeCollector | 5m |
| `pmm_collector` | NodeCollector | 5m |
| `cleanup_tasks` | Maintenance | 24h |
| `monthly_report` | Maintenance | 720h |

**Credential routing**:
- `CredReplication` — minimum-privilege MySQL user (`REPLICATION CLIENT`)
- `CredManagement` — broader-privilege MySQL user (`PROCESS`, `SELECT` on `information_schema`, `performance_schema`)

**TimescaleDB**: when the extension is detected, time-series tables are registered as hypertables for automatic partitioning and faster range queries.

**Migration dependency**: calls `store.WaitForSchema()` — polls PostgreSQL until the httpserver has completed all migrations.

**Manual trigger**: the `storeController` bridges the scheduler to the HTTP API. When a `POST /jobs/scheduled/tasks/{key}/run` request arrives, a trigger row is written to PostgreSQL. The scheduler polls via `store.ClaimTriggeredTasks()` and runs the task within one tick.

---

## analyzer

**Command**: `dbctld analyzer`  
**Source**: `cmd/dbctld/app/analyzer.go`, `internal/analyzer/`

The analyzer reads snapshots from PostgreSQL, runs 11 analysis functions against them (plus optional live MySQL queries), and writes recommendations. The HTTP API serves these recommendations without re-running analysis on each request.

**Runner loop**:
```
every 5 minutes (configurable):
  list all clusters
  for each cluster:
    for each node:
      AnalyzeNode(cluster, node)
        → run 11 analysis fns
        → enrich with PMM (optional)
        → UpsertRecommendations(cluster, node, recs)
        → UpsertAdvisorMeta(cluster, node, hostMetrics, pmmStatus)
```

**11 analysis functions**:

| Function | Data Source | Category Keys |
|---|---|---|
| Table analysis | info_schema + snapshots | `fragmentation`, `missing_primary_key` |
| Index analysis | index_usage snapshots | `unused_index`, `write_only_index` |
| Redundant indexes | live performance_schema | `redundant_index` |
| Growth trends | table_stat snapshots (30d) | `growth` |
| Missing indexes | slow_query snapshots | `missing_index` |
| Slow queries | slow_query snapshots | `slow_query` |
| Security accounts | live mysql.user | `security_account` |
| InnoDB log | live SHOW VARIABLES/STATUS | `innodb_log` |
| Lock analysis | lock_snapshots (24h) | `lock_deadlock`, `lock_wait` |
| Workload profile | live performance_schema | `workload` |
| PMM resource metrics | PMM Prometheus API | `pmm_resource` |

**Disabling categories**: via `PUT /api/v1/admin/settings/advisor` → `analyzer_disabled` list. Disabled functions are skipped entirely, not filtered after the fact.

**Upsert semantics**: each analysis pass replaces the full set of recommendations for a (cluster, node) pair atomically. Stale findings are never left behind.

---

## serve (omnibus)

**Command**: `dbctld serve`  
**Source**: `cmd/dbctld/app/app.go`

Runs httpserver + scheduler + analyzer in a single process using `golang.org/x/sync/errgroup`. All three components share the same config and logger. Context cancellation (SIGINT / SIGTERM) propagates to all components simultaneously.

Use for:
- Single-host Docker deployments
- Development
- Simple on-premises deployments where process isolation is not required

---

## dbctl (CLI)

**Command**: `dbctl`  
**Source**: `cmd/dbctl/`

A terminal-first control tool backed by the same PostgreSQL store. Does not call the HTTP API — connects directly to PostgreSQL and MySQL nodes.

**Subcommands**:

| Command | Purpose |
|---|---|
| `dbctl cluster list` | List all clusters |
| `dbctl cluster status <name>` | Per-node connectivity + replication summary |
| `dbctl cluster inspect <name>` | Full topology detail (tabwriter output) |
| `dbctl replication status <cluster>` | Replication health across all nodes |
| `dbctl replication analyze <cluster>` | Rank replicas as master candidates (scored by GTID lag, eligibility) |
| `dbctl replication change-master <cluster>` | Execute failover (optionally `--dry-run`) |
| `dbctl user list <cluster>` | List MySQL accounts on master |
| `dbctl user grants <cluster> <user>` | Show GRANT statements |
| `dbctl user create <cluster>` | Create MySQL user |
| `dbctl user drop <cluster> <user>` | Drop MySQL user |

---

## Core Packages

| Package | Path | Purpose |
|---|---|---|
| `auth` | `pkg/core/auth/` | Login, JWT issuance/verification, bcrypt password hashing, user CRUD, bootstrap admin |
| `audit` | `pkg/core/audit/` | Dual-write audit event logger (PostgreSQL + ring buffer) |
| `credentials` | `pkg/core/credentials/` | Credential provider abstraction (store vs vault_db_engine) |
| `crypto` | `pkg/core/crypto/` | AES-256-GCM cipher (Encrypt/Decrypt with random nonce) |
| `jobs` | `pkg/core/jobs/` | Async job lifecycle (pending → running → done/failed), step logging |
| `logger` | `pkg/core/logger/` | zerolog wrapper with context propagation |

| Package | Path | Purpose |
|---|---|---|
| `cluster` | `internal/cluster/` | Concurrent node inspection, ChangeMaster failover workflow |
| `mysql/replication` | `internal/mysql/replication/` | SHOW REPLICA STATUS parsing, candidate ranking |
| `mysql/users` | `internal/mysql/users/` | MySQL account management (create/drop/grants/lock) |
| `query` | `internal/query/` | SQL safety gate (whitelist + blacklist, auto-LIMIT) |
| `vault` | `internal/vault/` | Vault AppRole/token auth, DB secret engine credential generation |
| `pmm` | `internal/pmm/` | Percona PMM Prometheus API client |
| `store` | `internal/store/` | PostgreSQL persistence (pgxpool, SQLC-generated queries, migrations) |
| `tlsutil` | `internal/tlsutil/` | Self-signed TLS certificate auto-generation |
