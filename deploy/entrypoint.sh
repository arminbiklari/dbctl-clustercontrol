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
        echo "$DBCTL_ENCRYPTION_KEY" > "$KEYFILE"
        chmod 600 "$KEYFILE"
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
        echo "$DBCTL_SERVER_JWT_SECRET" > "$JWTFILE"
        chmod 600 "$JWTFILE"
    fi
    export DBCTL_SERVER_JWT_SECRET
fi

# Machine API key — printed to logs every boot (stateless; user reads via docker logs).
if [ -z "${DBCTL_SERVER_API_KEY:-}" ]; then
    DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
    export DBCTL_SERVER_API_KEY
fi
echo "==> Machine API key (X-API-Key header): ${DBCTL_SERVER_API_KEY}"

# DB password — auto-generate if not set, persist for PG user creation.
if [ -z "${DBCTL_DB_PASSWORD:-}" ]; then
    PWFILE="/var/lib/dbctl/dbctld_db_password"
    if [ -f "$PWFILE" ]; then
        DBCTL_DB_PASSWORD="$(cat "$PWFILE")"
    else
        DBCTL_DB_PASSWORD="$(openssl rand -base64 24)"
        echo "$DBCTL_DB_PASSWORD" > "$PWFILE"
        chmod 600 "$PWFILE"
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
export CONFIG_PATH=/etc/dbctl/config.yaml

# Log dirs: bind mounts reset ownership — fix before supervisor starts
mkdir -p /var/log/dbctl /var/log/nginx
chown dbctl:dbctl /var/log/dbctl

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

    # Enable TimescaleDB before first start.
    echo "shared_preload_libraries = 'timescaledb'" >> "${PGDATA}/postgresql.conf"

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
