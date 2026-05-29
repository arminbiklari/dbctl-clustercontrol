.PHONY: help build up down logs clean test dev prod rebuild restart health

help:
	@echo "dbctl Docker Commands"
	@echo "===================="
	@echo ""
	@echo "Development:"
	@echo "  make dev              - Start development environment"
	@echo "  make dev-logs         - View development logs"
	@echo "  make dev-down         - Stop development environment"
	@echo ""
	@echo "Production:"
	@echo "  make prod             - Start production environment"
	@echo "  make prod-logs        - View production logs"
	@echo "  make prod-down        - Stop production environment"
	@echo ""
	@echo "Build & Deploy:"
	@echo "  make build            - Build Docker images"
	@echo "  make rebuild          - Rebuild all images (no cache)"
	@echo "  make up               - Start all services (dev)"
	@echo "  make down             - Stop all services"
	@echo "  make restart          - Restart all services"
	@echo ""
	@echo "Testing & Monitoring:"
	@echo "  make test             - Run tests"
	@echo "  make health           - Check service health"
	@echo "  make logs             - Show service logs"
	@echo ""
	@echo "Utilities:"
	@echo "  make clean            - Clean up volumes and data"
	@echo "  make ps               - List running containers"
	@echo "  make shell-api        - Shell into API container"
	@echo "  make shell-mysql      - Shell into MySQL container"
	@echo "  make shell-nginx      - Shell into Nginx container"

# Development targets
dev: .env
	docker-compose up -d
	@echo "✓ Development environment started"
	@echo "Access UI at: http://localhost"
	@echo "API at: http://localhost:8081"

dev-logs:
	docker-compose logs -f

dev-down:
	docker-compose down

# Production targets
prod: .env
	docker-compose -f docker-compose.prod.yml up -d
	@echo "✓ Production environment started"
	@echo "Access UI at: https://$(DOMAIN)"

prod-logs:
	docker-compose -f docker-compose.prod.yml logs -f

prod-down:
	docker-compose -f docker-compose.prod.yml down

# Build targets
build:
	docker-compose build

rebuild:
	docker-compose build --no-cache

up: build dev

down: dev-down

restart: down up

# Health checks
health:
	@echo "Checking service health..."
	@docker-compose ps
	@echo ""
	@echo "Nginx:"
	@docker exec dbctl-nginx wget --quiet --tries=1 --spider http://localhost/health && echo "✓ Healthy" || echo "✗ Unhealthy"
	@echo "API:"
	@docker exec dbctl-api wget --quiet --tries=1 --spider http://localhost:8081/api/v1/health && echo "✓ Healthy" || echo "✗ Unhealthy"
	@echo "MySQL:"
	@docker exec dbctl-mysql mysqladmin ping -h localhost && echo "✓ Healthy" || echo "✗ Unhealthy"

# Testing
test:
	go test -v ./...

test-frontend:
	cd frontend && npm test

test-coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

# Cleanup
clean:
	@echo "Cleaning up..."
	docker-compose down -v
	rm -rf data/*
	@echo "✓ Cleanup complete"

clean-prod:
	docker-compose -f docker-compose.prod.yml down -v

# Utilities
ps:
	docker-compose ps

logs:
	docker-compose logs -f --all

shell-api:
	docker exec -it dbctl-api sh

shell-mysql:
	docker exec -it dbctl-mysql mysql -uroot -p

shell-nginx:
	docker exec -it dbctl-nginx sh

# Configuration
.env:
	@echo "Creating .env from .env.example..."
	@cp .env.example .env
	@echo "✓ .env created. Please edit it with your configuration."
	@echo "  Edit: .env"

# Check prerequisites
check-docker:
	@command -v docker >/dev/null 2>&1 || { echo "Docker is required but not installed."; exit 1; }
	@command -v docker-compose >/dev/null 2>&1 || { echo "Docker Compose is required but not installed."; exit 1; }
	@echo "✓ Docker and Docker Compose are installed"

check-go:
	@command -v go >/dev/null 2>&1 || { echo "Go is required but not installed."; exit 1; }
	@echo "✓ Go is installed"

check-node:
	@command -v node >/dev/null 2>&1 || { echo "Node.js is required but not installed."; exit 1; }
	@echo "✓ Node.js is installed"

# Build locally (without Docker)
build-go:
	go build -o dbctld ./cmd/dbctld/main

build-frontend:
	cd frontend && npm install && npm run build

build-local: build-go build-frontend
	@echo "✓ Built locally"

# Run locally (without Docker)
run-local:
	./dbctld --config config.yaml

run-frontend:
	cd frontend && npm run dev

# CI/CD helpers
validate-compose:
	docker-compose config > /dev/null && echo "✓ docker-compose.yml is valid"

lint-frontend:
	cd frontend && npm run lint

lint-backend:
	golint ./...

fmt-backend:
	go fmt ./...

type-check-frontend:
	cd frontend && npm run type-check

# Database operations
db-backup:
	@mkdir -p ./backups
	docker exec dbctl-mysql mysqldump -uroot -p --all-databases > ./backups/backup-$(shell date +%Y%m%d-%H%M%S).sql
	@echo "✓ Database backed up"

db-restore:
	@read -p "Enter backup file path: " BACKUP_FILE; \
	docker exec -i dbctl-mysql mysql -uroot -p < $$BACKUP_FILE
	@echo "✓ Database restored"

db-shell:
	docker exec -it dbctl-mysql mysql -uroot -p

# Monitoring
monitor:
	@echo "Starting monitoring dashboard..."
	@echo "Prometheus: http://localhost:9090"
	@echo "Grafana: http://localhost:3000"

# Size reporting
sizes:
	@echo "Docker image sizes:"
	docker images | grep dbctl
	@echo ""
	@echo "Container sizes:"
	docker ps -a --format="table {{.Names}}\t{{.Size}}"

# Version info
version:
	@echo "dbctl Version Information"
	@echo "========================"
	@echo "Docker: $$(docker --version)"
	@echo "Docker Compose: $$(docker-compose --version)"
	@echo "Go: $$(go version)"
	@echo "Node: $$(node --version)"
	@echo "npm: $$(npm --version)"

# Default target
.DEFAULT_GOAL := help
