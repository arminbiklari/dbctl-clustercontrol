#!/bin/bash
# Omnibus container entrypoint.
# Runs once before supervisord takes over:
#   1. Auto-generate secrets (encryption key, API key) — persisted in /var/lib/dbctl.
#   2. Seed config to /etc/dbctl/config.yaml on first boot.
#   3. Bootstrap PostgreSQL + TimescaleDB on first boot.
#   4. Exec supervisord.

set -euo pipefail

PG_BIN=/usr/lib/postgresql/17/bin
PGDATA="${PGDATA:-/var/lib/dbctl/postgres}"
DB_NAME="${DBCTL_DB_NAME:-dbctld}"
DB_USER="${DBCTL_DB_USER:-postgres}"

# ── 1. Auto-generate secrets persisted across restarts ────────────────────────

# Encryption key — stored in /var/lib/dbctl/dbctld.key so credentials encrypted with it
# remain readable after container restarts.
if [ -z "${DBCTL_ENCRYPTION_KEY:-}" ]; then
    KEYFILE="/var/lib/dbctl/dbctld.key"
    if [ -f "$KEYFILE" ]; then
        DBCTL_ENCRYPTION_KEY="$(cat "$KEYFILE")"
    else
        DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)"
        (umask 0077; echo "$DBCTL_ENCRYPTION_KEY" > "$KEYFILE")
        echo "==> Generated new encryption key → ${KEYFILE}"
    fi
    export DBCTL_ENCRYPTION_KEY
fi

# JWT secret — persisted so user sessions survive restarts.
if [ -z "${DBCTL_SERVER_JWT_SECRET:-}" ]; then
    JWTFILE="/var/lib/dbctl/dbctld_jwt_secret"
    if [ -f "$JWTFILE" ]; then
        DBCTL_SERVER_JWT_SECRET="$(cat "$JWTFILE")"
    else
        DBCTL_SERVER_JWT_SECRET="$(openssl rand -base64 48)"
        (umask 0077; echo "$DBCTL_SERVER_JWT_SECRET" > "$JWTFILE")
    fi
    export DBCTL_SERVER_JWT_SECRET
fi

# Machine API key — persisted in /var/lib/dbctl/dbctld_api_key so it stays stable
# across restarts (automation clients keep working) and its value is never echoed
# to the logs. The value is printed once, only on first generation.
if [ -z "${DBCTL_SERVER_API_KEY:-}" ]; then
    APIFILE="/var/lib/dbctl/dbctld_api_key"
    if [ -f "$APIFILE" ]; then
        DBCTL_SERVER_API_KEY="$(cat "$APIFILE")"
    else
        DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
        (umask 0077; echo "$DBCTL_SERVER_API_KEY" > "$APIFILE")
        echo "==> Generated machine API key → ${APIFILE} (read it there; not printed again)"
    fi
    export DBCTL_SERVER_API_KEY
fi

# DB password — auto-generate if not set, persist for PG user creation.
if [ -z "${DBCTL_DB_PASSWORD:-}" ]; then
    PWFILE="/var/lib/dbctl/dbctld_db_password"
    if [ -f "$PWFILE" ]; then
        DBCTL_DB_PASSWORD="$(cat "$PWFILE")"
    else
        DBCTL_DB_PASSWORD="$(openssl rand -base64 24)"
        (umask 0077; echo "$DBCTL_DB_PASSWORD" > "$PWFILE")
        echo "==> Generated PostgreSQL password → ${PWFILE}"
    fi
    export DBCTL_DB_PASSWORD
fi

# ── 2. Config: seed to editable /etc/dbctl on first boot ─────────────────────
# /etc/dbctl is bind-mounted to the host so operators can edit config.yaml
# directly and restart. Baked default lives at /opt/dbctl/config.default.yaml.
mkdir -p /etc/dbctl
if [ ! -f /etc/dbctl/config.yaml ]; then
    cp /opt/dbctl/config.default.yaml /etc/dbctl/config.yaml
    echo "==> Config seeded to /etc/dbctl/config.yaml — edit on host and restart to apply changes"
fi
# The config may hold direct secret values (database.password, encryption_key, etc.),
# so restrict it to the reader. dbctl runs httpserver/scheduler/analyzer.
chown dbctl:dbctl /etc/dbctl/config.yaml 2>/dev/null || true
chmod 600 /etc/dbctl/config.yaml
export CONFIG_PATH=/etc/dbctl/config.yaml

# Log dirs: bind mounts reset ownership — fix before supervisor starts
mkdir -p /var/log/dbctl /var/log/nginx
chown dbctl:dbctl /var/log/dbctl

# TLS cert dir: httpserver runs as the unprivileged dbctl user and auto-generates
# its self-signed cert here on first boot (DBCTL_SERVER_TLS_AUTO_CERT_DIR). It must
# own the dir to write the cert. /var/lib/dbctl itself is 0700 postgres:postgres,
# which blocks dbctl entirely — widen it to 0711 (traverse-only, no listing) so
# dbctl can reach its own subdir. postgres/ stays 0700 and the secret files stay
# 0600, so nothing sensitive becomes readable.
mkdir -p /var/lib/dbctl/tls
chown dbctl:dbctl /var/lib/dbctl/tls
chmod 700 /var/lib/dbctl/tls
chmod 711 /var/lib/dbctl

# ── 3. Bootstrap PostgreSQL + TimescaleDB on first boot ───────────────────────

# Create PGDATA only on first boot — never reset permissions once initdb has set them to 0700.
if [ ! -d "$PGDATA" ]; then
    mkdir -p "$PGDATA"
    chown postgres:postgres "$PGDATA"
    chmod 700 "$PGDATA"
fi

if [ ! -f "${PGDATA}/PG_VERSION" ]; then
    echo "==> Initialising PostgreSQL data directory at ${PGDATA}..."

    gosu postgres "$PG_BIN/initdb" \
        -D "$PGDATA" \
        --encoding=UTF8 \
        --locale=C \
        --username="$DB_USER"

    # Enable TimescaleDB before first start, and size connections + background
    # workers for the multi-process omnibus. The four dbctld pools (httpserver,
    # scheduler, analyzer, CLI) can each open up to ~25 connections, so the default
    # max_connections=100 is too tight; 200 leaves headroom plus superuser/admin
    # slots. timescaledb.max_background_workers must cover compression + retention +
    # continuous-aggregate refresh jobs across all hypertables. These are applied
    # only on first init; on an existing data dir edit postgresql.conf and restart.
    cat >> "${PGDATA}/postgresql.conf" <<EOF
shared_preload_libraries = 'timescaledb'
max_connections = 200
timescaledb.max_background_workers = 16
EOF

    # Allow local connections without password during init, then switch to md5.
    cat > "${PGDATA}/pg_hba.conf" <<EOF
local   all             all                                     trust
host    all             all             127.0.0.1/32            md5
host    all             all             ::1/128                 md5
EOF

    echo "==> Starting PostgreSQL briefly for first-time setup..."
    gosu postgres "$PG_BIN/pg_ctl" -D "$PGDATA" -w start

    # Create database + extension.
    gosu postgres psql -v ON_ERROR_STOP=1 <<-EOSQL
        ALTER USER ${DB_USER} WITH PASSWORD '${DBCTL_DB_PASSWORD}';
        CREATE DATABASE ${DB_NAME} OWNER ${DB_USER};
        \connect ${DB_NAME}
        CREATE EXTENSION IF NOT EXISTS timescaledb CASCADE;
EOSQL

    # Switch to md5 auth now that the user has a password.
    cat > "${PGDATA}/pg_hba.conf" <<EOF
local   all             all                                     md5
host    all             all             127.0.0.1/32            md5
host    all             all             ::1/128                 md5
EOF

    gosu postgres "$PG_BIN/pg_ctl" -D "$PGDATA" -w stop
    echo "==> PostgreSQL + TimescaleDB initialised."
else
    echo "==> PostgreSQL data directory exists — skipping init."
fi

# ── 4. Hand off to supervisord ─────────────────────────────────────────────────
echo "==> Starting dbctld-omnibus (PostgreSQL + nginx + httpserver + scheduler + analyzer)..."
exec /usr/bin/supervisord -c /etc/supervisor/supervisord.conf
