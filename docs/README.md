# dbctld Documentation

![CI](https://github.com/wallex/dbctl/actions/workflows/ci.yml/badge.svg)
![Coverage](https://codecov.io/gh/wallex/dbctl/branch/main/graph/badge.svg)
![Go Version](https://img.shields.io/github/go-mod/go-version/wallex/dbctl)
![License](https://img.shields.io/badge/license-MIT-blue)
![Docker](https://img.shields.io/badge/docker-omnibus-blue)

**dbctld** is a MySQL cluster control plane — REST API + embedded React UI + background performance advisor, shipped as a single Go binary.

---

## What It Does

| Capability | Details |
|---|---|
| Multi-cluster dashboard | Node health, replication lag, GTID status, metrics |
| Performance advisor | Fragmentation, unused indexes, growth trends, slow queries, lock analysis |
| Safe query execution | Whitelist + blacklist enforced ad-hoc SELECT/SHOW/EXPLAIN |
| Failover orchestration | Ranked candidate selection, change-master workflow with dry-run |
| Audit trail | Every DBA operation logged with user, IP, action, result |
| Role-based access | viewer / operator / dba / admin with per-cluster ACL |
| Credential security | AES-256-GCM encrypted at rest or Vault Database Secret Engine |

---

## Quick Start

### Docker (recommended)

```bash
# 1. Generate an encryption key
ENCRYPTION_KEY=$(openssl rand -base64 32)

# 2. Start the stack (PostgreSQL + dbctld)
docker compose -f deploy/docker-compose.yml up -d

# 3. Get the initial admin password
docker logs dbctld 2>&1 | grep "INITIAL ADMIN"

# 4. Open the UI
open http://localhost
```

### Local binary

```bash
# Build
make build-local

# Set required env vars
export DBCTL_DB_USER=dbctld
export DBCTL_DB_PASSWORD=secret
export DBCTL_SERVER_API_KEY=my-api-key
export DBCTL_ENCRYPTION_KEY=$(openssl rand -base64 32)

# Run (requires PostgreSQL on localhost:5432/dbctld)
./dbctld serve --config config.yaml
```

---

## Documentation Map

| Section | What You'll Find |
|---|---|
| [Getting Started](getting-started/installation.md) | Zero-to-running setup |
| [Configuration](getting-started/configuration.md) | All env vars and config keys |
| [First Run Verification](getting-started/first-run.md) | Health checks and smoke tests |
| [Architecture Overview](architecture/overview.md) | System diagram and narrative |
| [Components](architecture/components.md) | HTTP server, scheduler, analyzer, CLI |
| [Data Flow](architecture/data-flow.md) | Request lifecycle and data pipeline |
| [Security Overview](security/overview.md) | Security posture summary |
| [Authentication & RBAC](security/auth.md) | JWT, roles, per-cluster ACL |
| [Encryption](security/encryption.md) | AES-256-GCM and Vault credentials |
| [Audit Logging](security/audit-logging.md) | What's logged and how |
| [Security Tests](security/security-tests.md) | Test cases covering security controls |
| [Shift-Left Pipeline](security/shift-left-pipeline.md) | SAST, linting, image scanning |
| [API Reference](api-reference/endpoints.md) | All 60+ endpoints with auth requirements |
| [Vault Setup](vault.md) | HashiCorp Vault Database Secret Engine |
| [Testing Guide](testing-guide.md) | Manual UI and integration test procedures |
| [Implementation Status](test-status.md) | Current feature and test status |
| [Docker Deployment](docker.md) | Container configuration |
| [Metric Catalog](observability/metric-catalog.md) | Stable metric names, units, sources, and alert candidates |
| [Module Rollout](operations/module-rollout.md) | Panel-managed module settings, lifecycle, and migration behavior |

---

## Architecture in 30 Seconds

```
React UI → Nginx → Go API (JWT, RBAC, Audit)
                       ↓
                  PostgreSQL ←── Scheduler (10 MySQL probes)
                       ↑
                  Analyzer (11 analysis fns → recommendations)
                       ↓
             Managed MySQL Clusters
```

Three independently runnable components — `httpserver`, `scheduler`, `analyzer` — communicate only through PostgreSQL. Run all three with `dbctld serve` or deploy separately for independent scaling.

---

## Requirements

| Component | Minimum Version |
|---|---|
| Go | 1.22+ |
| PostgreSQL | 14+ (16+ recommended) |
| TimescaleDB | 2.x (optional, improves time-series query performance) |
| Node.js | 20+ (for frontend development only) |
| Docker | 24+ (for container deployment) |
