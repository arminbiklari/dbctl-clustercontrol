# Backend Restart Script

Quick script to compile and restart the dbctl backend with all required environment variables.

## Usage

```bash
# Simple usage - runs from project root
./restart-backend.sh

# Or from anywhere
/path/to/dbctl/restart-backend.sh
```

## What It Does

1. **Stops** any running dbctld process
2. **Builds** the backend binary (`go build`)
3. **Starts** dbctld with all required environment variables
4. **Waits** for the backend to be ready (health check)
5. **Shows** status and useful test commands

## Environment Variables

The script automatically sets these (you can override):

| Variable | Default | Purpose |
|----------|---------|---------|
| `DBCTL_REPLICATION_PASSWORD` | `demo_password` | MySQL replication user password |
| `DBCTL_MANAGEMENT_PASSWORD` | `demo_password` | MySQL management user password |
| `HMAC_SECRET` | `test-secret` | HMAC signing secret |
| `DBCTL_ENCRYPTION_KEY` | Preconfigured | AES-256-GCM encryption key for credentials |
| `DBCTL_DB_USER` | `postgres` | PostgreSQL user |
| `DBCTL_DB_PASSWORD` | `oapeu3Kagh5deib` | PostgreSQL password |
| `VAULT_TOKEN` | `test` | Vault authentication token |

### Override Environment Variables

```bash
# Override a specific variable
DBCTL_ENCRYPTION_KEY="your-key" ./restart-backend.sh

# Or export before running
export HMAC_SECRET="my-secret"
./restart-backend.sh
```

## Output

The script shows:
- ✓/✗ status of each step
- Binary size
- Backend process ID
- API endpoints for testing
- Example test commands

## Quick Test Commands

After the script runs successfully:

```bash
# Health check
curl -s http://localhost:8082/api/v1/health | jq .

# List clusters
curl -s -H 'X-API-Key: test-key' http://localhost:8082/api/v1/clusters | jq .

# Get slow queries (example)
curl -s -H 'X-API-Key: test-key' http://localhost:8082/api/v1/clusters/wallex_staging/nodes/vm-at1-mariadb85021/slow-queries | jq '.[0]'

# Stop backend manually
pkill -f 'dbctld --config'
```

## Common Workflow

When making backend changes:

```bash
# 1. Make your code changes
# 2. Run the restart script to compile and restart
./restart-backend.sh

# 3. Test in browser at http://localhost:5174
# 4. Check server logs if needed
# 5. Repeat steps 1-4
```

## Ports

- **Backend API**: `http://localhost:8082/api/v1`
- **Frontend dev**: `http://localhost:5174` (proxies to :8082)
- **PostgreSQL**: `127.0.0.1:5432`

## Troubleshooting

### Backend fails to start
- Check PostgreSQL is running: `docker ps | grep postgres`
- Verify environment variables are set correctly
- Check logs: `tail -f /tmp/dbctl.log`

### "Port already in use"
```bash
pkill -f 'dbctld --config'
./restart-backend.sh
```

### "PostgreSQL connection failed"
- Ensure Docker PostgreSQL container is running
- Verify DBCTL_DB_PASSWORD matches container password

### Frontend shows 404 errors
- Restart the script to ensure backend is ready
- Check frontend is proxying to `:8082` in vite.config.ts

## Script Location

```
dbctl/
├── restart-backend.sh  ← Run this to rebuild and restart
├── config.yaml
├── cmd/
├── internal/
└── frontend/
```
