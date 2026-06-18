# Shift-Left Security Pipeline

Security checks run automatically on every push and pull request, before any code reaches production.

---

## Pipeline Overview

```
Developer push / PR
  │
  ├─ Go backend tests ──── golangci-lint (static analysis)
  │                  └─── go test -race (race detector)
  │
  ├─ Frontend tests ─────── ESLint (JS/TS static analysis)
  │                  └─── npm run type-check (TypeScript)
  │
  ├─ Migration tests ────── up → down → up against real PostgreSQL 17
  │
  └─ Docker build + scan ── Trivy (CVE scan, CRITICAL/HIGH = fail)
```

Both GitHub Actions (`.github/workflows/ci.yml`) and GitLab CI (`.gitlab-ci.yml`) run the same checks.

---

## Static Analysis — golangci-lint

**Tool**: [golangci-lint](https://golangci-lint.run/) (meta-linter, runs multiple analyzers in one pass)  
**Trigger**: every push/PR  
**Config**: `.golangci.yml` (or golangci-lint defaults)  
**Fail condition**: any lint error

```yaml
# .github/workflows/ci.yml
- name: Lint
  uses: golangci/golangci-lint-action@v6
  with:
    version: latest
```

**Linters active** (golangci-lint defaults + recommended):

| Linter | What It Catches |
|---|---|
| `staticcheck` | Bugs, deprecated APIs, unreachable code, incorrect string formatting |
| `gosimple` | Code simplification opportunities |
| `ineffassign` | Ineffectual assignments |
| `unused` | Unused code (functions, variables, types) |
| `errcheck` | Unchecked errors (common source of silent failures) |
| `govet` | Suspicious constructs (`printf` format mismatches, shadowed variables) |
| `typecheck` | Type system errors (complement to `go build`) |
| `revive` | Style and correctness (replacement for `golint`) |
| `misspell` | Common spelling mistakes in comments and strings |

**Security-relevant checks from staticcheck / govet**:
- `SA1006`: unnecessary calls to `fmt.Sprintf` with single non-string arg
- `SA4003`: comparing unsigned integers to negative values
- `SA5011`: possible nil pointer dereference
- `S1039`: unnecessary use of `fmt.Sprintf`
- Race conditions detected by `go vet`'s `shadow` and `copylocks` analyzers

---

## Race Detector — `go test -race`

**Trigger**: every push/PR  
**What it catches**: concurrent access to shared memory without synchronization (data races)

```bash
go test -race -coverprofile=coverage.out ./...
```

The race detector instruments all memory accesses at compile time and reports races at runtime. This is critical for dbctld because:
- The audit ring buffer is read/written from multiple goroutines
- The rate limiter's per-client bucket map is accessed concurrently
- The caching MySQL client factory is used across concurrent requests

A failing race detector test is treated as a CI failure — the same as a unit test failure.

---

## Container Vulnerability Scanning — Trivy

**Tool**: [Trivy](https://github.com/aquasecurity/trivy) by Aqua Security  
**Trigger**: after both backend and frontend tests pass  
**Fail condition**: any CRITICAL or HIGH vulnerability without a fix available

```yaml
# .github/workflows/ci.yml
- name: Run Trivy vulnerability scanner
  uses: aquasecurity/trivy-action@master
  with:
    image-ref: dbctld:ci
    format: sarif
    output: trivy-results.sarif
    severity: CRITICAL,HIGH
    exit-code: "1"
    ignore-unfixed: true   # only fail on fixable CVEs
```

Trivy scans:
- **OS packages**: Alpine packages in the container base image
- **Go dependencies**: known CVEs in `go.sum` dependencies
- **Container configuration**: misconfigurations (running as root, world-writable volumes, etc.)

Results are uploaded to GitHub Security tab as SARIF for centralized vulnerability management.

---

## TypeScript Type Checking

**Trigger**: every push/PR  
**What it catches**: type errors, null safety violations, incorrect API response handling

```bash
cd frontend && npm run type-check
# → tsc --noEmit
```

Strong typing on the frontend prevents:
- Treating nullable API fields as non-null (potential runtime crashes)
- Wrong field names in API requests (silent failures)
- Missing exhaustive handling of union types (e.g., role enums)

---

## ESLint (Frontend)

**Trigger**: every push/PR  
**Config**: `frontend/.eslintrc`

```bash
cd frontend && npm run lint
```

Security-relevant ESLint rules active:
- `no-eval` — blocks dynamic code execution
- `no-new-func` — blocks `new Function(...)` (eval equivalent)
- `no-script-url` — blocks `javascript:` URI usage
- `react-hooks/rules-of-hooks` — prevents incorrect hook usage leading to logic errors

---

## Database Migration Testing

**Trigger**: every push/PR (GitLab CI only — full PostgreSQL service)  
**What it catches**: broken migration SQL, non-idempotent migrations, missing rollback steps

```yaml
# .gitlab-ci.yml — test:migration job
services:
  - postgres:17-alpine
script:
  - migrate -path internal/store/migrations/ -database "$DSN" up
  - migrate -path internal/store/migrations/ -database "$DSN" down -all
  - migrate -path internal/store/migrations/ -database "$DSN" up
```

The **up → down → up** sequence verifies:
1. All migrations apply cleanly
2. All migrations can be fully rolled back
3. After rollback, migrations can be re-applied (idempotency)

This is security-relevant because a broken migration could leave the schema in an inconsistent state — e.g., missing foreign key constraints or incorrect column types for encrypted data.

---

## SQLC Generated Code Check

**Trigger**: every push/PR  
**What it catches**: SQL queries out of sync with generated Go code

```yaml
# .github/workflows/ci.yml
- uses: sqlc-dev/setup-sqlc@v4
  with:
    sqlc-version: "1.27.0"
- run: sqlc diff
```

`sqlc diff` fails if the SQL query files and generated `*.sql.go` code are out of sync. This prevents:
- Queries that reference columns removed from the schema
- Generated code using wrong types for security-sensitive fields (e.g., nullable password hashes)

---

## Code Coverage

Coverage is collected on every CI run and uploaded to Codecov:

```bash
go test -race -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

Security-critical packages and their target coverage:

| Package | Coverage Target |
|---|---|
| `pkg/core/auth/` | >90% |
| `pkg/core/crypto/` | >90% |
| `internal/api/middleware/` | >85% |
| `internal/query/` | >90% |

---

## Recommended Additions

The following tools are not yet wired into CI but provide additional shift-left security value:

| Tool | Purpose | Add To |
|---|---|---|
| [Gitleaks](https://github.com/gitleaks/gitleaks) | Detect secrets (API keys, tokens, passwords) committed to git | Pre-commit hook + CI |
| [gosec](https://github.com/securego/gosec) | Go-specific security issues (hardcoded credentials, unsafe operations, SQL injection patterns) | golangci-lint integration |
| [Semgrep](https://semgrep.dev) | Custom security rules (e.g., ensure `ZeroBytes` is called after credential use) | GitHub Actions |
| [nancy](https://github.com/sonatype-oss/nancy) | Go dependency vulnerability scanning (alternative to Trivy for dep-only scans) | CI |
| [hadolint](https://github.com/hadolint/hadolint) | Dockerfile linting (prevents `ADD` instead of `COPY`, running as root, etc.) | CI |

### Adding Gitleaks (pre-commit)

```bash
# Install
brew install gitleaks

# Add to .pre-commit-config.yaml
repos:
  - repo: https://github.com/gitleaks/gitleaks
    rev: v8.18.0
    hooks:
      - id: gitleaks
```

### Adding gosec via golangci-lint

```yaml
# .golangci.yml
linters:
  enable:
    - gosec

linters-settings:
  gosec:
    excludes:
      - G115  # integer overflow (too noisy for this codebase)
```

### Adding Semgrep for custom rules

```yaml
# .github/workflows/ci.yml
- name: Semgrep
  uses: returntocorp/semgrep-action@v1
  with:
    config: >-
      p/go
      p/secrets
      .semgrep/custom-rules.yaml
```

Example custom rule — enforce credential zeroing:
```yaml
# .semgrep/custom-rules.yaml
rules:
  - id: missing-zero-bytes-after-credential
    patterns:
      - pattern: |
          $CRED, err := $PROVIDER.Get$TYPE(...)
          ...
      - pattern-not: |
          $CRED, err := $PROVIDER.Get$TYPE(...)
          defer credentials.ZeroBytes($CRED)
    message: "Credential obtained without defer credentials.ZeroBytes()"
    severity: WARNING
    languages: [go]
```

---

## CI Matrix

| Check | GitHub Actions | GitLab CI |
|---|:---:|:---:|
| `golangci-lint` | ✓ | — |
| `go test -race` | ✓ | ✓ |
| Migration up/down/up | — | ✓ |
| TypeScript type-check | ✓ | ✓ |
| ESLint | ✓ | ✓ |
| Vitest + coverage | ✓ | ✓ |
| Trivy image scan | ✓ | — |
| SQLC diff | ✓ | — |
| Codecov upload | ✓ | — |
| Container registry push | — | ✓ |
| SSH deploy to production | — | ✓ (semver tags only) |
