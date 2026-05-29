# Multi-stage Dockerfile for dbctld
# Stage 1: Build frontend (Node.js)
FROM node:18-alpine AS frontend-builder

WORKDIR /app/frontend

# Copy package files
COPY frontend/package*.json ./

# Install dependencies
RUN npm ci --only=production

# Copy source code
COPY frontend .

# Build frontend
RUN npm run build

# Stage 2: Build backend (Go)
FROM golang:1.26-alpine AS backend-builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git make

# Copy go mod files
COPY go.mod go.sum ./

# Download dependencies
RUN go mod download

# Copy source code
COPY . .

# Copy compiled frontend from stage 1
COPY --from=frontend-builder /app/frontend/dist ./web/static

# Build backend binary
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o /app/dbctld \
    ./cmd/dbctld/main

# Stage 3: Runtime image
FROM alpine:latest

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata

# Create app user
RUN addgroup -g 1000 dbctl && \
    adduser -D -u 1000 -G dbctl dbctl

WORKDIR /app

# Copy binary from builder
COPY --from=backend-builder /app/dbctld /usr/local/bin/dbctld

# Copy example config
COPY config/config.example.yaml /etc/dbctl/config.yaml.example

# Create log directory
RUN mkdir -p /var/log/dbctl && \
    chown -R dbctl:dbctl /var/log/dbctl

# Expose API port
EXPOSE 8081

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD /usr/local/bin/dbctld --health-check || exit 1

# Set environment variables
ENV DBCTL_REPLICATION_PASSWORD="" \
    DBCTL_MANAGEMENT_PASSWORD="" \
    HMAC_SECRET="" \
    ENCRYPTION_KEY="" \
    CONFIG_PATH="/etc/dbctl/config.yaml" \
    LOG_LEVEL="info"

# Switch to non-root user
USER dbctl

# Default entrypoint
ENTRYPOINT ["dbctld", "--config"]
CMD ["/etc/dbctl/config.yaml"]
