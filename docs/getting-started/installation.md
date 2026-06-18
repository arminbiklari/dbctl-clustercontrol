# Installation

Zero-to-running guide for a developer starting from scratch.

---

## Prerequisites


| Tool                     | Minimum Version | Check                                |
| ------------------------ | --------------- | ------------------------------------ |
| Go                       | 1.22            | `go version`                         |
| Node.js                  | 20              | `node --version`                     |
| PostgreSQL               | 14              | `psql --version`                     |
| Docker + Compose         | 24              | `docker compose version`             |
| MySQL (managed clusters) | 5.7 / 8.0       | target databases, not needed locally |
| HashiCorp Vault          | 1.14 (optional) | `vault version`                      |


> **No Python sidecar.** dbctld is a single Go binary. The React frontend is compiled and embedded into the binary at build time via `//go:embed`. No separate Node.js process runs in production.

---

## Option A — Docker Compose (Fastest)

The stack in `deploy/` starts PostgreSQL and dbctld together. All services run in one command.

### Step 1: Clone the repository

```bash
git clone https://github.com/wallex/dbctl.git
cd dbctl
```

### Step 2: Generate secrets

```bash
# AES-256-GCM key for MySQL credential encryption (32 raw bytes, base64-encoded)
export DBCTL_ENCRYPTION_KEY=$(openssl rand -base64 32)

# API key for machine/automation access
export DBCTL_SERVER_API_KEY=$(openssl rand -hex 32)

# JWT signing secret (persist this for sessions to survive restarts)
export DBCTL_SERVER_JWT_SECRET=$(openssl rand -hex 32)

# PostgreSQL password for the dbctld user
export DBCTL_DB_PASSWORD=$(openssl rand -hex 16)

# Print them so you can copy to a .env file
echo "DBCTL_ENCRYPTION_KEY=$DBCTL_ENCRYPTION_KEY"
echo "DBCTL_SERVER_API_KEY=$DBCTL_SERVER_API_KEY"
echo "DBCTL_SERVER_JWT_SECRET=$DBCTL_SERVER_JWT_SECRET"
echo "DBCTL_DB_PASSWORD=$DBCTL_DB_PASSWORD"
```

Save these to `deploy/.env` — Docker Compose reads it automatically:

```bash
cat > deploy/.env <<EOF
DBCTL_ENCRYPTION_KEY=$DBCTL_ENCRYPTION_KEY
DBCTL_SERVER_API_KEY=$DBCTL_SERVER_API_KEY
DBCTL_SERVER_JWT_SECRET=$DBCTL_SERVER_JWT_SECRET
DBCTL_DB_PASSWORD=$DBCTL_DB_PASSWORD
EOF
```

### Step 3: Start the stack

```bash
docker compose -f deploy/docker-compose.yml up -d

# Watch startup (wait for "dbctld listening")
docker compose -f deploy/docker-compose.yml logs -f dbctld
```

### Step 4: Get the initial admin password

On the first startup with an empty user table, dbctld auto-creates an `admin` account:

```bash
docker logs dbctld 2>&1 | grep "INITIAL ADMIN"
# Output: INITIAL ADMIN PASSWORD for 'admin': <generated-password>
```

### Step 5: Verify

```bash
curl -s http://localhost/api/v1/health
# {"status":"ok","version":"..."}
```

Navigate to `http://localhost` — the login page should appear.

---

## Option B — Local Binary (Full Development Setup)

### Step 1: Clone and build

```bash
git clone https://github.com/wallex/dbctl.git
cd dbctl

# Build Go binary (embeds the pre-compiled React bundle from web/)
make build-go

# Or build everything from source (compiles React + embeds into binary)
make build-local
```

### Step 2: Create the PostgreSQL database

```bash
# Connect as superuser
psql -U postgres

# In psql:
CREATE DATABASE dbctld;
CREATE USER dbctld WITH PASSWORD 'dev-password';
GRANT ALL PRIVILEGES ON DATABASE dbctld TO dbctld;

# PostgreSQL 15+: also grant schema permissions
\c dbctld
GRANT ALL ON SCHEMA public TO dbctld;
\q
```

### Step 3: Set required environment variables

```bash
# PostgreSQL credentials
export DBCTL_DB_USER=dbctld
export DBCTL_DB_PASSWORD=dev-password

# AES-256-GCM key for MySQL credential encryption (required even in dev)
export DBCTL_ENCRYPTION_KEY=$(openssl rand -base64 32)

# API key for X-API-Key authentication
export DBCTL_SERVER_API_KEY=$(openssl rand -hex 32)

# JWT secret (optional — random generated at startup if unset, sessions reset on restart)
export DBCTL_SERVER_JWT_SECRET=$(openssl rand -hex 32)
```

### Step 4: Create a minimal config.yaml

```bash
cat > config.yaml <<'EOF'
database:
  host: "localhost"
  port: 5432
  name: "dbctld"
  user_env_var: "DBCTL_DB_USER"
  pwd_env_var:  "DBCTL_DB_PASSWORD"

credentials:
  backend: "store"
  encryption_key_env: "DBCTL_ENCRYPTION_KEY"

server:
  listen: "0.0.0.0:8081"
  api_key: ""              # read from DBCTL_SERVER_API_KEY via Viper

log:
  level: "debug"
  format: "console"

audit:
  enabled: true
  log_reads: false
  retention_days: 90

collector:
  enabled: true
EOF
```

### Step 5: Start dbctld

```bash
# All three components in one process (recommended for development)
./dbctld serve --config config.yaml

# Or start components separately:
# Terminal 1: HTTP API + migrations
./dbctld httpserver --config config.yaml

# Terminal 2: background probe collector (waits for httpserver migrations)
./dbctld scheduler --config config.yaml

# Terminal 3: performance analyzer
./dbctld analyzer --config config.yaml
```

Wait for the log line: `dbctld listening  addr=0.0.0.0:8081 tls=false`

### Step 6: Retrieve initial admin password

```bash
# The password is logged once at startup when the user table is empty
./dbctld serve --config config.yaml 2>&1 | grep "INITIAL ADMIN"
# Or check your terminal output for the line containing "INITIAL ADMIN PASSWORD"
```

### Step 7: Verify the server

```bash
curl -s http://localhost:8081/api/v1/health
# Expected: {"status":"ok","version":"dev"}

# Login
TOKEN=$(curl -s -X POST http://localhost:8081/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"<initial-password>"}' \
  | jq -r '.access_token')

curl -s http://localhost:8081/api/v1/auth/me \
  -H "Authorization: Bearer $TOKEN" | jq .
# {"username":"admin","role":"admin","clusters":["*"]}
```

---

## Option C — Frontend Development (Hot-Reload)

For UI development, run the Go backend and the Vite dev server separately:

### Step 1: Start the Go backend

```bash
./dbctld serve --config config.yaml
# API running on :8081
```

### Step 2: Start the Vite dev server

```bash
cd frontend
npm install
npm run dev
# Dev server on http://localhost:5173
# Vite proxies /api/* to http://localhost:8081 (configured in vite.config.ts)
```

Navigate to `http://localhost:5173`. Changes to `.tsx` files hot-reload instantly without rebuilding the Go binary.

---

## Adding a Managed MySQL Cluster

### Step 1: Create the cluster record

```bash
curl -s -X POST http://localhost:8081/api/v1/clusters \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "production",
    "instance_name": "prod-cluster-01",
    "mysql_port": 3306,
    "replication_user": "replication",
    "management_user": "dba_admin",
    "cred_backend": "store"
  }' | jq .
```

### Step 2: Add nodes

```bash
# Primary
curl -s -X POST http://localhost:8081/api/v1/clusters/production/nodes \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"hostname":"db-primary.example.com","host":"192.168.1.10","port":3306}'

# Replica
curl -s -X POST http://localhost:8081/api/v1/clusters/production/nodes \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"hostname":"db-replica-01.example.com","host":"192.168.1.11","port":3306}'
```

### Step 3: Store MySQL credentials

The replication user needs `REPLICATION CLIENT, REPLICATION SLAVE` privileges.  
The management user needs `PROCESS, SELECT` on `information_schema`, `performance_schema`, `sys`.

```bash
curl -s -X PUT http://localhost:8081/api/v1/clusters/production/credentials \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "replication_password": "your-replication-password",
    "management_password": "your-management-password"
  }' | jq .
```

Credentials are encrypted with AES-256-GCM before storage in PostgreSQL.

### Step 4: Test connectivity

```bash
curl -s http://localhost:8081/api/v1/clusters/production/credentials/test \
  -H "Authorization: Bearer $TOKEN" | jq .
# All nodes should show "connected": true
```

---

## Vault Setup (Optional — `vault_db_engine` backend)

Use Vault when you want dynamic MySQL credentials instead of static passwords.

### Step 1: Enable the Vault Database Secret Engine

```bash
vault secrets enable database

vault write database/config/production-cluster \
  plugin_name=mysql-database-plugin \
  connection_url="{{username}}:{{password}}@tcp(db-primary.example.com:3306)/" \
  allowed_roles="production-replication,production-management" \
  username="vault-admin" \
  password="vault-admin-password"
```

### Step 2: Create Vault roles

```bash
vault write database/roles/production-replication \
  db_name=production-cluster \
  creation_statements="CREATE USER '{{name}}'@'%' IDENTIFIED BY '{{password}}'; GRANT REPLICATION CLIENT, REPLICATION SLAVE ON *.* TO '{{name}}'@'%';" \
  default_ttl="1h" \
  max_ttl="24h"

vault write database/roles/production-management \
  db_name=production-cluster \
  creation_statements="CREATE USER '{{name}}'@'%' IDENTIFIED BY '{{password}}'; GRANT PROCESS, SELECT ON *.* TO '{{name}}'@'%';" \
  default_ttl="1h" \
  max_ttl="24h"
```

### Step 3: Configure dbctld

```yaml
# config.yaml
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
export VAULT_ROLE_ID=<approle-role-id>
export VAULT_SECRET_ID=<approle-secret-id>
```

See [docs/vault.md](../vault.md) for full Vault AppRole setup.

---

## Running Tests

```bash
# Go backend (includes race detector)
go test -race -v ./...

# Coverage report
go test -race -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# Frontend
cd frontend
npm run test:coverage

# TypeScript check
npm run type-check

# Lint
npm run lint
```

---

## TimescaleDB (Optional Performance Enhancement)

Install the TimescaleDB extension into the dbctld PostgreSQL database for automatic time-series partitioning:

```bash
# In psql as superuser on the dbctld database
CREATE EXTENSION IF NOT EXISTS timescaledb;
```

dbctld detects the extension at startup (`internal/store/schema.go:TimescaleEnabled`) and converts applicable tables to hypertables automatically. No config change required.

---

## Troubleshooting


| Symptom                                                   | Cause                                          | Fix                                                                        |
| --------------------------------------------------------- | ---------------------------------------------- | -------------------------------------------------------------------------- |
| `FATAL: password authentication failed for user "dbctld"` | Wrong `DBCTL_DB_PASSWORD`                      | Verify env var matches `CREATE USER` password                              |
| `key must be 32 bytes` on startup                         | `DBCTL_ENCRYPTION_KEY` decodes to wrong length | Regenerate: `openssl rand -base64 32`                                      |
| `vault auth failed` in logs                               | Vault env vars not set                         | Set `VAULT_ROLE_ID` + `VAULT_SECRET_ID` or `VAULT_TOKEN`                   |
| `waiting for schema migrations` in scheduler              | httpserver hasn't completed migrations         | Start httpserver first; scheduler blocks until ready                       |
| Nodes show `reachable: false`                             | MySQL not reachable from dbctld host           | `mysql -h <node-ip> -u replication -p` to verify; check port 3306 firewall |
| Frontend 404 on `http://localhost:8081`                   | Running `build-go` without building frontend   | Run `make build-local` or use `npm run dev` for development                |


