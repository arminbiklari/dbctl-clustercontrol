# Security Policy

## Supported Versions

| Version | Supported |
|---------|-----------|
| latest  | ✅        |

## Reporting a Vulnerability

**Do not open a public GitHub issue for security vulnerabilities.**

Please report security issues by emailing the maintainers listed in [MAINTAINERS.md](MAINTAINERS.md) with the subject line `[SECURITY] dbctl vulnerability report`.

Include:
- Description of the vulnerability and its potential impact.
- Steps to reproduce or a proof-of-concept.
- Any suggested mitigations.

You will receive an acknowledgement within **48 hours** and a status update within **7 days**.

## Security Design

- **Authentication**: HMAC-SHA256 signed requests with timestamp validation (5-minute window).
- **Encryption**: AES-256-GCM for credentials at rest (PostgreSQL store backend).
- **Secrets**: Never logged; zeroed from memory after use.
- **RBAC**: Four roles — `viewer`, `operator`, `dba`, `admin` — enforced per-cluster.
- **Query safety**: Blocklist for destructive statements; auto-LIMIT 1000 on freeform mode.
- **Audit log**: All admin operations recorded with user, timestamp, cluster, and result.

See [`.claude/SECURITY.md`](.claude/SECURITY.md) for the full security implementation details.
