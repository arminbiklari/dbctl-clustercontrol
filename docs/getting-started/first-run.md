# First Run Verification

After starting dbctld, run these checks in order to verify all components are healthy.

---

## 1. Health Check

```bash
curl -s http://localhost:8081/api/v1/health
# Expected: {"status":"ok"}
```

If the UI is behind nginx:
```bash
curl -s http://localhost/api/v1/health
```

---

## 2. Initial Admin Password

On first startup with an empty user table, dbctld bootstraps an admin account and logs the password:

```bash
# Docker
docker logs dbctld 2>&1 | grep "INITIAL ADMIN"
# Output: INITIAL ADMIN PASSWORD for 'admin': <generated-password>

# Binary
grep "INITIAL ADMIN" /var/log/dbctld.log
```

The `must_change_password` flag is set — you will be prompted to change it on first login.

---

## 3. Login

```bash
TOKEN=$(curl -s -X POST http://localhost:8081/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"<initial-password>"}' \
  | jq -r '.access_token')

echo "Token: $TOKEN"
```

Verify identity:
```bash
curl -s http://localhost:8081/api/v1/auth/me \
  -H "Authorization: Bearer $TOKEN" | jq .
# Expected: {"username":"admin","role":"admin","clusters":["*"]}
```

---

## 4. Verify PostgreSQL Store

```bash
curl -s http://localhost:8081/api/v1/admin/status \
  -H "Authorization: Bearer $TOKEN" | jq .
```

Look for:
- `"database": "connected"` — PostgreSQL reachable
- `"migrations": "current"` — schema at latest version
- `"version"` — binary version string

---

## 5. Add Your First Cluster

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

---

## 6. Add Nodes

```bash
CLUSTER="production"

# Add primary
curl -s -X POST http://localhost:8081/api/v1/clusters/$CLUSTER/nodes \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"hostname":"db-primary.example.com","host":"192.168.1.10","port":3306}' | jq .

# Add replica
curl -s -X POST http://localhost:8081/api/v1/clusters/$CLUSTER/nodes \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"hostname":"db-replica-01.example.com","host":"192.168.1.11","port":3306}' | jq .
```

---

## 7. Set Credentials

```bash
curl -s -X PUT http://localhost:8081/api/v1/clusters/production/credentials \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "replication_password": "your-replication-password",
    "management_password": "your-management-password"
  }' | jq .
```

---

## 8. Test Connectivity

```bash
curl -s http://localhost:8081/api/v1/clusters/production/credentials/test \
  -H "Authorization: Bearer $TOKEN" | jq .
# Expected: all nodes show "connected": true
```

---

## 9. Verify Cluster Status

```bash
curl -s http://localhost:8081/api/v1/clusters/production/status \
  -H "Authorization: Bearer $TOKEN" | jq .
```

Look for:
- Each node `"reachable": true`
- Primary node `"role": "master"`
- Replica nodes `"role": "slave"` with `"replication_running": true`

---

## 10. Verify Scheduler

The scheduler collects its first snapshot within 30 seconds of startup:

```bash
# Check scheduled tasks are registered
curl -s http://localhost:8081/api/v1/jobs/scheduled/tasks \
  -H "Authorization: Bearer $TOKEN" | jq '.[].key'
```

Expected tasks: `cluster_poll`, `innodb_health`, `lock_monitor`, `replication_lag`, `slow_query`, `long_running_queries`, `table_stat`, `index_usage`, `query_analytics`, `pmm_collector`, `cleanup_tasks`, `monthly_report`

Check recent run history:
```bash
curl -s "http://localhost:8081/api/v1/jobs/scheduled/tasks/cluster_poll/runs" \
  -H "Authorization: Bearer $TOKEN" | jq '.[0]'
# Should show status: "done" and rows_collected > 0
```

---

## 11. Verify Analyzer

Analyzer first run takes up to 5 minutes (default interval):

```bash
curl -s http://localhost:8081/api/v1/clusters/production/nodes/db-primary.example.com/advisor \
  -H "Authorization: Bearer $TOKEN" | jq '.recommendations | length'
# Returns 0 if node is healthy, or list of findings
```

---

## 12. Open the Web UI

Navigate to `http://localhost` (Docker) or `http://localhost:8081` (binary).

Verify:
- Login page loads without console errors
- Dashboard shows cluster with green status indicators
- Replication panel shows primary + replica relationships
- Scheduler task panel shows recent run times

---

## Troubleshooting

### `connection refused` on health check
- Check `server.listen` binding and port
- Verify the process started: `ps aux | grep dbctld`

### `waiting for schema migrations` in scheduler log
- httpserver must start and complete migrations before scheduler is ready
- With `dbctld serve`, this is automatic
- Standalone: start httpserver first, wait for `httpserver: listening on` log line

### `credential error` when testing connectivity
- Verify `DBCTL_ENCRYPTION_KEY` is set and matches the key used when storing credentials
- Re-run `PUT /clusters/{name}/credentials` if the key changed

### Nodes show `reachable: false`
- Check MySQL is accessible from the dbctld host: `mysql -h <node-ip> -u replication -p`
- Check firewall rules on port 3306
- Verify `mysql.connect_timeout` is sufficient for your network latency
