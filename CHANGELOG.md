# Changelog

All notable changes to this project are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).
This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- `deploy/` directory with all-in-one omnibus Dockerfile (PostgreSQL + nginx + dbctld in a single image).
- CNCF best-practice governance files: `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `MAINTAINERS.md`.
- GitHub Actions CI workflow for automated testing and container scanning.
- `tests/api/` directory consolidating all API test scripts.
- `docs/` directory for deployment and integration guides.

### Changed
- Refactored `cmd/dbctld/main/main.go` into `cmd/dbctld/main.go` (thin entry point) + `cmd/dbctld/app/app.go` (application setup).
- Updated `Dockerfile` to use Go 1.23-alpine and Node 20-alpine base images.
- Moved test scripts and Postman collection to `tests/api/`.

### Removed
- `BACKEND_RESTART.md`, `DEPLOYMENT_READY.md`, `TEST_ALL_FEATURES.md`, `INTEGRATION_GUIDE.md` — development notes not suitable for the repository.
- `restart-backend.sh` — development utility.
- Empty `api/` directory.

## [0.1.0] - 2026-05-29

### Added
- Initial release: Go/Chi REST API backend with React 18 + TypeScript frontend.
- Multi-cluster MySQL management with HMAC-SHA256 request signing.
- PostgreSQL config store with golang-migrate migrations and sqlc generated queries.
- TimescaleDB hypertable support with automatic fallback to plain PostgreSQL.
- Vault Database Secret Engine integration for dynamic MySQL credentials.
- AES-256-GCM credential encryption for the store backend.
- Background metrics collector with configurable intervals.
- Audit logging with 90-day retention.
- DBA features: process list, slow query analysis, schema browser, InnoDB status.
- PMM (Percona Monitoring and Management) integration.
