# Changelog

All notable changes to this project are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).
This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed — Security: monitor user is now mandatory (no fallback)
- **Store backend fails closed when no monitor user is configured.** `GetMonitorPassword` no longer falls back to management/replication credentials — it returns `ErrMonitorUserNotConfigured`. Existing store-backed clusters with no `monitor_user` set **stop serving monitoring views** (processlist, schema, slow query, QAN, variables, query execute, advisor, scheduler probes) until an admin configures a monitor user + password under Settings → Credentials. This enforces least privilege immediately rather than silently running monitoring as the broader management/replication account. Vault-backed clusters are unaffected (dynamic role resolves creds).
- New `MonitorUserBanner` in the cluster shell: a persistent warning on every page of a store-backed cluster that has no monitor user, linking to Settings → Credentials.

### Removed — Settings UI
- Removed **Management Password** (Credentials tab) and **Management User** (Details tab) inputs, plus **Vault DB Role (Management)** field. Management credentials are on-demand only (per-request `X-DB-Username`/`X-DB-Password`), never stored — the form fields implied otherwise.
- `setCredentialsRequest` no longer accepts `management_password` or `vault_db_mgmt_role`. Fixed `monitor_user` being silently dropped on save (missing struct field).

## [0.4.0] - 2026-06-29

### Added — Security: Three-Tier Credential Model
- **Minimum-privilege monitor user** (`monitor_user` per cluster): all read-only operations (processlist, schema browser, slow query, QAN, InnoDB status, variables read, query execute, advisor) now connect with a dedicated low-privilege MySQL account instead of the SUPER management account.
- New `credentials.Provider` interface methods: `GetMonitorPassword` / `SetMonitorPassword`. Store backend: AES-256-GCM encrypt/decrypt in `monitor_pwd_enc` column. Vault backend: falls back to management credentials when monitor is not configured.
- DB migration `000021_monitor_user`: adds `monitor_user` + `monitor_pwd_enc` columns to `clusters` table (non-breaking, nullable).
- Monitor password field in Settings → Cluster Credentials UI (`CredentialConfig.tsx`).
- `internal/api/middleware/writemode.go`: `WriteModeGate(enabled bool)` middleware — blocks all non-GET/HEAD with HTTP 403 when `server.write_mode: false`.
- `GET /api/v1/server/capabilities`: returns `{"write_mode": bool}`. Frontend reads this on startup and shows a read-only banner when disabled.
- `internal/api/handlers/superuser.go`: `requireSuperuser` helper — extracts live DB superuser credentials from `X-DB-Username` / `X-DB-Password` request headers; returns HTTP 403 with no fallback when absent.
- Frontend `SuperuserModal.tsx` + `useSuperuserPrompt` hook: prompts for MySQL superuser credentials before any write mutation. Credentials cached 15 minutes in Zustand memory store (`superuser.ts`), never persisted to localStorage or sessionStorage.
- `useCapabilities` hook + `capabilities.ts` Zustand store: discovers server write_mode state on load.
- Superuser prompt gates wired to all write mutations: ChangeMaster, SetVariable, KillProcess, NodeAction, UserManagement (create/drop/rename/grant/revoke/password/lock/limits), SemiSync configure.

### Changed — Security
- **Write routes are now `admin`-only.** `operator` role is now read + monitoring only. Affected routes: node action, set-variable, kill-process, replication change-master/delay/stop/start, user create/rename/drop/grant/revoke/password/lock/limits, semi-sync configure.
- Write handlers require live `X-DB-Username` / `X-DB-Password` headers. The stored management password is **never used as a fallback** for write operations — a stolen panel JWT alone cannot write to MySQL.
- `GetManagementPassword` removed from all `internal/api/handlers/*.go` (zero references remain). Write-path credentials come exclusively from the per-request headers.
- Read-only handlers switched from management → monitor credentials: `GetProcessList`, `GetInnoDBStatus`, `ListSchemas/Tables/Indexes/DDL/Snapshot`, `GetVariables`, `PingNode`, `GetSlowQueries`, `UserList/Grants`, `ExecuteQuery`.
- Scheduler probes switched from `CredManagement` → `CredMonitor`: `slow_query`, `long_running_queries`, `table_stat`, `index_usage`, `lock_monitor`, `query_analytics`.

### Added — QAN & Timeseries
- **TimescaleDB hypertables** for `query_analytics` and snapshot tables: automatic chunk compression and data retention policies.
- `GET /api/v1/clusters/{cluster}/qan/timeseries`: bucketed query-load timeseries endpoint with 60-second in-process read cache.
- QAN query-load timeline chart in the UI: click any digest row to show load-over-time trend.
- Native prepared-statement queries captured via `performance_schema.prepared_statements_instances` — previously these appeared only as `<statement/...>` events.
- Fixed negative `ROWS_SENT` / `ROWS_EXAMINED` from prepared-statement address reuse (counter wrapping on 32-bit fields).
- Fixed per-user/digest accuracy and real `period_sec` calculation in cumulative-dump delta logic.

### Performance
- Analyzer: windowed workload scoring, parallel probe runner, 30-day cached reads.
- Store: bulk-load `table_stat` and `index_usage` snapshots via PostgreSQL `COPY` (10× faster inserts).
- Shared TTL read cache (`internal/cache`) for expensive repeated queries.

### Added — Infrastructure
- `deploy/` all-in-one omnibus Dockerfile (PostgreSQL + nginx + dbctld in a single image).
- CNCF governance files: `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `MAINTAINERS.md`.
- GitHub Actions CI workflow for automated testing and container scanning.
- `tests/api/` directory consolidating API test scripts.
- `docs/` directory for deployment and integration guides.

### Changed
- Refactored `cmd/dbctld/main.go` into thin entry point + `cmd/dbctld/app/app.go` (application setup).
- `deploy/config.yaml`: resource limits, PostgreSQL connection/worker tuning, `server.write_mode` flag.

## [0.1.0] - 2026-05-29

### Added
- Initial release: Go/Chi REST API backend with React 18 + TypeScript frontend.
- Multi-cluster MySQL management with HMAC-SHA256 request signing.
- PostgreSQL config store with golang-migrate migrations and sqlc generated queries.
- TimescaleDB hypertable support with automatic fallback to plain PostgreSQL.
- Vault Database Secret Engine integration for dynamic MySQL credentials.
- AES-256-GCM credential encryption for the store backend.
- Background metrics collector with configurable intervals.
- Audit logging with 90-day retention.
- DBA features: process list, slow query analysis, schema browser, InnoDB status.
- PMM (Percona Monitoring and Management) integration.
