# Configuration

dbctld is configured via a YAML file plus `DBCTL_*` environment variable overrides.

**Env var rule**: `DBCTL_` prefix + uppercase key with dots replaced by underscores.  
`database.host` → `DBCTL_DATABASE_HOST`

Config file search order (when `--config` is not set):
1. `./config.yaml`
2. `~/.dbctl/config.yaml`
3. `/etc/dbctl/config.yaml`

---

## Required Settings

These must be set before dbctld will start:

| Setting | Env Var | How to Generate |
|---|---|---|
| `server.api_key` | `DBCTL_SERVER_API_KEY` | `openssl rand -hex 32` |
| `credentials.encryption_key` | `DBCTL_ENCRYPTION_KEY` | `openssl rand -base64 32` |
| PostgreSQL user | `DBCTL_DB_USER` | — |
| PostgreSQL password | `DBCTL_DB_PASSWORD` | — |

`server.jwt_secret` is optional but strongly recommended for production (`openssl rand -hex 32`). When absent, a random secret is generated at startup and all sessions are invalidated on restart.

---

## Full config.yaml Reference

```yaml
# ── PostgreSQL (internal store) ────────────────────────────────────────────────
database:
  host: "localhost"          # default
  port: 5432
  name: "dbctld"
  ssl_mode: "prefer"         # disable | allow | prefer | require | verify-ca | verify-full

  # Credential: direct value (GitOps) OR env-var name.
  # Direct value takes precedence. Never commit passwords to version control.
  user: ""                   # env: DBCTL_DATABASE_USER
  password: ""               # env: DBCTL_DATABASE_PASSWORD
  user_env_var: "DBCTL_DB_USER"
  pwd_env_var:  "DBCTL_DB_PASSWORD"

  max_conns: 25
  min_conns: 2

# ── HashiCorp Vault (optional) ─────────────────────────────────────────────────
vault:
  enabled: false
  address: "https://127.0.0.1:8200"
  tls_skip_verify: false

  auth:
    role_id_env_var:   "VAULT_ROLE_ID"
    secret_id_env_var: "VAULT_SECRET_ID"
    token_env_var:     "VAULT_TOKEN"

  database:
    mount: "database"

# ── MySQL credential backend ───────────────────────────────────────────────────
credentials:
  backend: "store"           # "store" | "vault_db_engine"
  encryption_key: ""         # direct 32-byte base64 key (overrides env)
  encryption_key_env: "DBCTL_ENCRYPTION_KEY"

# ── MySQL connection settings ──────────────────────────────────────────────────
mysql:
  port: 3306
  connect_timeout: 5         # seconds
  query_timeout: 30          # seconds
  tls_enabled: false
  max_open_conns: 10
  max_idle_conns: 5
  conn_max_lifetime_sec: 300

# ── HTTP server ────────────────────────────────────────────────────────────────
server:
  listen: "0.0.0.0:8081"
  api_key: ""                # REQUIRED — env: DBCTL_SERVER_API_KEY
  jwt_secret: ""             # env: DBCTL_SERVER_JWT_SECRET
  bootstrap_admin_username: "admin"

  tls_enabled: false
  tls_cert_file: ""
  tls_key_file: ""
  tls_auto_cert_dir: "./tls"

  allowed_origins: []
  rate_limit_rps: 50
  rate_limit_burst: 100

  pprof_enabled: false
  pprof_listen: "127.0.0.1:6060"

# ── Logging ────────────────────────────────────────────────────────────────────
log:
  level: "info"              # debug | info | warn | error
  format: "console"          # console | json
  file: ""                   # empty = stdout

# ── Background collector (scheduler) ──────────────────────────────────────────
collector:
  enabled: true
  poll_interval: "30s"       # cluster_poll probe
  interval: "5m"             # slow_query probe
  schema_interval: "24h"     # table_stat + index_usage probes
  innodb_interval: "30s"
  lag_interval: "15s"
  long_query_interval: "1m"
  lock_monitor_interval: "30s"
  pmm_interval: "5m"
  query_analytics_interval: "5m"
  cleanup_interval: "24h"
  report_interval: "720h"    # 30 days

  retention_days: 30
  retention_per_type: {}     # key: days, e.g. "cleanup.slow_query": 7

  lag_threshold_seconds: 30
  long_query_threshold_seconds: 10

# ── Audit logging ──────────────────────────────────────────────────────────────
audit:
  enabled: true
  log_reads: false           # also audit GET/HEAD requests
  retention_days: 90
```

---

## Environment Variables

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DBCTL_DB_USER` | Yes* | — | PostgreSQL username |
| `DBCTL_DB_PASSWORD` | Yes* | — | PostgreSQL password |
| `DBCTL_SERVER_API_KEY` | Yes | — | Static machine API key |
| `DBCTL_ENCRYPTION_KEY` | Yes** | — | Base64 32-byte AES-256 key |
| `DBCTL_SERVER_JWT_SECRET` | Recommended | random | HS256 token signing secret |
| `VAULT_ROLE_ID` | Vault only | — | AppRole role ID |
| `VAULT_SECRET_ID` | Vault only | — | AppRole secret ID |
| `VAULT_TOKEN` | Vault fallback | — | Static Vault token |
| `DBCTL_DATABASE_HOST` | No | `localhost` | PostgreSQL host |
| `DBCTL_DATABASE_PORT` | No | `5432` | PostgreSQL port |
| `DBCTL_DATABASE_NAME` | No | `dbctld` | PostgreSQL database |
| `DBCTL_DATABASE_SSL_MODE` | No | `prefer` | PostgreSQL SSL mode |
| `DBCTL_MYSQL_PORT` | No | `3306` | Default MySQL port |
| `DBCTL_MYSQL_TLS_ENABLED` | No | `false` | MySQL TLS |
| `DBCTL_SERVER_LISTEN` | No | `0.0.0.0:8081` | HTTP bind address |
| `DBCTL_SERVER_TLS_ENABLED` | No | `false` | In-process TLS |
| `DBCTL_SERVER_TLS_AUTO_CERT_DIR` | No | `./tls` | Auto-cert storage path |
| `DBCTL_SERVER_RATE_LIMIT_RPS` | No | `50` | Rate limit (req/sec per principal) |
| `DBCTL_SERVER_PPROF_ENABLED` | No | `false` | Enable Go pprof endpoint |
| `DBCTL_LOG_LEVEL` | No | `info` | Log level |
| `DBCTL_LOG_FORMAT` | No | `console` | Log format |
| `DBCTL_AUDIT_ENABLED` | No | `true` | Audit middleware on/off |
| `DBCTL_AUDIT_LOG_READS` | No | `false` | Audit GET/HEAD requests |
| `DBCTL_AUDIT_RETENTION_DAYS` | No | `90` | Audit retention |
| `DBCTL_COLLECTOR_ENABLED` | No | `true` | Scheduler on/off |
| `DBCTL_COLLECTOR_POLL_INTERVAL` | No | `30s` | Cluster poll interval |
| `DBCTL_VAULT_ENABLED` | No | `false` | Enable Vault |
| `DBCTL_VAULT_ADDRESS` | Vault only | `https://127.0.0.1:8200` | Vault address |

\* Not required when `database.user` / `database.password` set directly in config.yaml.  
\*\* Not required when `credentials.encryption_key` set directly in config.yaml.

---

## Credential Backend Setup

### store (default)

Passwords encrypted with AES-256-GCM in PostgreSQL.

```bash
# Generate key
export DBCTL_ENCRYPTION_KEY=$(openssl rand -base64 32)

# After startup, set credentials per cluster via API
curl -X PUT http://localhost:8081/api/v1/clusters/prod/credentials \
  -H "X-API-Key: $DBCTL_SERVER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"replication_password":"rep-pass","management_password":"mgmt-pass"}'
```

### vault_db_engine

Dynamic MySQL credentials via Vault Database Secret Engine.

```yaml
credentials:
  backend: "vault_db_engine"

vault:
  enabled: true
  address: "https://vault.example.com:8200"
  auth:
    role_id_env_var: "VAULT_ROLE_ID"
    secret_id_env_var: "VAULT_SECRET_ID"
  database:
    mount: "database"
```

```bash
export VAULT_ROLE_ID=<role-id>
export VAULT_SECRET_ID=<secret-id>
```

See [vault.md](../vault.md) for full Vault setup including role configuration.

---

## TLS Options

| Scenario | Config |
|---|---|
| TLS at nginx (production) | `server.tls_enabled: false` (default) |
| Auto self-signed cert | `server.tls_enabled: true`, leave cert/key paths empty |
| Bring-your-own cert | `server.tls_enabled: true`, set `tls_cert_file` + `tls_key_file` |

---

## Collector Tuning

Probe intervals are seeded from config on first startup. After that, PostgreSQL is the source of truth — change them via API without restarting:

```bash
# Change cluster poll to 1 minute
curl -X PUT http://localhost:8081/api/v1/jobs/scheduled/tasks/cluster_poll \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"interval":"1m"}'
```

Per-type retention override (days):
```yaml
collector:
  retention_per_type:
    "cleanup.slow_query": 7
    "cleanup.table_stat": 90
    "cleanup.index_usage": 90
    "cleanup.node_status": 14
```
