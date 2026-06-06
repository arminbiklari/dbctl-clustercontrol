.PHONY: help build build-go build-frontend build-local build-omnibus \
        dev dev-logs dev-down up down restart logs ps \
        test test-backend test-frontend test-coverage bench \
        loadtest-up loadtest-seed loadtest-run loadtest-mysql-conns loadtest-down \
        health clean lint fmt \
        shell db-backup db-shell version

# ── Variables ──────────────────────────────────────────────────────────────────
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GOFLAGS   := CGO_ENABLED=0
LDFLAGS   := -ldflags="-w -s -X main.version=$(VERSION)"
BINARY    := dbctld
COMPOSE   := cd deploy && docker compose

# ── Help ───────────────────────────────────────────────────────────────────────
help:
	@echo "dbctl — $(VERSION)"
	@echo ""
	@echo "Development:"
	@echo "  make dev              Start omnibus container (build + run)"
	@echo "  make dev-logs         Stream container logs"
	@echo "  make dev-down         Stop container"
	@echo ""
	@echo "Build:"
	@echo "  make build            Alias for build-omnibus"
	@echo "  make build-omnibus    Build all-in-one Docker image"
	@echo "  make build-go         Build Go binary locally"
	@echo "  make build-frontend   Build React frontend locally"
	@echo "  make build-local      Full local build (binary + frontend)"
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
	@echo "  make clean            Remove Docker volumes and build artifacts"
	@echo "  make version          Show version info"

# ── Local build ────────────────────────────────────────────────────────────────
build-go:
	$(GOFLAGS) go build $(LDFLAGS) -o $(BINARY) ./cmd/dbctld

build-frontend:
	cd frontend && npm install && npm run build

build-local: build-go build-frontend
	@echo "✓ Built $(BINARY) $(VERSION)"

# ── Docker omnibus ─────────────────────────────────────────────────────────────
build build-omnibus:
	docker build -f deploy/Dockerfile \
	    -t dbctld-omnibus:$(VERSION) -t dbctld-omnibus:latest \
	    --build-arg VERSION=$(VERSION) .

dev: build-omnibus
	$(COMPOSE) up -d
	@echo "✓ Started — http://localhost"
	@echo "  Logs: make dev-logs"
	@echo "  PW:   docker logs dbctld 2>&1 | grep 'INITIAL ADMIN'"

dev-logs:
	$(COMPOSE) logs -f

dev-down:
	$(COMPOSE) down

up: dev

down: dev-down

restart: down up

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

# ── Load testing ──────────────────────────────────────────────────────────────
# Throwaway MySQL primary+replica + published API port for k6 scenarios.
# Full guide: tests/loadtest/README.md
# Requires DBCTL_SERVER_API_KEY / DBCTL_DB_PASSWORD / DBCTL_ENCRYPTION_KEY.
LT_COMPOSE := cd deploy && docker compose -f docker-compose.yml -f docker-compose.loadtest.yml
LT_ROOT_PW ?= loadtest_root
SCENARIO   ?= mixed

loadtest-up: build-omnibus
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
	@$(COMPOSE) ps
	@echo ""
	@docker exec dbctld curl -sf http://localhost/api/v1/health && \
	    echo "health: ✓" || echo "health: ✗"

# ── Utilities ──────────────────────────────────────────────────────────────────
logs:
	$(COMPOSE) logs -f

ps:
	$(COMPOSE) ps

shell:
	docker exec -it dbctld sh

db-backup:
	@mkdir -p ./backups
	docker exec dbctld gosu postgres pg_dump -U postgres dbctld \
	    > ./backups/dbctld-$(shell date +%Y%m%d-%H%M%S).sql
	@echo "✓ PostgreSQL backup saved"

db-shell:
	docker exec -it dbctld gosu postgres psql -U postgres dbctld

# ── Cleanup ────────────────────────────────────────────────────────────────────
clean:
	$(COMPOSE) down -v
	rm -f $(BINARY) coverage.out coverage.html

# ── Version info ───────────────────────────────────────────────────────────────
version:
	@echo "dbctld:         $(VERSION)"
	@echo "Go:             $$(go version)"
	@echo "Node:           $$(node --version)"
	@echo "Docker:         $$(docker --version)"

.DEFAULT_GOAL := help
