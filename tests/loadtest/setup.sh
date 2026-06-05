#!/usr/bin/env bash
# Register the throwaway load-test MySQL cluster with dbctl via the API.
#
# Auth uses the static X-API-Key (admin). GET requests need no HMAC signing and
# writes only need signing when the request-signer middleware is configured (off
# by default), so the API key alone is sufficient here.
#
# Env:
#   DBCTL_API        base URL (default http://localhost:8081/api/v1)
#   DBCTL_API_KEY    X-API-Key value (required)            [= $DBCTL_SERVER_API_KEY]
#   LT_CLUSTER       cluster name (default loadtest)
set -euo pipefail

API="${DBCTL_API:-http://localhost:8081/api/v1}"
KEY="${DBCTL_API_KEY:-${DBCTL_SERVER_API_KEY:-}}"
CLUSTER="${LT_CLUSTER:-loadtest}"

if [[ -z "$KEY" ]]; then
  echo "ERROR: set DBCTL_API_KEY (or DBCTL_SERVER_API_KEY)" >&2
  exit 1
fi

req() {
  local method="$1" path="$2" body="${3:-}"
  curl -fsS -X "$method" "$API$path" \
    -H "X-API-Key: $KEY" \
    -H "Content-Type: application/json" \
    ${body:+-d "$body"}
}

echo "→ waiting for API health at $API/health"
for i in $(seq 1 30); do
  if curl -fsS "$API/health" >/dev/null 2>&1; then break; fi
  sleep 2
done

echo "→ creating cluster '$CLUSTER'"
req POST "/clusters" "$(cat <<JSON
{
  "name": "$CLUSTER",
  "instance_name": "loadtest-cluster",
  "mysql_port": 3306,
  "replication_user": "dbctl_repl",
  "management_user": "dbctl_mgmt",
  "cred_backend": "store"
}
JSON
)" || echo "  (cluster may already exist — continuing)"

echo "→ adding primary node"
req POST "/clusters/$CLUSTER/nodes" '{"hostname":"mysql-primary","host":"mysql-primary","port":3306}' \
  || echo "  (node may already exist)"

echo "→ adding replica node"
req POST "/clusters/$CLUSTER/nodes" '{"hostname":"mysql-replica","host":"mysql-replica","port":3306}' \
  || echo "  (node may already exist)"

echo "→ setting store credentials"
req PUT "/clusters/$CLUSTER/credentials" "$(cat <<'JSON'
{
  "cred_backend": "store",
  "replication_password": "dbctl_repl_pass",
  "management_password": "dbctl_mgmt_pass"
}
JSON
)"

echo
echo "✓ cluster '$CLUSTER' registered. Probes will begin collecting; live"
echo "  endpoints are usable immediately. Verify with:"
echo "    curl -s -H \"X-API-Key: \$DBCTL_API_KEY\" $API/clusters/$CLUSTER/status | jq ."
