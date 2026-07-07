# All-in-one dbctld image — PostgreSQL 17 + TimescaleDB 2 + nginx + dbctld.
# Designed for single-host deployments (GitLab Omnibus style).
# Zero required env vars — secrets are auto-generated on first boot and
# persisted in the /data volume.
#
# Build:
#   docker build -t dbctld-omnibus -f deploy/Dockerfile .
#
# Run:
#   docker run -d -p 8080:8080 -v dbctld-data:/var/lib/dbctl dbctld-omnibus
#   docker logs dbctld 2>&1 | grep "INITIAL ADMIN"   # get first-boot password

# ── Stage 1: Build React frontend ─────────────────────────────────────────────
FROM registry.ecoex.ir/docker-hub-proxy/node:20 AS frontend-builder

WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci --registry https://artifact.ecoex.ir/repository/phinix-npm-proxy/
COPY frontend .
RUN npm run build

# ── Stage 2: Build Go binary ───────────────────────────────────────────────────
FROM registry.ecoex.ir/docker-hub-proxy/golang:1.26.4 AS backend-builder

WORKDIR /app

# Use internal Go module proxy; fall back to direct if not found.
ENV GOPROXY=https://artifact.ecoex.ir/repository/phinix-go-proxy/,direct \
    GOSUMDB=off \
    GOPRIVATE=gitlab.ecoex.ir/* \
    GOFLAGS=-mod=mod

COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/frontend/dist ./web/static

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s -X main.version=${VERSION}" \
    -o /app/dbctld \
    ./cmd/dbctld

# ── Stage 3: Debian runtime with PostgreSQL 16 + TimescaleDB 2 + nginx ────────
FROM registry.ecoex.ir/docker-hub-proxy/debian:bookworm-slim

LABEL org.opencontainers.image.title="dbctld-omnibus" \
      org.opencontainers.image.description="dbctld: PostgreSQL 17 + TimescaleDB 2 + nginx — single container" \
      org.opencontainers.image.licenses="Apache-2.0"

# Point base Debian repos at the internal Nexus apt proxy.
# PGDG and TimescaleDB keep their own external repo entries added below.
# RUN rm -f /etc/apt/sources.list.d/debian.sources && \
#     printf 'deb https://artifact.ecoex.ir/repository/apt-proxy-bookworm/ bookworm main\n\
# deb https://artifact.ecoex.ir/repository/apt-proxy-bookworm/ bookworm-updates main\n\
# deb https://artifact.ecoex.ir/repository/apt-proxy-bookworm/ bookworm-security main\n' \
#     > /etc/apt/sources.list && \
#     printf 'Acquire::https::Verify-Peer "false";\nAcquire::https::Verify-Host "false";\n' \
#     > /etc/apt/apt.conf.d/99nexus-noverify
RUN printf 'Acquire::https::Verify-Peer "false";\nAcquire::https::Verify-Host "false";\n' > /etc/apt/apt.conf.d/99nexus-noverify && \
    sed -i 's|http://deb.debian.org|https://deb.debian.org|g' /etc/apt/sources.list /etc/apt/sources.list.d/debian.sources 2>/dev/null || true

# Each install step is its own RUN layer so a build failure pins the exact step.

# Step A: base tools (gnupg/curl/ca-certificates needed for the repo setup below).
RUN apt-get update && apt-get install -y --no-install-recommends \
        gnupg curl ca-certificates lsb-release gosu openssl tzdata

# Step B: PGDG apt repository — curl -k: egress MITMs TLS with an internal CA not
# in the default bundle; key is GPG material, package integrity still verified.
RUN curl -fsSLk https://www.postgresql.org/media/keys/ACCC4CF8.asc \
        | gpg --dearmor -o /usr/share/keyrings/postgresql.gpg && \
    echo "deb [signed-by=/usr/share/keyrings/postgresql.gpg] \
        https://apt.postgresql.org/pub/repos/apt bookworm-pgdg main" \
        > /etc/apt/sources.list.d/pgdg.list

# Step C: TimescaleDB apt repository.
RUN curl -fsSLk https://packagecloud.io/timescale/timescaledb/gpgkey \
        | gpg --dearmor -o /usr/share/keyrings/timescaledb.gpg && \
    echo "deb [signed-by=/usr/share/keyrings/timescaledb.gpg] \
        https://packagecloud.io/timescale/timescaledb/debian/ bookworm main" \
        > /etc/apt/sources.list.d/timescaledb.list

# Step D: PostgreSQL 17 + TimescaleDB 2 + nginx + supervisor.
RUN apt-get update && apt-get install -y --no-install-recommends \
        postgresql-17 \
        timescaledb-2-postgresql-17 \
        nginx \
        supervisor && \
    apt-get clean && rm -rf /var/lib/apt/lists/*

# Step E: unprivileged user + runtime directories.
RUN adduser --system --no-create-home --uid 1000 --group dbctl && \
    mkdir -p \
        /run/supervisor \
        /var/log/supervisor \
        /var/log/dbctl \
        /var/log/nginx \
        /etc/dbctl \
        /var/lib/dbctl && \
    chmod 700 /var/lib/dbctl && \
    chown dbctl:dbctl /var/log/dbctl

# ── Postgres user owns the data directory ─────────────────────────────────────
RUN chown postgres:postgres /var/lib/dbctl

# ── Copy binary and config files ──────────────────────────────────────────────
COPY --from=backend-builder /app/dbctld         /usr/local/bin/dbctld
# Baked config defaults live OUTSIDE /etc/dbctl so the host bind mount of
# /etc/dbctl cannot hide them. entrypoint.sh seeds /etc/dbctl/config.yaml from
# config.default.yaml on first boot.
COPY config/config.example.yaml                 /opt/dbctl/config.yaml.example
COPY deploy/config.yaml                         /opt/dbctl/config.default.yaml
COPY deploy/nginx.conf                          /etc/nginx/nginx.conf
COPY deploy/supervisord.conf                    /etc/supervisor/supervisord.conf
COPY deploy/entrypoint.sh                       /entrypoint.sh
RUN chmod +x /entrypoint.sh

# ── Environment defaults (non-secret only) ─────────────────────────────────────
# Secrets are intentionally NOT declared here — declaring them (even empty) bakes
# them into image metadata and trips BuildKit's SecretsUsedInArgOrEnv check.
# entrypoint.sh auto-generates each secret on first boot and exports it into the
# environment before exec'ing supervisord, which reads them via %(ENV_X)s.
# PGDATA under /data so a single volume mount covers both PG data and secrets.
ENV PGDATA=/var/lib/dbctl/postgres \
    DBCTL_DB_HOST=127.0.0.1 \
    DBCTL_DB_PORT=5432 \
    DBCTL_DB_NAME=dbctld \
    DBCTL_DB_USER=postgres \
    CONFIG_PATH=/etc/dbctl/config.yaml \
    DBCTL_SERVER_TLS_AUTO_CERT_DIR=/var/lib/dbctl/tls \
    DBCTL_SERVER_TLS_ENABLED=true \
    LOG_LEVEL=info \
    LOG_FORMAT=json \
    TZ=UTC

# Single volume covers PG data + auto-generated secrets + config
VOLUME ["/var/lib/dbctl"]

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=5 \
    CMD curl -sf http://localhost:8080/api/v1/health | grep -q ok || exit 1

ENTRYPOINT ["/entrypoint.sh"]
