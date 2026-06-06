# Multi-stage build: frontend → backend → minimal runtime image
# See deploy/Dockerfile for the all-in-one image (PostgreSQL + nginx bundled).

# ── Stage 1: Build React frontend ────────────────────────────────────────────
FROM node:20-alpine AS frontend-builder

WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend .
RUN npm run build

# ── Stage 2: Build Go binary ──────────────────────────────────────────────────
FROM golang:1.26-alpine AS backend-builder

WORKDIR /app
RUN apk add --no-cache git

# Use internal Go module proxy; fall back to direct if not found.
ENV GOPROXY=https://artifact.ecoex.ir/repository/phinix-go-proxy/,direct \
    GONOSUMDB=* \
    GOFLAGS=-mod=mod

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /app/frontend/dist ./web/static

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s -X main.version=${VERSION:-dev}" \
    -o /app/dbctld \
    ./cmd/dbctld

# ── Stage 3: Minimal runtime image ───────────────────────────────────────────
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -g 1000 dbctl && \
    adduser -D -u 1000 -G dbctl dbctl && \
    mkdir -p /etc/dbctl /var/log/dbctl && \
    chown dbctl:dbctl /var/log/dbctl

COPY --from=backend-builder /app/dbctld /usr/local/bin/dbctld
COPY config/config.example.yaml /etc/dbctl/config.yaml.example

EXPOSE 8081

HEALTHCHECK --interval=30s --timeout=10s --start-period=15s --retries=3 \
    CMD wget -qO- http://localhost:8081/api/v1/health || exit 1

ENV CONFIG_PATH="/etc/dbctl/config.yaml" \
    LOG_LEVEL="info" \
    LOG_FORMAT="json"

USER dbctl

# Default: run all components in one process (httpserver + scheduler + analyzer).
# Override CMD to run a single component:
#   docker run ... dbctld httpserver --config /etc/dbctl/config.yaml
#   docker run ... dbctld scheduler  --config /etc/dbctl/config.yaml
#   docker run ... dbctld analyzer   --config /etc/dbctl/config.yaml
ENTRYPOINT ["dbctld"]
CMD ["serve", "--config", "/etc/dbctl/config.yaml"]
