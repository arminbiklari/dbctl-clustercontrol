.PHONY: help build build-go build-frontend build-local build-omnibus \
        dev dev-logs dev-down prod prod-logs prod-down \
        up down restart logs ps \
        test test-backend test-frontend test-coverage bench \
        loadtest-up loadtest-seed loadtest-run loadtest-mysql-conns loadtest-down \
        health clean clean-prod lint fmt \
        shell-api shell-postgres shell-nginx \
        db-backup db-shell version

# ── Variables ──────────────────────────────────────────────────────────────────
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GOFLAGS   := CGO_ENABLED=0
LDFLAGS   := -ldflags="-w -s -X main.version=$(VERSION)"
BINARY    := dbctld

# ── Help ───────────────────────────────────────────────────────────────────────
help:
	@echo "dbctl — $(VERSION)"
	@echo ""
	@echo "Development:"
	@echo "  make dev              Start development environment (multi-container)"
	@echo "  make dev-logs         Stream development logs"
	@echo "  make dev-down         Stop development environment"
	@echo ""
	@echo "Production:"
	@echo "  make prod             Start production multi-container stack"
	@echo "  make prod-down        Stop production stack"
	@echo ""
	@echo "Omnibus (all-in-one):"
	@echo "  make build-omnibus    Build all-in-one Docker image"
	@echo "  make omnibus-up       Run all-in-one container"
	@echo "  make omnibus-down     Stop all-in-one container"
	@echo ""
	@echo "Build:"
	@echo "  make build            Build Docker images (dev compose)"
	@echo "  make build-go         Build Go binary locally"
	@echo "  make build-frontend   Build React frontend locally"
	@echo "  make build-local      Full local build (binary + frontend)"
	@echo "  make rebuild          Rebuild Docker images (no cache)"
	@echo ""
	@echo "Testing:"
	@echo "  make test             Run all tests (Go + frontend)"
	@echo "  make test-backend     Run Go tests"
	@echo "  make test-frontend    Run frontend tests"
	@echo "  make test-coverage    Go tests with coverage report"
	@echo "  make lint             Run all linters"
	@echo ""
	@echo "Utilities:"
	@echo "  make health           Check service health"
	@echo "  make clean            Remove Docker volumes and data"
	@echo "  make version          Show version info"

# ── Local build ────────────────────────────────────────────────────────────────
build-go:
	$(GOFLAGS) go build $(LDFLAGS) -o $(BINARY) ./cmd/dbctld

build-frontend:
	cd frontend && npm install && npm run build

build-local: build-go build-frontend
	@echo "✓ Built $(BINARY) $(VERSION)"

# ── Docker development ─────────────────────────────────────────────────────────
build:
	docker compose build

rebuild:
	docker compose build --no-cache

dev: .env
	docker compose up -d
	@echo "✓ Development environment started"
	@echo "  UI:  http://localhost"
	@echo "  API: http://localhost:8081/api/v1"

dev-logs:
	docker compose logs -f

dev-down:
	docker compose down

up: build dev

down: dev-down

restart: down up

# ── Docker production ──────────────────────────────────────────────────────────
prod: .env
	docker compose -f docker-compose.prod.yml up -d

prod-logs:
	docker compose -f docker-compose.prod.yml logs -f

prod-down:
	docker compose -f docker-compose.prod.yml down

# ── Omnibus (all-in-one) ───────────────────────────────────────────────────────
build-omnibus:
	docker build -f deploy/Dockerfile -t dbctld-omnibus:$(VERSION) -t dbctld-omnibus:latest \
	    --build-arg VERSION=$(VERSION) .

omnibus-up: build-omnibus
	cd deploy && docker compose up -d
	@echo "✓ Omnibus started"
	@echo "  UI:  http://localhost"
	@echo "  API: http://localhost:8081/api/v1"

omnibus-down:
	cd deploy && docker compose down

# ── Testing ────────────────────────────────────────────────────────────────────
test: test-backend test-frontend

test-backend:
	go test -race ./...

test-frontend:
	cd frontend && npm test -- --run

test-coverage:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "✓ Coverage report: coverage.html"

bench:
	go test -bench . -benchmem -run '^$$' ./internal/auth/ ./internal/api/middleware/ ./internal/crypto/

# ── Load testing ─────────────────────────────────────────────────────────────
# Throwaway MySQL primary+replica + published API, k6 scenarios. Full guide:
# tests/loadtest/README.md. Requires DBCTL_SERVER_API_KEY / DBCTL_DB_PASSWORD /
# DBCTL_ENCRYPTION_KEY in the environment (or .env).
LT_COMPOSE := docker compose -f docker-compose.yml -f docker-compose.loadtest.yml
LT_ROOT_PW ?= loadtest_root
SCENARIO   ?= mixed

loadtest-up: .env
	$(LT_COMPOSE) up -d --build
	@echo "✓ stack up. Next: make loadtest-seed"

loadtest-seed:
	@echo "→ seeding primary"
	$(LT_COMPOSE) exec -T mysql-primary sh -c 'mysql -uroot -p$(LT_ROOT_PW)' < tests/loadtest/seed/01-primary.sql
	@echo "→ configuring replica"
	$(LT_COMPOSE) exec -T mysql-replica sh -c 'mysql -uroot -p$(LT_ROOT_PW)' < tests/loadtest/seed/02-replica.sql
	@echo "→ registering cluster via API"
	DBCTL_API_KEY=$(DBCTL_SERVER_API_KEY) bash tests/loadtest/setup.sh

loadtest-run:
	k6 run -e DBCTL_API_KEY=$(DBCTL_SERVER_API_KEY) tests/loadtest/k6/scenarios/$(SCENARIO).js

loadtest-mysql-conns:
	@echo "primary Threads_connected:"
	@$(LT_COMPOSE) exec -T mysql-primary sh -c 'mysql -uroot -p$(LT_ROOT_PW) -N -e "SHOW GLOBAL STATUS LIKE \"Threads_connected\""'
	@echo "replica Threads_connected:"
	@$(LT_COMPOSE) exec -T mysql-replica sh -c 'mysql -uroot -p$(LT_ROOT_PW) -N -e "SHOW GLOBAL STATUS LIKE \"Threads_connected\""'

loadtest-down:
	$(LT_COMPOSE) down -v

# ── Linting / formatting ───────────────────────────────────────────────────────
lint:
	golangci-lint run ./...
	cd frontend && npm run lint
	cd frontend && npm run type-check

fmt:
	go fmt ./...
	cd frontend && npx prettier --write src/

# ── Health checks ──────────────────────────────────────────────────────────────
health:
	@echo "Service health:"
	@docker compose ps
	@echo ""
	@docker exec dbctl-nginx wget -qO- http://localhost/health 2>/dev/null && \
	    echo "nginx: ✓" || echo "nginx: ✗"
	@docker exec dbctl-api wget -qO- http://localhost:8081/api/v1/health 2>/dev/null && \
	    echo "api:   ✓" || echo "api:   ✗"
	@docker exec dbctl-postgres pg_isready -U dbctld 2>/dev/null && \
	    echo "pg:    ✓" || echo "pg:    ✗"

# ── Utilities ──────────────────────────────────────────────────────────────────
logs:
	docker compose logs -f

ps:
	docker compose ps

shell-api:
	docker exec -it dbctl-api sh

shell-postgres:
	docker exec -it dbctl-postgres psql -U dbctld

shell-nginx:
	docker exec -it dbctl-nginx sh

# ── Database ───────────────────────────────────────────────────────────────────
db-backup:
	@mkdir -p ./backups
	docker exec dbctl-postgres pg_dump -U dbctld dbctld \
	    > ./backups/dbctld-$(shell date +%Y%m%d-%H%M%S).sql
	@echo "✓ PostgreSQL backup saved"

db-shell:
	docker exec -it dbctl-postgres psql -U dbctld

# ── Cleanup ────────────────────────────────────────────────────────────────────
clean:
	docker compose down -v
	rm -f $(BINARY) coverage.out coverage.html

clean-prod:
	docker compose -f docker-compose.prod.yml down -v

# ── Configuration bootstrap ────────────────────────────────────────────────────
.env:
	cp .env.example .env
	@echo "✓ .env created — edit it before starting services"

# ── Version info ───────────────────────────────────────────────────────────────
version:
	@echo "dbctld:         $(VERSION)"
	@echo "Go:             $$(go version)"
	@echo "Node:           $$(node --version)"
	@echo "Docker:         $$(docker --version)"

.DEFAULT_GOAL := help
