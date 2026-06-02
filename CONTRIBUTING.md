# Contributing to dbctl

We welcome contributions of all kinds — bug reports, documentation improvements, feature requests, and pull requests.

## Getting Started

1. **Fork** the repository and clone your fork.
2. Create a feature branch: `git checkout -b feat/my-feature`
3. Make your changes, following the code style below.
4. Run the test suite before pushing.
5. Open a pull request against `main` with a clear description.

## Development Setup

```bash
# Backend (Go 1.23+)
go mod download
go test ./...

# Frontend (Node 20+)
cd frontend
npm ci
npm test
npm run type-check
```

See [CLAUDE.md](CLAUDE.md) for full architecture and workflow documentation.

## Code Style

- **Go**: `gofmt` + `golint`. Use structured logging (`zerolog`). No `panic` in library code.
- **TypeScript/React**: ESLint + Prettier. Hooks for all data-fetching. Strict TypeScript.
- **Commits**: Conventional Commits format (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`).

## Testing Requirements

All pull requests must:

- Pass `go test ./...` with no failures.
- Pass `cd frontend && npm test` with no failures.
- Pass `cd frontend && npm run type-check` with no errors.
- Include tests for new behaviour (≥ 80% branch coverage target).

## Security Issues

Please **do not** open public issues for security vulnerabilities. See [SECURITY.md](SECURITY.md) for the responsible disclosure process.

## Code of Conduct

This project follows the [CNCF Code of Conduct](CODE_OF_CONDUCT.md). By participating you agree to abide by its terms.
