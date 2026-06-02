#!/bin/sh
# Wait for PostgreSQL to accept connections, then exec the given command.
set -e

HOST="${DBCTL_DB_HOST:-127.0.0.1}"
PORT="${DBCTL_DB_PORT:-5432}"
USER="${DBCTL_DB_USER:-dbctld}"
MAX=30
COUNT=0

echo "Waiting for PostgreSQL at $HOST:$PORT..."
until pg_isready -h "$HOST" -p "$PORT" -U "$USER" -q 2>/dev/null; do
    COUNT=$((COUNT + 1))
    if [ "$COUNT" -ge "$MAX" ]; then
        echo "ERROR: PostgreSQL not ready after ${MAX}s" >&2
        exit 1
    fi
    sleep 1
done
echo "PostgreSQL ready."

exec "$@"
