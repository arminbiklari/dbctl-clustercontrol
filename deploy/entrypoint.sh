#!/bin/sh
set -e

# ── Sync passwords ──────────────────────────────────────────────────────────
# DBCTL_DB_PASSWORD controls both PostgreSQL and dbctld.
export POSTGRES_PASSWORD="${DBCTL_DB_PASSWORD:-${POSTGRES_PASSWORD:-changeme}}"
export POSTGRES_USER="${DBCTL_DB_USER:-dbctld}"
export POSTGRES_DB="${DBCTL_DB_NAME:-dbctld}"
export PGDATA="${PGDATA:-/var/lib/postgresql/data}"

# ── Initialise PostgreSQL data directory ───────────────────────────────────
if [ ! -s "${PGDATA}/PG_VERSION" ]; then
    echo "==> Initialising PostgreSQL data directory at ${PGDATA}..."
    install -d -o postgres -g postgres "${PGDATA}"
    su -s /bin/sh postgres -c \
        "initdb -D ${PGDATA} --encoding=UTF8 --locale=C --username=${POSTGRES_USER}"

    # Write pg_hba.conf to allow local connections without a password check.
    cat > "${PGDATA}/pg_hba.conf" <<EOF
local   all             all                                     trust
host    all             all             127.0.0.1/32            md5
host    all             all             ::1/128                 md5
EOF

    # Start Postgres briefly to create the database and set the password.
    su -s /bin/sh postgres -c "pg_ctl -D ${PGDATA} -w start"
    psql -U "${POSTGRES_USER}" -c \
        "ALTER USER ${POSTGRES_USER} WITH PASSWORD '${POSTGRES_PASSWORD}';" || true
    psql -U "${POSTGRES_USER}" -c \
        "CREATE DATABASE ${POSTGRES_DB};" 2>/dev/null || true
    su -s /bin/sh postgres -c "pg_ctl -D ${PGDATA} -w stop"
    echo "==> PostgreSQL initialised."
fi

# ── Start all services via supervisord ─────────────────────────────────────
echo "==> Starting dbctld-omnibus (PostgreSQL + nginx + dbctld)..."
exec /usr/bin/supervisord -c /etc/supervisord.conf
