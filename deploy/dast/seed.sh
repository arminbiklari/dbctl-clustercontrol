#!/usr/bin/env sh
# Seed a throwaway dbctl omnibus for a full (active) DAST scan.
#
# Assumes the loadtest stack is already up (deploy/docker-compose.yml +
# docker-compose.loadtest.yml): the app container is named `dbctld` and the
# throwaway MariaDB is reachable on the compose network as `mysql-primary` /
# `mysql-replica` (root / $LT_MYSQL_ROOT_PASSWORD).
#
# What it does:
#   1. wait for /api/v1/health
#   2. read the bootstrap admin one-time password from the container logs
#   3. log in, complete the forced password change (clears must_change_password)
#   4. register a cluster pointing at the throwaway MariaDB + its store creds
#
# All progress goes to stderr. The LAST line on stdout is the admin password,
# so the caller can feed it to the scanner as DAST_AUTH_PASSWORD:
#   ADMIN_PASS="$(sh deploy/dast/seed.sh)"
set -eu

DBCTL_CONTAINER="${DBCTL_CONTAINER:-dbctld}"
ADMIN_USER="${ADMIN_USER:-admin}"
ADMIN_PASS="${ADMIN_PASS:-DastScan1-$(date +%s)}"   # >=12 chars, known to caller
CLUSTER="${CLUSTER:-loadtest}"
MYSQL_ROOT_PASS="${LT_MYSQL_ROOT_PASSWORD:-loadtest_root}"

log() { echo "==> $*" >&2; }

# api METHOD PATH [JSON_BODY] [BEARER] — curl runs inside the dbctld container
# (it ships curl for its healthcheck) and talks to nginx on localhost:8080.
api() {
  _m="$1"; _p="$2"; _b="${3:-}"; _t="${4:-}"
  set -- -s -X "$_m" "http://localhost:8080$_p" -H 'Content-Type: application/json'
  [ -n "$_t" ] && set -- "$@" -H "Authorization: Bearer $_t"
  [ -n "$_b" ] && set -- "$@" --data "$_b"
  docker exec -i "$DBCTL_CONTAINER" curl "$@"
}

# field NAME — extract a top-level JSON string value from stdin (console + JSON safe).
field() { sed -nE "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"([^\"]+)\".*/\1/p" | head -1; }

log "waiting for dbctld health"
i=0
until docker exec "$DBCTL_CONTAINER" curl -sf http://localhost:8080/api/v1/health >/dev/null 2>&1; do
  i=$((i + 1)); [ "$i" -gt 90 ] && { echo "dbctld did not become healthy" >&2; exit 1; }
  sleep 2
done

log "reading bootstrap admin one-time password from logs"
# The bootstrap line logs structured fields username=<u> password=<p> (console)
# or "username":"<u>","password":"<p>" (json). Take the password from the line
# that also carries the admin username.
LINE="$(docker logs "$DBCTL_CONTAINER" 2>&1 | grep -iE "username[\"=:].{0,4}${ADMIN_USER}" | grep -iE 'password' | tail -1)"
OTP="$(printf '%s\n' "$LINE" | sed -nE 's/.*"password":"([^"]+)".*/\1/p; s/.*password="?([^"[:space:]]+).*/\1/p' | head -1)"
[ -n "$OTP" ] || { echo "could not find bootstrap admin password in logs" >&2; exit 1; }

log "login as ${ADMIN_USER} with one-time password"
TOK="$(api POST /api/v1/auth/login "{\"username\":\"$ADMIN_USER\",\"password\":\"$OTP\"}" | field access_token)"
[ -n "$TOK" ] || { echo "initial login failed" >&2; exit 1; }

log "change admin password (clears must_change_password)"
api PUT /api/v1/auth/me/password \
  "{\"current_password\":\"$OTP\",\"new_password\":\"$ADMIN_PASS\"}" "$TOK" >/dev/null

log "re-login with the new password"
TOK="$(api POST /api/v1/auth/login "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" | field access_token)"
[ -n "$TOK" ] || { echo "re-login failed" >&2; exit 1; }

log "create cluster '${CLUSTER}'"
api POST /api/v1/clusters \
  "{\"name\":\"$CLUSTER\",\"instance_name\":\"$CLUSTER\",\"mysql_port\":3306,\"monitor_user\":\"root\",\"cred_backend\":\"store\"}" \
  "$TOK" >/dev/null

log "set store credentials (throwaway root)"
api PUT "/api/v1/clusters/$CLUSTER/credentials" \
  "{\"cred_backend\":\"store\",\"monitor_user\":\"root\",\"monitor_password\":\"$MYSQL_ROOT_PASS\"}" \
  "$TOK" >/dev/null

log "add nodes (mysql-primary, mysql-replica)"
api POST "/api/v1/clusters/$CLUSTER/nodes" \
  "{\"hostname\":\"mysql-primary\",\"host\":\"mysql-primary\",\"port\":3306}" "$TOK" >/dev/null
api POST "/api/v1/clusters/$CLUSTER/nodes" \
  "{\"hostname\":\"mysql-replica\",\"host\":\"mysql-replica\",\"port\":3306}" "$TOK" >/dev/null

log "seed complete — cluster='${CLUSTER}', user='${ADMIN_USER}'"
# Last stdout line: the admin password for the scanner.
printf '%s\n' "$ADMIN_PASS"
