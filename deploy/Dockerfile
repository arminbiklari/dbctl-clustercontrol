# All-in-one dbctld image — PostgreSQL + nginx + dbctld in a single container.
# Designed for quick single-host deployments (like GitLab's Omnibus package).
# For production scale-out use the multi-service docker-compose.yml at the repo root.
#
# Usage:
#   docker build -t dbctld-omnibus -f deploy/Dockerfile .
#   docker run -d \
#     -p 80:80 -p 8081:8081 \
#     -e DBCTL_DB_PASSWORD=changeme \
#     -e DBCTL_ENCRYPTION_KEY="$(openssl rand -base64 32)" \
#     -v dbctld-data:/var/lib/postgresql/data \
#     dbctld-omnibus

# ── Stage 1: Build React frontend ────────────────────────────────────────────
FROM node:20-alpine AS frontend-builder

WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend .
RUN npm run build

# ── Stage 2: Build Go binary ──────────────────────────────────────────────────
FROM golang:1.23-alpine AS backend-builder

WORKDIR /app
RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /app/frontend/dist ./web/static

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s -X main.version=${VERSION:-dev}" \
    -o /app/dbctld \
    ./cmd/dbctld

# ── Stage 3: All-in-one runtime ───────────────────────────────────────────────
# Base: PostgreSQL 16 official image (Debian-slim) for a stable, well-supported pg.
FROM postgres:16-alpine

LABEL org.opencontainers.image.title="dbctld-omnibus" \
      org.opencontainers.image.description="dbctld all-in-one: PostgreSQL + nginx + httpserver + scheduler + analyzer" \
      org.opencontainers.image.source="https://github.com/your-org/dbctl" \
      org.opencontainers.image.licenses="Apache-2.0"

# supervisord manages 5 processes:
#   postgres    → PostgreSQL config store
#   httpserver  → HTTP API + React UI (only HTTP-exposed component, port 8081)
#   scheduler   → background data collection (no HTTP)
#   analyzer    → performance recommendation engine (no HTTP)
#   nginx       → serves React GUI + proxies /api to httpserver (port 80)
RUN apk add --no-cache nginx supervisor ca-certificates tzdata wget curl && \
    mkdir -p /run/nginx /etc/supervisor.d /var/log/supervisor \
             /etc/dbctl /var/log/dbctl /var/log/nginx && \
    mkdir -p /data/dbctl/tls && chmod 700 /data/dbctl/tls

# Copy compiled binary.
COPY --from=backend-builder /app/dbctld /usr/local/bin/dbctld

# Copy config templates.
COPY config/config.example.yaml /etc/dbctl/config.yaml.example
COPY deploy/config.yaml         /etc/dbctl/config.yaml
COPY deploy/nginx.conf          /etc/nginx/nginx.conf
COPY deploy/supervisord.conf    /etc/supervisord.conf
COPY deploy/entrypoint.sh       /entrypoint.sh
COPY deploy/wait-for-pg.sh      /usr/local/bin/wait-for-pg.sh
RUN chmod +x /entrypoint.sh /usr/local/bin/wait-for-pg.sh

# ── PostgreSQL settings ───────────────────────────────────────────────────────
ENV POSTGRES_DB=dbctld \
    POSTGRES_USER=dbctld \
    POSTGRES_PASSWORD=changeme \
    PGDATA=/var/lib/postgresql/data

# ── dbctld settings ───────────────────────────────────────────────────────────
ENV DBCTL_DB_HOST=127.0.0.1 \
    DBCTL_DB_PORT=5432 \
    DBCTL_DB_NAME=dbctld \
    DBCTL_DB_USER=dbctld \
    DBCTL_DB_PASSWORD=changeme \
    DBCTL_ENCRYPTION_KEY="" \
    # REQUIRED at runtime — no default intentionally.
    # Pass: -e DBCTL_SERVER_API_KEY="$(openssl rand -base64 32)"
    DBCTL_SERVER_API_KEY="" \
    # TLS auto-cert dir: self-signed cert is stored here when tls_enabled=true
    # and no cert/key paths are configured. Mount a volume to persist across restarts.
    DBCTL_SERVER_TLS_AUTO_CERT_DIR=/data/dbctl/tls \
    CONFIG_PATH=/etc/dbctl/config.yaml \
    LOG_LEVEL=info \
    LOG_FORMAT=json

VOLUME ["/var/lib/postgresql/data", "/var/log/dbctl", "/var/log/nginx", "/data/dbctl/tls"]

EXPOSE 80 8081 5432

HEALTHCHECK --interval=30s --timeout=10s --start-period=30s --retries=5 \
    CMD wget -qO- http://localhost:8081/api/v1/health || exit 1

ENTRYPOINT ["/entrypoint.sh"]
