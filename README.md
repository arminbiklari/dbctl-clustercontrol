# dbctl — MySQL Cluster Control Panel

Expert-grade React UI for managing MySQL clusters with comprehensive security, multi-cluster support, and advanced replication management.

Status
Version
Go
React
License

## Table of Contents

- [Features](#features)
- [Architecture](#architecture)
- [Prerequisites](#prerequisites)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Configuration](#configuration)
- [Usage](#usage)
- [API Documentation](#api-documentation)
- [Security](#security)
- [Docker Deployment](#docker-deployment)
- [Testing](#testing)
- [Troubleshooting](#troubleshooting)

---

## Features

### 🎯 Core Capabilities

- **Multi-Cluster Management**: Manage multiple MySQL clusters with independent credentials
- **Real-Time Monitoring**: Live cluster health, replication lag, node status
- **Failover Management**: Change master, candidate ranking, dry-run mode
- **Node Operations**: Promote replicas, maintenance mode, connection draining
- **Replication Tracking**: Binlog position, GTID status, lag visualization
- **User Management**: Create, modify, grant/revoke privileges
- **Query Execution**: Safe remote query execution with whitelisting
- **Performance Advisor**: Security, schema, index, workload and query recommendations from live state, history and PMM
- **Query Analytics (QAN)**: Per-query / database / user load over time, computed from `performance_schema` deltas and stored as TimescaleDB time-series — click any row for a load-over-time trend chart
- **Audit Logging**: Complete operation history with 90-day retention

### 🔒 Security Features

- **Three-Tier MySQL Credentials**: Separate replication / monitor / management accounts — monitoring runs with least-privilege; SUPER only used for writes
- **Live Superuser Elevation**: Write operations require on-demand MySQL admin credentials per-request (15-min TTL cache in browser memory only); a stolen panel JWT cannot write to MySQL
- **Write-Mode Feature Flag**: `server.write_mode: false` globally disables all MySQL write operations (failover, DDL, user management) with one config restart
- **Role-Based Access Control**: viewer, operator (read + monitoring), dba (+ query execute), admin (full writes)
- **Cluster-Level Authorization**: Per-user cluster access restrictions
- **AES-256-GCM Encryption**: Sensitive data protection at rest (credentials, monitor passwords)
- **Query Whitelisting**: Predefined safe queries + dangerous operation blocking
- **SQL Injection Prevention**: Query validation and sanitization; identifiers backtick-quoted
- **Credential Management**: Passwords zeroed after use, never logged, separate per tier

### 🎨 User Interface

- **Modern Dark Theme**: Professional design with Tailwind CSS
- **Responsive Layout**: Desktop and tablet optimized
- **Real-Time Updates**: Auto-refresh with configurable intervals
- **Advanced Filtering**: Search and filter across all views
- **Intuitive Workflows**: Dry-run before execute pattern

---

## Architecture

### High-Level Overview

```
┌─────────────────┐
│   React UI      │
│  (Port 3000)    │
└────────┬────────┘
         │ HTTPS
         ↓
┌─────────────────────────┐
│  Nginx Reverse Proxy    │
│  (Port 80/443)          │
└────────┬────────────────┘
         │ HTTP (internal)
         ↓
┌─────────────────────────┐
│  dbctld API             │
│  (Port 8081)            │
│  Go + Chi Router        │
└────────┬────────────────┘
         │ TCP/3306
         ↓
┌─────────────────────────┐
│  MySQL Clusters         │
│  (Master + Replicas)    │
└─────────────────────────┘
```

### Component Stack


| Layer           | Technology              | Purpose                        |
| --------------- | ----------------------- | ------------------------------ |
| **Frontend**    | React 18 + TypeScript   | UI & state management          |
| **HTTP Server** | Nginx                   | Reverse proxy, TLS termination |
| **Backend API** | Go 1.26 + Chi Router    | REST API, cluster operations   |
| **Metrics Store** | PostgreSQL 17 + TimescaleDB 2 | Config store + advisor/QAN time-series (hypertables, compression, retention) |
| **Database**    | MySQL 5.7+ / 8.0        | Cluster management targets     |
| **Container**   | Docker + Docker Compose | Orchestration & deployment     |


---

## Prerequisites

### System Requirements

- **OS**: Linux, macOS, or Windows (with Docker)
- **Docker**: 20.10+ (for containerized deployment)
- **RAM**: 2GB minimum (4GB+ recommended)
- **Network**: Connectivity to MySQL cluster nodes

### For Local Development

- **Go**: 1.26+
- **Node.js**: 16+
- **npm**: 8+

---

## Installation

### Option 1: Docker Compose (Recommended)

```bash
# Clone repository
git clone https://github.com/your-org/dbctl.git
cd dbctl

# Generate required secrets (do this once; store them safely)
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
export DBCTL_DB_PASSWORD="$(openssl rand -base64 24)"
export DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"

# Start services
docker-compose up -d

# Access UI
open http://localhost
```

> **API key is required.** The daemon will refuse to start if `DBCTL_SERVER_API_KEY` is empty.
> Add it to a `.env` file (never commit it):
> ```bash
> cp .env.example .env
> # Fill in DBCTL_SERVER_API_KEY, DBCTL_DB_PASSWORD, DBCTL_ENCRYPTION_KEY
> ```

### Option 2: Local Development

#### Backend Setup

```bash
# Install Go dependencies
go mod download

# Generate secrets
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
export DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"
export DBCTL_DB_USER=dbctld
export DBCTL_DB_PASSWORD=devpassword

# Start daemon
./dbctld --config config.yaml
# Server listens on http://localhost:8081
```

Or simply use the restart script (generates a dev key automatically if not set):
```bash
bash restart-backend.sh
```

#### Frontend Setup

```bash
cd frontend

# Install dependencies
npm install

# Start dev server
npm run dev
# Frontend available at http://localhost:5173

# Development server proxies /api to http://localhost:8081
```

---

## Quick Start

### Option A — Docker (recommended, zero setup)

```bash
docker run -d \
  -p 80:80 \
  -v dbctld-data:/data \
  --name dbctld \
  ghcr.io/your-org/dbctld:latest

# Get the initial admin password from the logs:
docker logs dbctld 2>&1 | grep "INITIAL ADMIN"

# Health check:
curl http://localhost/api/v1/health
```

Open `http://localhost` — log in with the printed credentials, change the password.

All secrets (encryption key, database) are auto-generated on first boot and persisted in the `/data` volume. No env vars required.

Optional overrides:

```bash
docker run -d -p 80:80 -v dbctld-data:/data \
  -e DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)" \
  -e DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)" \
  -v ./my-config.yaml:/etc/dbctl/config.yaml:ro \
  ghcr.io/your-org/dbctld:latest
```

### Option B — Local / Development

#### 1. Configure

Copy and edit the example config:

```bash
cp config/config.example.yaml config.yaml
```

Key settings in `config.yaml`:

```yaml
server:
  listen: "0.0.0.0:8082"

database:
  host: "127.0.0.1"
  port: 5432
  name: dbctld
  user_env_var: DBCTL_DB_USER
  pwd_env_var: DBCTL_DB_PASSWORD

log:
  level: "info"
  format: "json"
```

Clusters and MySQL nodes are managed through the web UI after first login — no YAML cluster definitions needed.

#### 2. Set Environment Variables

```bash
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
export DBCTL_DB_USER=dbctld
export DBCTL_DB_PASSWORD="$(openssl rand -base64 24)"
export DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"

# Optional — for vault_db_engine credential backend:
# export VAULT_ROLE_ID=...
# export VAULT_SECRET_ID=...
```

#### 3. Start

```bash
# Full dev stack (TimescaleDB + nginx + dbctld):
make dev

# Or individually:
./dbctld serve --config config.yaml
cd frontend && npm run dev
```

### 5. Access UI

```
http://localhost           # Production (nginx + frontend + backend)
http://localhost:5173      # Development (frontend only)
http://localhost:8081/api  # API endpoints
```

---

## Configuration

### Environment Variables

| Variable                | Required | Description                                                        |
|-------------------------|----------|--------------------------------------------------------------------|
| `DBCTL_SERVER_API_KEY`  | **Yes**  | Bearer token for API auth. Generate: `openssl rand -base64 32`    |
| `DBCTL_DB_USER`         | **Yes**  | PostgreSQL username                                                |
| `DBCTL_DB_PASSWORD`     | **Yes**  | PostgreSQL password                                                |
| `DBCTL_ENCRYPTION_KEY`  | **Yes*** | AES-256-GCM key (base64, must decode to 32 bytes). *Required for store backend |
| `VAULT_ROLE_ID`         | No       | Vault AppRole ID (vault_db_engine backend)                        |
| `VAULT_SECRET_ID`       | No       | Vault AppRole secret (vault_db_engine backend)                    |
| `VAULT_TOKEN`           | No       | Vault static token fallback                                        |
| `LOG_LEVEL`             | No       | `debug` \| `info` \| `warn` \| `error` (default: `info`)         |
| `LOG_FORMAT`            | No       | `json` \| `console` (default: `json`)                             |

> **Removed in this release:** `HMAC_SECRET` (client-side HMAC signing was removed — the secret was browser-accessible via XSS). API authentication uses `DBCTL_SERVER_API_KEY` over TLS.

### config.yaml Reference

```yaml
server:
  listen: "0.0.0.0:8081"
  # Set via DBCTL_SERVER_API_KEY env var — never hardcode here.
  api_key: ""

  # Globally enable/disable MySQL write operations.
  # false = all non-GET/HEAD blocked with 403 (panel becomes read-only).
  # Requires restart to change. Default: true.
  write_mode: true

  # Optional in-process TLS (TLS 1.3). Leave empty when nginx terminates TLS.
  # tls_cert_file: /etc/dbctl/tls/server.crt
  # tls_key_file:  /etc/dbctl/tls/server.key

  # CORS allow-list for browser clients. Empty = same-origin only.
  # allowed_origins:
  #   - https://dbctl.example.com

  # Per-IP rate limiting (requests/s and burst size).
  rate_limit_rps: 20
  rate_limit_burst: 40

mysql:
  port: 3306
  connect_timeout: 5
  query_timeout: 30     # max 60s for client-supplied timeout
  tls_enabled: false    # set true per-cluster if MySQL supports it

database:              # Internal PostgreSQL config store
  host: localhost
  port: 5432
  name: dbctld
  user_env_var: DBCTL_DB_USER
  pwd_env_var: DBCTL_DB_PASSWORD
  ssl_mode: prefer      # prefer | require | verify-full

log:
  level: "info"
  format: "json"  # or "text"
  file: "/var/log/dbctl/dbctld.log"

security:
  hmac_secret: "${HMAC_SECRET}"
  encryption_key: "${ENCRYPTION_KEY}"
  query_timeout: 30
  rate_limit: 100  # requests per minute
```

---

## Usage

### Web UI Walkthrough

#### 1. Cluster Selection

- Click cluster from sidebar to switch
- Search/filter clusters by name
- View cluster metadata (nodes, databases)

#### 2. Status Dashboard

- **KPI Cards**: Master uptime, avg lag, connections, QPS
- **Health Gauge**: Overall cluster health percentage
- **Lag Timeline**: 24-hour replication lag history
- **Node Table**: Per-node status, replication threads, lag

#### 3. Node Management

- **Filter Nodes**: By role (master/replica), status, search by hostname
- **Node Details**: Click node for full information
- **Actions**: Promote replica, enter maintenance mode, drain connections

#### 4. Binlog Viewer

- **Master Status**: Current binlog file, position, GTID
- **Replica Lag**: Per-replica lag visualization
- **Events**: Recent binlog events with timestamps and user

#### 5. Query Executor

- **Whitelist Mode** (Default): Select from predefined safe queries
- **Freeform Mode**: Execute custom SELECT/SHOW/EXPLAIN queries
- **Results**: Sortable grid with CSV export
- **Audit**: All queries logged with timestamp and user

#### 6. Replication Management

- **Candidate Ranking**: View eligible replicas for promotion
- **Change Master**: Select new master or auto-select
- **Dry-Run**: Validate operation before execution
- **Failover**: Execute actual master change

### API Usage Examples

#### Get Cluster Status

```bash
curl -X GET http://localhost:8081/api/v1/clusters/production/status \
  -H "X-API-Key: your-api-key"
```

Response:

```json
{
  "data": {
    "cluster_name": "production",
    "nodes": [
      {
        "hostname": "db-primary",
        "status": {
          "is_master": true,
          "reachable": true,
          "master_status": {
            "file": "mysql-bin.000042",
            "position": 154856
          }
        }
      }
    ]
  },
  "timestamp": "2024-05-29T10:00:00Z"
}
```

#### Execute Remote Query

Requires DBA or admin role. Only `SELECT`, `SHOW`, `EXPLAIN`, `DESCRIBE` are permitted.

```bash
curl -X POST http://localhost:8081/api/v1/clusters/production/nodes/db-primary/query \
  -H "X-API-Key: $DBCTL_SERVER_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"query": "SHOW PROCESSLIST", "timeout": 30}'
```

#### Get Metrics

```bash
curl -X GET http://localhost:8081/api/v1/clusters/production/metrics \
  -H "X-API-Key: your-api-key"
```

Response:

```json
{
  "data": {
    "cluster_name": "production",
    "master_uptime": 432000,
    "avg_replica_lag": 2.5,
    "max_replica_lag": 5,
    "connection_count": 127,
    "qps": 234.5,
    "health_percentage": 95.0,
    "timestamp": "2024-05-29T10:00:00Z"
  }
}
```

---

## API Documentation

### Authentication

All `/api/v1/*` requests require the `X-API-Key` header (or `Authorization: Bearer <key>`):

```bash
curl -H "X-API-Key: $DBCTL_SERVER_API_KEY" http://localhost:8081/api/v1/clusters
```

> **Note:** Client-side HMAC signing (`X-Signature`/`X-Timestamp`) has been removed. The browser UI no longer stores signing secrets. Request integrity is provided by TLS.

### Cluster Endpoints

#### List Clusters

```
GET /api/v1/clusters
Response: ClusterConfig[]
```

#### Get Cluster Details

```
GET /api/v1/clusters/{cluster}
Response: ClusterConfig
```

#### Get Cluster Status

```
GET /api/v1/clusters/{cluster}/status
Response: ClusterStatus
```

#### Get Cluster Metrics

```
GET /api/v1/clusters/{cluster}/metrics
Response: ClusterMetrics
```

### Node Endpoints

#### Get Node Details

```
GET /api/v1/clusters/{cluster}/nodes/{hostname}
Response: NodeDetail
```

#### Node Action

```
POST /api/v1/clusters/{cluster}/nodes/{hostname}/action
Body: { action: "promote" | "maintenance" | "drain" }
Response: Job
```

#### Get Node Variables

```
GET /api/v1/clusters/{cluster}/nodes/{hostname}/variables
Response: Record<string, string>
```

#### Set Node Variable

```
POST /api/v1/clusters/{cluster}/nodes/{hostname}/variables
Body: { variable_name, new_value }
Response: Job
```

### Replication Endpoints

#### Get Replication Status

```
GET /api/v1/clusters/{cluster}/replication
Response: ReplicationStatus
```

#### Get Failover Candidates

```
GET /api/v1/clusters/{cluster}/replication/candidates
Response: ReplicationCandidate[]
```

#### Change Master (Dry-Run)

```
POST /api/v1/clusters/{cluster}/replication/change-master/dry-run
Body: { new_master, skip_master_check, allow_backup_node }
Response: Job
```

#### Change Master (Execute)

```
POST /api/v1/clusters/{cluster}/replication/change-master
Body: { new_master, skip_master_check, allow_backup_node }
Response: Job
```

### Binlog Endpoints

#### Get Binlog Status

```
GET /api/v1/clusters/{cluster}/binlog/status
Response: BinlogStatus
```

#### Get Binlog Events

```
GET /api/v1/clusters/{cluster}/binlog/events?limit=50&offset=0
Response: { events: BinlogEvent[], total_count: number }
```

### Query Endpoints

#### Execute Query

Requires `dba` or `admin` role. Only `SELECT`/`SHOW`/`EXPLAIN`/`DESCRIBE` are permitted — validation is always enforced server-side.

```
POST /api/v1/clusters/{cluster}/nodes/{hostname}/query
Body: { query, timeout? }     # timeout max 60s; is_whitelist removed
Response: { rows, columns, execution_time_ms, audit_id }
```

#### Validate Query

```
POST /api/v1/query/validate
Body: { query }
Response: { valid: boolean, error?: string }
```

#### Get Whitelist

```
GET /api/v1/query/whitelist
Response: WhitelistQuery[]
```

### User Endpoints

#### List Users

```
GET /api/v1/clusters/{cluster}/users
Response: UserAccount[]
```

#### Create User

```
POST /api/v1/clusters/{cluster}/users
Body: { username, host, password }
Response: Job
```

#### Drop User

```
DELETE /api/v1/clusters/{cluster}/users/{username}?host={host}
Response: Job
```

#### Get User Grants

```
GET /api/v1/clusters/{cluster}/users/{username}/grants?host={host}
Response: { grant_sql }[]
```

### Job Endpoints

#### List Jobs

```
GET /api/v1/jobs
Response: Job[]
```

#### Get Job Details

```
GET /api/v1/jobs/{job_id}
Response: Job
```

### Audit Endpoints

#### List Audit Log

```
GET /api/v1/audit/log?cluster={cluster}&action_type={type}&limit=100
Response: AuditEntry[]
```

---

## Security

### Authentication

All API endpoints require the bearer token set via `DBCTL_SERVER_API_KEY`. The daemon **refuses to start** if this value is empty.

```bash
# Generate a strong key (do once, store securely):
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
```

The comparison is constant-time (`crypto/subtle`) to resist timing attacks.

> Client-side HMAC signing was removed. Storing the HMAC secret in the browser made it readable by any XSS. Use TLS (nginx or `server.tls_cert_file`) for transport security.

### Authorization (RBAC)

Four roles with increasing permissions, enforced server-side on every mutating route:

| Role       | What they can do                                                              |
|------------|-------------------------------------------------------------------------------|
| `viewer`   | Read-only (GET requests)                                                      |
| `operator` | Read + monitoring only (no MySQL writes since v0.4.0)                         |
| `dba`      | Read + monitoring + remote query execution (SELECT/SHOW/EXPLAIN only)         |
| `admin`    | Full access: all MySQL writes (failover, user CRUD, set variables, kill), cluster config, credentials |

> **v0.4.0 change:** All MySQL write routes are now `admin`-only. `operator` no longer has write access. Write routes additionally require live MySQL superuser credentials in `X-DB-Username` / `X-DB-Password` headers — the stored management password is never used as a write-path fallback.

The current shared-key deployment grants admin. Per-key roles are a planned extension.

### Rate Limiting

Per-client-IP token bucket (default: 20 req/s, burst 40). Configurable:

```yaml
server:
  rate_limit_rps: 20
  rate_limit_burst: 40
```

Returns `429 Too Many Requests` with a `Retry-After: 1` header.

### Query Safety

All query execution paths are validated server-side — there is no client bypass flag:

- Only `SELECT`, `SHOW`, `EXPLAIN`, `DESCRIBE` are permitted
- `--`, `/*`, `#` comments rejected
- Multi-statement (`;`) rejected
- Auto-`LIMIT 1000` added to `SELECT`
- Timeout capped at 60 seconds (regardless of client request)
- All queries logged in audit trail

### SQL Injection Prevention

- MySQL identifiers (username, host, db, table) are backtick-quoted with full escaping
- Privilege keywords are validated against an allow-list (letters and spaces only)
- DSN passwords are URL-encoded before building connection strings

### Three-Tier MySQL Credential Model

| Tier | Account | Used for | Required grants |
|------|---------|----------|-----------------|
| **replication_user** | `replication` (or custom) | Binlog/GTID probes | `REPLICATION CLIENT` |
| **monitor_user** | `dbctl_monitor` (recommended) | All read-only ops: processlist, schema, slow query, QAN, advisor, metrics, query execute | `REPLICATION CLIENT`, `PROCESS`, `SELECT ON performance_schema.*`, `SELECT ON information_schema.*`, `SELECT ON sys.*`, `SELECT ON mysql.user` |
| **management_user** | DBA/root account | MySQL write operations only: failover, user CRUD, set variables, kill, semi-sync | `SUPER` (or MySQL 8: `SYSTEM_VARIABLES_ADMIN` + `REPLICATION_SLAVE_ADMIN` + `CREATE USER`) |

The management user credentials are **never stored in or used by** read paths. They are supplied per-request by the panel admin at write time and held in browser memory with a 15-minute TTL.

#### Setting Up the Monitor User

```sql
-- MySQL 8.0+
CREATE USER IF NOT EXISTS 'dbctl_monitor'@'%' IDENTIFIED BY '<strong-password>';
GRANT REPLICATION CLIENT ON *.* TO 'dbctl_monitor'@'%';
GRANT PROCESS ON *.* TO 'dbctl_monitor'@'%';
GRANT SELECT ON performance_schema.* TO 'dbctl_monitor'@'%';
GRANT SELECT ON information_schema.* TO 'dbctl_monitor'@'%';
GRANT SELECT ON sys.* TO 'dbctl_monitor'@'%';
GRANT SELECT ON mysql.user TO 'dbctl_monitor'@'%';
FLUSH PRIVILEGES;
```

```sql
-- MySQL 5.7 (simplified equivalent)
CREATE USER IF NOT EXISTS 'dbctl_monitor'@'%' IDENTIFIED BY '<strong-password>';
GRANT SELECT, PROCESS, REPLICATION CLIENT ON *.* TO 'dbctl_monitor'@'%';
GRANT SELECT ON performance_schema.* TO 'dbctl_monitor'@'%';
FLUSH PRIVILEGES;
```

Then configure in **Settings → Cluster Credentials**: set `Monitor Username` and `Monitor Password`. If left empty, the system falls back to `management_user` with a log warning.

### Credential Handling

- **Never logged**: Internal errors are logged server-side; clients receive generic messages
- **Zeroed after use**: `[]byte` password slices are explicitly zeroed on every code path
- **Base64-required**: Encryption key must be valid base64 (raw-bytes fallback removed)
- **Separate credentials**: Three distinct MySQL accounts; management never used for reads

### Data Protection

- **Encryption**: AES-256-GCM with random nonce for each write
- **Transport**: HTTPS via nginx or in-process TLS 1.3 (`server.tls_cert_file`)
- **Audit**: All operations logged (in-memory ring buffer; PostgreSQL persistence coming)

See [Security Overview](docs/security/overview.md) for detailed security documentation.

---

## Docker Deployment

### Using Docker Compose (Complete Stack)

```bash
# 1. Generate secrets
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
export DBCTL_DB_PASSWORD="$(openssl rand -base64 24)"
export DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"

# 2. Start stack
docker-compose up -d
```

> `DBCTL_SERVER_API_KEY` and `DBCTL_DB_PASSWORD` are **required** — the compose file uses `:?` syntax and will fail immediately with a clear message if they are missing.

Includes:

- **nginx** (port 80/443): Reverse proxy + TLS termination
- **dbctld** (port 8081): API server (internal only, not exposed to host)
- **postgres** (internal only): Config store, not exposed on host port
- **frontend** (compiled into dbctld): React UI
- **MySQL** (port 3306): Optional test database

### Dockerfile Layers

```dockerfile
# Stage 1: Build frontend
FROM node:18-alpine AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend . 
RUN npm run build

# Stage 2: Build backend
FROM golang:1.26-alpine AS backend-builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/frontend/dist ./web/static
RUN go build -o dbctld ./cmd/dbctld/main

# Stage 3: Runtime
FROM alpine:latest
EXPOSE 8081
ENV DBCTL_REPLICATION_PASSWORD="" \
    DBCTL_MANAGEMENT_PASSWORD="" \
    HMAC_SECRET="" \
    ENCRYPTION_KEY=""
COPY --from=backend-builder /app/dbctld /usr/local/bin/
COPY config/config.example.yaml /etc/dbctl/config.yaml
ENTRYPOINT ["dbctld", "--config", "/etc/dbctl/config.yaml"]
```

### Environment Variables (Docker)

```bash
# Required — pass to docker run or set in .env for docker-compose:
DBCTL_SERVER_API_KEY=<openssl rand -base64 32>
DBCTL_DB_PASSWORD=<openssl rand -base64 24>
DBCTL_ENCRYPTION_KEY=<openssl rand -base64 32>

# Optional:
LOG_LEVEL=info
LOG_FORMAT=json
```

### Nginx Configuration

```nginx
upstream dbctld {
    server dbctld:8081;
}

server {
    listen 80;
    server_name _;
    
    # Redirect HTTP to HTTPS in production
    # return 301 https://$server_name$request_uri;
    
    # Serve frontend
    location / {
        proxy_pass http://dbctld;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection 'upgrade';
        proxy_set_header Host $host;
        proxy_cache_bypass $http_upgrade;
    }
    
    # API endpoints
    location /api/ {
        proxy_pass http://dbctld;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        
        # Higher timeout for long-running queries
        proxy_read_timeout 60s;
        proxy_send_timeout 60s;
    }
}
```

### Production Deployment

For production, use `docker-compose.prod.yml`:

```bash
docker-compose -f docker-compose.prod.yml up -d
```

Features:

- TLS/SSL certificates (via Let's Encrypt)
- Persistence volumes
- Resource limits
- Health checks
- Log rotation

---

## Testing

### Run Tests

```bash
# Backend tests
go test -v ./...

# Frontend tests
cd frontend && npm test

# Integration tests
./tests/integration.sh

# Coverage report
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

### Test Scenarios

- ✅ Cluster discovery and node status
- ✅ Replication monitoring and metrics
- ✅ User management and grants
- ✅ Query execution and whitelisting
- ✅ Security (auth, RBAC, encryption)
- ✅ Audit logging

See [Testing Guide](docs/testing-guide.md) for comprehensive testing procedures.

---

## Troubleshooting

### Cannot Connect to MySQL

```bash
# Check connectivity
telnet mysql-host 3306

# Verify credentials
mysql -h mysql-host -u replication -p

# Check firewall
nmap -p 3306 mysql-host
```

### API Returns 401 Unauthorized

```bash
# Check DBCTL_SERVER_API_KEY is set and non-empty:
echo "${DBCTL_SERVER_API_KEY:0:10}..."

# Test with explicit key:
curl -v -H "X-API-Key: $DBCTL_SERVER_API_KEY" http://localhost:8081/api/v1/health

# If the daemon won't start (key empty):
export DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
bash restart-backend.sh
```

### Query Execution Blocked

```bash
# Check if query is whitelisted
curl http://localhost:8081/api/v1/query/whitelist

# Validate query
curl -X POST http://localhost:8081/api/v1/query/validate \
  -d '{"query":"SELECT 1"}'

# Check logs for details
docker logs dbctld
```

### High Replica Lag

```bash
# Check replica status
SELECT * FROM SHOW SLAVE STATUS\G

# Monitor query processing
SHOW PROCESSLIST;

# Check binary log position
SHOW MASTER STATUS;
```

### Performance Issues

```bash
# Check resource usage
docker stats dbctld

# Increase timeout (if queries timing out)
# Edit config.yaml: query_timeout: 60

# Enable debug logging
# Edit config.yaml: log.level: debug

# Monitor slow queries
SHOW VARIABLES LIKE 'slow_query%';
```

### Certificate Issues (Docker)

```bash
# For Let's Encrypt (docker-compose.prod.yml)
docker-compose logs nginx-certbot

# Manual certificate setup
docker-compose exec nginx nginx -t  # Test config
docker-compose exec nginx nginx -s reload
```

---

## Development

### Frontend Development

```bash
cd frontend
npm install
npm run dev          # Start dev server (port 5173)
npm test            # Run tests
npm run lint        # Check code style
npm run type-check  # TypeScript validation
```

### Backend Development

```bash
go run ./cmd/dbctld/main --config config.yaml
# API available at http://localhost:8081

# Run tests
go test -v ./...

# Generate coverage
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

### Project Structure

```
dbctl/
├── frontend/             # React UI (npm project)
├── internal/             # Backend packages
│   ├── api/             # HTTP handlers and middleware
│   ├── audit/           # Audit logging
│   ├── crypto/          # Encryption utilities
│   ├── query/           # Query executor
│   └── ...
├── cmd/dbctld/main/     # Entry point
├── config/              # Configuration files
├── docker-compose.yml   # Local development stack
├── Dockerfile          # Production image
└── README.md           # This file
```

---

## Contributing

1. Fork repository
2. Create feature branch (`git checkout -b feature/amazing-feature`)
3. Commit changes (`git commit -m 'Add amazing feature'`)
4. Push to branch (`git push origin feature/amazing-feature`)
5. Open Pull Request

### Code Style

- **Go**: `gofmt`, `golint`, no `_test.go` suffix required
- **React**: ESLint, Prettier, TypeScript strict
- **Docs**: Markdown with consistent formatting

---

## License

MIT License - see LICENSE file for details

---

## Support

### Documentation

- [Architecture Guide](docs/architecture/overview.md) - System design
- [Security Guide](docs/security/overview.md) - Security implementation
- [Testing Guide](docs/testing-guide.md) - Testing procedures
- [Implementation Status](docs/test-status.md) - Feature and test status

### Getting Help

1. Check documentation above
2. Review existing issues on GitHub
3. Create detailed issue with:
  - Version (`dbctld --version`)
  - Logs (`docker logs dbctld`)
  - Steps to reproduce
  - Expected vs actual behavior

### Contact

- **Email**: [support@example.com](mailto:support@example.com)
- **Issues**: [https://github.com/your-org/dbctl/issues](https://github.com/your-org/dbctl/issues)
- **Security**: [security@example.com](mailto:security@example.com)

---

## Roadmap

### Future Enhancements

- Multi-master cluster support (Galera, Group Replication)
- Automated backup and restore
- Performance analytics dashboard
- Custom query templates
- Webhook notifications
- Kubernetes operator
- Database migration tools
- Replication delay prediction

---

## Version History

### v0.4.0 (Current) — 2026-06-29

- Three-tier MySQL credential model: replication / monitor / management separation
- Live superuser elevation for writes (15-min TTL, browser memory only)
- Write-mode feature flag (`server.write_mode`) — one-config read-only lock
- Admin-only write routes; operator role is now read + monitoring only
- QAN timeseries hypertables (TimescaleDB) + query-load timeline chart
- Prepared-statement query capture via `performance_schema.prepared_statements_instances`
- Analyzer: windowed workload scoring, parallel runner, bulk COPY for snapshots
- Shared TTL read cache; 60s QAN timeseries endpoint cache

### v0.1.0 — 2026-05-29

- Initial release: Go/Chi REST API + React 18 TypeScript UI
- Multi-cluster MySQL management with PostgreSQL config store
- Vault Database Secret Engine integration
- AES-256-GCM credential encryption
- Background metrics collector, audit logging, DBA tools
- TimescaleDB hypertable support with plain-PostgreSQL fallback

---

**Last Updated**: 2026-06-29  
**Maintained by**: MySQL DBAs  
**Status**: Production Ready ✅
