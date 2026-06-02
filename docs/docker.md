# Docker Deployment Guide

Complete guide for deploying dbctl using Docker and Docker Compose.

## Table of Contents

- [Quick Start](#quick-start)
- [Docker Compose](#docker-compose)
- [Configuration](#configuration)
- [SSL/TLS Setup](#ssltls-setup)
- [Production Deployment](#production-deployment)
- [Monitoring](#monitoring)
- [Troubleshooting](#troubleshooting)

---

## Quick Start

### Automated Setup (Recommended)

```bash
# Make the quickstart script executable
chmod +x docker/scripts/quickstart.sh

# Run the interactive setup
./docker/scripts/quickstart.sh
```

The script will:
1. Check prerequisites (Docker, Docker Compose)
2. Create `.env` file from `.env.example`
3. Create necessary directories
4. Build Docker images
5. Start services
6. Display access information

### Manual Setup

```bash
# 1. Copy environment configuration
cp .env.example .env

# 2. Edit .env with your credentials
nano .env

# 3. Build images
docker-compose build

# 4. Start services
docker-compose up -d

# 5. Verify services are running
docker-compose ps
docker-compose logs
```

**Access the application:**
- **Web UI**: http://localhost
- **API**: http://localhost:8081/api/v1
- **Health**: http://localhost/health

---

## Docker Compose

### Development Environment (`docker-compose.yml`)

```bash
# Start services
docker-compose up -d

# View logs
docker-compose logs -f

# Stop services
docker-compose down

# Stop and remove volumes
docker-compose down -v
```

**Services included:**
- **nginx**: Reverse proxy (port 80)
- **dbctld**: API server (port 8081, internal)
- **mysql**: MySQL test database (port 3306, internal)

### Production Environment (`docker-compose.prod.yml`)

```bash
# Start production stack
docker-compose -f docker-compose.prod.yml up -d

# Services include additional:
# - certbot: Let's Encrypt certificate management
# - prometheus: Metrics collection
# - grafana: Monitoring dashboards
```

### Using Makefile

```bash
# Show all commands
make help

# Development
make dev              # Start dev environment
make dev-logs        # View logs
make dev-down        # Stop services

# Production
make prod             # Start production
make prod-logs       # View logs

# Utilities
make health          # Check service health
make ps              # List containers
make shell-api       # Shell into API container
make clean           # Clean up volumes
```

---

## Configuration

### Environment Variables (`.env`)

```bash
# MySQL Credentials
DBCTL_REPLICATION_PASSWORD=your-replication-password
DBCTL_MANAGEMENT_PASSWORD=your-management-password
MYSQL_ROOT_PASSWORD=your-root-password

# Security
HMAC_SECRET=generate-with-openssl-rand-base64-32
ENCRYPTION_KEY=generate-with-openssl-rand-base64-32

# Logging
LOG_LEVEL=info              # debug, info, warn, error
LOG_FORMAT=json             # json or text

# Server
API_PORT=8081
API_READ_TIMEOUT=15
API_WRITE_TIMEOUT=60

# Database
DB_HOST=mysql
DB_PORT=3306
DB_QUERY_TIMEOUT=30
DB_CONNECT_TIMEOUT=5
```

### Generate Secure Keys

```bash
# Generate HMAC secret
openssl rand -base64 32

# Generate encryption key (32 bytes)
openssl rand -base64 32

# Generate API key
openssl rand -hex 32
```

### Configuration File (`config/config.yaml`)

```yaml
server:
  listen: "0.0.0.0:8081"
  api_key: "your-api-key-from-env"
  read_timeout: 15s
  write_timeout: 60s
  idle_timeout: 120s

mysql:
  replication_user: "replication"
  management_user: "dba_admin"
  port: 3306
  connect_timeout: 5
  query_timeout: 30
  tls_enabled: false

inventory:
  path: "./config/inventory.yaml"

log:
  level: "info"
  format: "json"
  file: "/var/log/dbctl/dbctld.log"
```

### Inventory File (`config/inventory.yaml`)

```yaml
clusters:
  production:
    instance_name: "prod-cluster-01"
    replication_user: "replication"
    databases:
      - myapp
      - analytics
    nodes:
      - hostname: "db-primary"
        host: "192.168.1.10"
        port: 3306
      - hostname: "db-replica-01"
        host: "192.168.1.11"
        port: 3306
      - hostname: "db-replica-02"
        host: "192.168.1.12"
        port: 3306

  staging:
    instance_name: "stage-cluster-01"
    replication_user: "replication"
    databases:
      - myapp_stage
    nodes:
      - hostname: "db-stage-01"
        host: "192.168.2.10"
        port: 3306
```

---

## SSL/TLS Setup

### Self-Signed Certificate (Development)

```bash
# Generate self-signed certificate
openssl req -x509 -newkey rsa:4096 -keyout docker/nginx/ssl/key.pem \
  -out docker/nginx/ssl/cert.pem -days 365 -nodes \
  -subj "/C=US/ST=State/L=City/O=Org/CN=localhost"

# Update nginx configuration
# Uncomment HTTPS section in docker/nginx/conf.d/app.conf
```

### Let's Encrypt (Production)

```bash
# 1. Update .env with your domain
CERTBOT_DOMAIN=your-domain.com
CERTBOT_EMAIL=admin@your-domain.com
NGINX_HOST=your-domain.com

# 2. Run production setup
docker-compose -f docker-compose.prod.yml up -d

# 3. Certbot automatically handles renewal
```

**Nginx HTTPS Configuration** (`docker/nginx/conf.d/app.conf`):

```nginx
server {
    listen 443 ssl http2;
    server_name your-domain.com;

    ssl_certificate /etc/letsencrypt/live/your-domain.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/your-domain.com/privkey.pem;

    # Rest of configuration...
}

# Redirect HTTP to HTTPS
server {
    listen 80;
    server_name your-domain.com;
    return 301 https://$server_name$request_uri;
}
```

---

## Production Deployment

### Initial Setup

```bash
# 1. Copy production compose file
cp docker-compose.prod.yml docker-compose.yml

# 2. Configure environment
cp .env.example .env
nano .env  # Set your production values

# 3. Configure your clusters
nano config/config.yaml
nano config/inventory.yaml

# 4. Start services
docker-compose up -d

# 5. Verify health
make health
```

### Resource Limits

The production compose file includes resource limits:

```yaml
deploy:
  resources:
    limits:
      cpus: '2'       # CPU limit
      memory: 1G      # Memory limit
    reservations:
      cpus: '1'       # Reserved CPU
      memory: 512M    # Reserved memory
```

Adjust based on your infrastructure.

### Scaling

For high availability, scale the API service:

```bash
# Scale to 3 replicas
docker-compose -f docker-compose.prod.yml up -d --scale dbctld=3
```

Configure nginx to load balance:

```nginx
upstream dbctld {
    least_conn;
    server dbctld:8081;
    server dbctld_2:8081;
    server dbctld_3:8081;
    keepalive 32;
}
```

### Backup & Recovery

```bash
# Backup database
docker exec dbctl-mysql mysqldump -uroot -p --all-databases > backup.sql

# Restore database
docker exec -i dbctl-mysql mysql -uroot -p < backup.sql

# Backup volumes
docker run --rm -v dbctl_mysql-data:/data -v $(pwd):/backup \
  alpine tar czf /backup/mysql-backup.tar.gz -C /data .
```

### Log Rotation

Docker automatically rotates logs with json-file driver:

```yaml
logging:
  driver: "json-file"
  options:
    max-size: "10m"    # Max file size
    max-file: "5"      # Max files
```

---

## Monitoring

### Health Checks

```bash
# Check all services
make health

# Check specific service
docker-compose exec nginx wget --quiet --tries=1 --spider http://localhost/health

# View container status
docker-compose ps

# View resource usage
docker stats
```

### Logs

```bash
# View all logs
docker-compose logs

# Follow logs (real-time)
docker-compose logs -f

# View specific service
docker-compose logs -f dbctld

# View logs with timestamps
docker-compose logs --timestamps

# View last 100 lines
docker-compose logs --tail=100
```

### Prometheus & Grafana (Production)

```bash
# Access Grafana
open http://localhost:3000
# Default: admin / admin

# Access Prometheus
open http://localhost:9090

# Metrics scraped from:
# - Node exporter
# - MySQL exporter
# - Go runtime metrics
```

---

## Troubleshooting

### Services Won't Start

```bash
# Check logs
docker-compose logs

# Check docker daemon
docker info

# Check ports in use
lsof -i :80
lsof -i :8081
lsof -i :3306

# Reset everything
docker-compose down -v
docker system prune -a
docker-compose up -d
```

### Database Connection Issues

```bash
# Test MySQL connectivity
docker exec dbctl-api mysql -h mysql -u replication -p -e "SELECT 1"

# Check MySQL logs
docker-compose logs mysql

# Reset database
docker-compose down -v mysql
docker-compose up -d mysql

# Reinitialize database
docker exec dbctl-mysql mysql -uroot -p < docker/mysql/init.sql
```

### API Server Issues

```bash
# Check API logs
docker-compose logs -f dbctld

# Test health endpoint
curl http://localhost:8081/api/v1/health

# Restart API
docker-compose restart dbctld

# Check environment variables
docker-compose config | grep -A 20 dbctld
```

### Nginx Issues

```bash
# Test nginx configuration
docker-compose exec nginx nginx -t

# Reload nginx
docker-compose exec nginx nginx -s reload

# Check access logs
docker-compose logs nginx

# Check SSL certificates
docker-compose exec nginx openssl x509 -in /etc/nginx/ssl/cert.pem -text -noout
```

### Memory Issues

```bash
# Check container memory usage
docker stats

# Increase memory limit in docker-compose.yml
# Or use --memory flag:
docker run --memory=2g -d service-name

# Check host available memory
free -h
```

### Disk Space

```bash
# Check disk usage
df -h

# Docker disk usage
docker system df

# Clean up unused data
docker system prune -a

# Remove specific volumes
docker volume rm volume-name
```

---

## Advanced Configuration

### Custom Nginx Configuration

Add custom configuration to `docker/nginx/conf.d/`:

```bash
# Create custom config
cat > docker/nginx/conf.d/custom.conf <<EOF
upstream custom_backend {
    server backend:9000;
}

location /custom {
    proxy_pass http://custom_backend;
}
EOF
```

### Environment Secrets

For production, use Docker secrets:

```bash
# Create secrets
echo "secret-value" | docker secret create api_key -

# Reference in compose file
services:
  dbctld:
    secrets:
      - api_key
    environment:
      API_KEY_FILE: /run/secrets/api_key
```

### Network Policies

Create isolated networks:

```yaml
networks:
  frontend:
    driver: bridge
  backend:
    driver: bridge
    internal: true  # No external access

services:
  nginx:
    networks:
      - frontend
  dbctld:
    networks:
      - frontend
      - backend
```

### Container Restart Policies

```yaml
# Restart on failure
restart_policy:
  condition: on-failure
  delay: 5s
  max_attempts: 5
  window: 120s

# Always restart
restart: always

# No restart
restart: "no"

# Unless stopped
restart: unless-stopped
```

---

## CI/CD Integration

### GitHub Actions Example

```yaml
name: Docker Build & Push

on:
  push:
    branches: [main]

jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - uses: docker/setup-buildx-action@v1
      - uses: docker/build-push-action@v2
        with:
          push: true
          tags: registry.example.com/dbctl:latest
```

### GitLab CI Example

```yaml
build:
  stage: build
  script:
    - docker build -t $CI_REGISTRY_IMAGE:$CI_COMMIT_SHA .
    - docker push $CI_REGISTRY_IMAGE:$CI_COMMIT_SHA
  only:
    - main
```

---

## Performance Tuning

### Database Performance

```yaml
# In docker/mysql/my.cnf
innodb_buffer_pool_size=1G        # 75% of available RAM
innodb_log_file_size=256M
max_connections=500
```

### API Server Performance

```yaml
# Environment variables
GOMAXPROCS=4                      # CPU cores
API_TIMEOUT=60s
```

### Nginx Performance

```nginx
worker_connections 1024;
keepalive_timeout 65;
client_max_body_size 20M;
gzip_comp_level 6;
```

---

## Support & Resources

- **Documentation**: See [README.md](README.md)
- **Architecture**: See [.claude/ARCHITECTURE.md](.claude/ARCHITECTURE.md)
- **Security**: See [.claude/SECURITY.md](.claude/SECURITY.md)
- **Issues**: Create issue on GitHub

---

**Last Updated**: May 29, 2024  
**Status**: Production Ready ✅
