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
- **Audit Logging**: Complete operation history with 90-day retention

### 🔒 Security Features

- **HMAC-SHA256 Request Signing**: Prevent tampering and replay attacks
- **Role-Based Access Control**: viewer, operator, dba, admin roles
- **Cluster-Level Authorization**: Per-user cluster access restrictions
- **AES-256-GCM Encryption**: Sensitive data protection at rest
- **Query Whitelisting**: Predefined safe queries + dangerous operation blocking
- **SQL Injection Prevention**: Query validation and sanitization
- **Credential Management**: Multiple users per cluster, no logging, secure handling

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

# Start services
docker-compose up -d

# Access UI
open http://localhost
```

### Option 2: Local Development

#### Backend Setup

```bash
# Install Go dependencies
go mod download

# Set credentials
export DBCTL_REPLICATION_PASSWORD="your-repl-password"
export DBCTL_MANAGEMENT_PASSWORD="your-mgmt-password"

# Start daemon
./dbctld --config config.yaml
# Server listens on http://localhost:8081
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

### 1. Configure MySQL Access

Create `config.yaml`:

```yaml
server:
  listen: "0.0.0.0:8081"
  api_key: "your-secure-api-key-here"

mysql:
  replication_user: "replication"
  replication_password: "${DBCTL_REPLICATION_PASSWORD}"
  management_user: "dba_admin"
  management_password: "${DBCTL_MANAGEMENT_PASSWORD}"
  port: 3306
  connect_timeout: 5
  query_timeout: 30

inventory:
  path: "./config/inventory.yaml"

log:
  level: "info"
  format: "json"
```

### 2. Define Cluster Inventory

Create `config/inventory.yaml`:

```yaml
clusters:
  production:
    instance_name: "prod-cluster-01"
    replication_user: "replication"
    databases: ["myapp", "analytics"]
    nodes:
      - hostname: "db-primary.example.com"
        host: "192.168.1.10"
        port: 3306
      - hostname: "db-replica-01.example.com"
        host: "192.168.1.11"
        port: 3306
      - hostname: "db-replica-02.example.com"
        host: "192.168.1.12"
        port: 3306

  staging:
    instance_name: "stage-cluster-01"
    replication_user: "replication"
    databases: ["myapp_stage"]
    nodes:
      - hostname: "db-stage-01.example.com"
        host: "192.168.2.10"
        port: 3306
```

### 3. Set Environment Variables

```bash
export DBCTL_REPLICATION_PASSWORD="secure-password-here"
export DBCTL_MANAGEMENT_PASSWORD="admin-password-here"
export HMAC_SECRET="your-hmac-secret-for-request-signing"
export ENCRYPTION_KEY="32-byte-encryption-key-base64"
```

### 4. Start Application

```bash
# Docker Compose
docker-compose up -d

# Local
./dbctld --config config.yaml
# Frontend dev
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


| Variable                     | Default   | Description                               |
| ---------------------------- | --------- | ----------------------------------------- |
| `DBCTL_REPLICATION_PASSWORD` | Required  | MySQL replication user password           |
| `DBCTL_MANAGEMENT_PASSWORD`  | -         | MySQL management user password (optional) |
| `HMAC_SECRET`                | -         | Secret for HMAC request signing           |
| `ENCRYPTION_KEY`             | -         | 32-byte key for AES-256-GCM (base64)      |
| `DB_HOST`                    | localhost | Database host                             |
| `DB_PORT`                    | 3306      | Database port                             |
| `API_PORT`                   | 8081      | API server port                           |
| `LOG_LEVEL`                  | info      | Logging level: debug, info, warn, error   |


### config.yaml Reference

```yaml
server:
  listen: "0.0.0.0:8081"
  api_key: "your-api-key"
  read_timeout: 15s
  write_timeout: 60s
  idle_timeout: 120s

mysql:
  replication_user: "replication"
  management_user: "dba_admin"
  port: 3306
  connect_timeout: 5
  query_timeout: 30
  tls_enabled: false

inventory:
  path: "./config/inventory.yaml"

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

```bash
curl -X POST http://localhost:8081/api/v1/clusters/production/nodes/db-primary/query \
  -H "X-API-Key: your-api-key" \
  -H "X-Signature: HMAC-SHA256-signature" \
  -H "X-Timestamp: 2024-05-29T10:00:00Z" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "SHOW PROCESSLIST",
    "timeout": 30,
    "is_whitelist": true
  }'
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

All API requests require:

- `X-API-Key`: API key from config
- `X-Signature`: HMAC-SHA256 of request (for POST/PUT/DELETE)
- `X-Timestamp`: Request timestamp (ISO 8601)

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

```
POST /api/v1/clusters/{cluster}/nodes/{hostname}/query
Body: { query, timeout, is_whitelist }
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

dbctl uses **API Key + HMAC-SHA256** signing:

1. Client sends request with `X-API-Key` header
2. Client calculates HMAC-SHA256 of: `METHOD\nPATH\nBODY\nTIMESTAMP`
3. Server validates signature in constant time
4. Timestamp validated within 5-minute window (prevents replay)

### Authorization

Four roles with increasing permissions:

- **viewer**: Read-only access
- **operator**: Read + cluster operations (change-master, user creation)
- **dba**: All operations + query execution
- **admin**: Full access including configuration

Each user restricted to specific clusters.

### Query Safety

Two modes:

1. **Whitelist** (default): Admin-configured safe queries
2. **Freeform**: Allows SELECT/SHOW/EXPLAIN/DESCRIBE only, blocks DROP/TRUNCATE/DELETE/ALTER

All queries:

- Timeout enforced (30s default)
- Auto-LIMIT 1000 added
- Comment injection prevented
- Logged in audit trail

### Credential Handling

- **Never logged**: Query results excluded from logs
- **Zeroed after use**: Password arrays cleared in memory
- **No caching**: Fresh credentials for each operation
- **Multiple sources**: K8s Secrets, Vault, or environment variables

### Data Protection

- **Encryption**: AES-256-GCM for sensitive data
- **TLS**: HTTPS for all external communications
- **Audit**: 90-day retention of all operations

See [SECURITY.md](.claude/SECURITY.md) for detailed security documentation.

---

## Docker Deployment

### Using Docker Compose (Complete Stack)

```bash
docker-compose up -d
```

Includes:

- **nginx** (port 80/443): Reverse proxy
- **dbctld** (port 8081): API server (internal only)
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

```yaml
# docker-compose.env
DBCTL_REPLICATION_PASSWORD=replication_password
DBCTL_MANAGEMENT_PASSWORD=management_password
HMAC_SECRET=your-hmac-secret-here
ENCRYPTION_KEY=your-base64-encoded-32-byte-key
API_PORT=8081
LOG_LEVEL=info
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

See [TESTING.md](.claude/TESTING.md) for comprehensive testing guide.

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
# Verify API key
echo "DBCTL_API_KEY=correct-key-here"

# Check HMAC signature (if signing enabled)
# Ensure X-Timestamp is within 5 minutes
date -u +%Y-%m-%dT%H:%M:%SZ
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

- [Architecture Guide](.claude/ARCHITECTURE.md) - System design
- [Security Guide](.claude/SECURITY.md) - Security implementation
- [Testing Guide](.claude/TESTING.md) - Testing procedures
- [Implementation Summary](.claude/IMPLEMENTATION_SUMMARY.md) - Feature overview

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

### v0.2.0 (Current)

- ✨ React 18 UI with multi-cluster support
- ✨ Node management and binlog viewer
- ✨ Remote query execution with safety
- ✨ Comprehensive security layer
- ✨ Docker & docker-compose support

### v0.1.0

- 🎉 Initial release
- Basic cluster monitoring
- Replication management
- User management

---

**Last Updated**: May 29, 2024  
**Maintained by**: MySQL DBAs  
**Status**: Production Ready ✅