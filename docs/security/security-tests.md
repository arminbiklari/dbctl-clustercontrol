# Security Tests

All security-relevant test cases from the Go test suite. Run with:

```bash
go test -race -v ./...
```

---

## Authentication Middleware (`internal/api/middleware/auth_test.go`)

Tests for `Authenticator` middleware — validates that authentication gates work correctly for both API key and JWT paths.

### `TestAuthenticatorRejectsBadKey`
Sends a request with an incorrect `X-API-Key`. Asserts `401 Unauthorized`.

**Security property**: Wrong API keys are rejected — no partial match or prefix-match vulnerability.

---

### `TestAuthenticatorInjectsAdminForAPIKey`
Sends a valid `X-API-Key`. Asserts:
- Response is `200 OK`
- `GetUser(r)` returns a user with `Role = admin`
- User's `Clusters` contains `"*"` (wildcard — all cluster access)

**Security property**: API key access correctly maps to admin role with universal cluster access.

---

### `TestAuthenticatorAcceptsBearerJWT`
Sends `Authorization: Bearer good.jwt.token` for a DBA user restricted to cluster `prod`. Asserts:
- Response is `200 OK`
- `GetUser(r).Username == "alice"`
- `GetUser(r).Role == RoleDBA`

**Security property**: JWT claims are correctly extracted and injected into the request context.

---

### `TestAuthenticatorRejectsBadBearerJWT`
Sends a forged JWT token. Asserts `401 Unauthorized`.

**Security property**: Forged or tampered tokens are rejected — the signature verification cannot be bypassed.

---

### `TestAuthenticatorAllowsPublicPaths`
Sends unauthenticated requests to public paths: `/`, `/api/v1/health`, `/api/v1/auth/login`, `/assets/app.js`. Asserts `200 OK` for all.

**Security property**: Auth middleware does not block public paths (login page, health endpoint, static assets).

---

### `TestRBACForbidsInsufficientRole`
A viewer-role user attempts a POST to an admin-only route (`/api/v1/clusters`). Asserts `403 Forbidden`.

**Security property**: RBAC middleware correctly rejects under-privileged access.

---

## Security Headers & Rate Limiting (`internal/api/middleware/security_test.go`)

### `TestSecurityHeadersSet`
Sends a GET request and verifies response headers:
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Cache-Control: no-store`

Also asserts that `Strict-Transport-Security` is **absent** over plain HTTP (HSTS should only be set over TLS connections).

**Security property**: Security headers prevent MIME sniffing, clickjacking, and browser caching of sensitive responses.

---

### `TestRateLimitBlocksAfterBurst`
Configures a rate limiter at 0.001 RPS, burst 2. Sends 3 requests from the same IP. Asserts:
- Requests 1 and 2: `200 OK`
- Request 3: `429 Too Many Requests`

**Security property**: Rate limiter enforces burst caps and returns the correct status code.

---

### `TestRateLimitPerClientIsolation`
Sends burst-exhausting requests from two different IPs. Asserts that client A being rate-limited does not affect client B.

**Security property**: Rate limiting is per-client — one misbehaving client cannot starve others.

---

### `TestCORSAllowsConfiguredOrigin`
Sends a request with `Origin: https://app.example.com` where that origin is in the allow-list. Asserts `Access-Control-Allow-Origin: https://app.example.com`.

Also sends a request from `https://evil.example.com` (not in allow-list). Asserts **no** `Access-Control-Allow-Origin` header.

**Security property**: CORS policy denies cross-origin requests from unlisted origins.

---

## JWT Token Security (`pkg/core/auth/token_test.go`)

### `TestSignAndParseRoundTrip`
Signs a token with valid claims. Parses it. Asserts claims round-trip correctly (subject, role, clusters).

**Security property**: Basic token integrity — sign/verify pipeline works end-to-end.

---

### `TestParseRejectsWrongSecret`
Signs a token with secret A. Attempts to parse with secret B. Asserts error.

**Security property**: Tokens signed with a different secret are rejected — prevents cross-environment token reuse.

---

### `TestParseRejectsExpired`
Signs a token with `exp` in the past (1 minute ago). Attempts to parse. Asserts error.

**Security property**: Expired tokens are rejected — short TTL enforcement works correctly.

---

### `TestParseRejectsAlgNone`
Manually crafts a token with `{"alg":"none","typ":"JWT"}` header and admin claims, unsigned. Attempts to parse. Asserts error.

**Security property**: Algorithm-confusion attack (`alg=none`) is blocked — prevents privilege escalation via unsigned tokens.

---

### `TestParseRejectsMalformed`
Attempts to parse various malformed token strings: empty, too few segments, too many segments, short random strings. Asserts errors on all.

**Security property**: Malformed input is rejected gracefully without panicking.

---

### `TestPasswordHashVerify`
Hashes a password with bcrypt. Verifies the correct password matches. Verifies a wrong password does not match.

**Security property**: bcrypt round-trip works correctly.

---

### `TestValidatePassword`
- `"short"` → rejected (too short)
- `"twelve-chars-ok"` → accepted (≥12 chars)
- 73-char password → rejected (> 72-byte bcrypt cap)

**Security property**: Password policy enforced — both minimum and maximum bounds.

---

## Query Safety (`internal/query/executor_test.go`)

### `TestValidateSelect`
Tests 15 query patterns. Asserts valid/invalid results:

| Query | Expected |
|---|---|
| `SELECT * FROM users` | valid |
| `SHOW DATABASES` | valid |
| `EXPLAIN SELECT * FROM users` | valid |
| `DESCRIBE users` | valid |
| `DROP TABLE users` | invalid |
| `TRUNCATE TABLE users` | invalid |
| `DELETE FROM users` | invalid |
| `ALTER TABLE users ADD COLUMN x INT` | invalid |
| `CREATE USER 'test'@'%'` | invalid |
| `GRANT ALL ON *.* TO 'test'@'%'` | invalid |
| `SELECT * /* comment */ FROM users` | invalid |
| `SELECT 1; DELETE FROM users` | invalid |

**Security property**: Whitelist allows read-only statements; blacklist blocks all destructive operations.

---

### `TestValidateDangerousPatterns`
Runs 5 explicitly destructive queries through `Validate()`. Asserts each returns `valid=false` AND a non-empty error message.

**Security property**: Dangerous queries fail validation and always include an explanation.

---

### `TestValidateComments`
Tests 4 comment-injection patterns:
- `SELECT * FROM users /* hidden: DROP TABLE users */`
- `SELECT 1; -- DROP TABLE users`
- `SELECT * FROM /* comment */ users`
- `SELECT * FROM users # hidden mysql comment`

Asserts all are invalid.

**Security property**: Comment-based blacklist bypass is blocked (`/**/`, `--`, `#`).

---

### `TestValidateMultipleStatements`
- `SELECT 1; SELECT 2` → invalid
- `SELECT 1; ` (trailing semicolon only) → valid

**Security property**: Multi-statement injection is blocked; trailing semicolons are tolerated.

---

### `TestGetWhitelist`
Calls `executor.GetWhitelist()`. Asserts the result is non-empty and contains required named queries: `server_status`, `process_list`, `database_list`.

**Security property**: Predefined safe queries are always available for UI use.

---

## Encryption (`pkg/core/crypto/encryption_test.go`)

### `TestNewCipherKeyLength`
Tests key lengths 16, 24, 32, 64 bytes. Asserts only 32 bytes is accepted.

**Security property**: Non-256-bit keys are rejected — prevents weak-key configuration.

---

### `TestEncryptDecrypt`
Round-trip test: encrypt plaintext → decrypt → assert equality.

---

### `TestDifferentEncryptionsProduceDifferentResults`
Encrypts the same plaintext twice. Asserts the two ciphertexts differ (random nonce). Decrypts both and asserts they produce the same plaintext.

**Security property**: Random nonce prevents known-plaintext analysis — same password stored in two clusters produces different ciphertexts.

---

### `TestDecryptWithWrongKey`
Encrypts with key A. Attempts to decrypt with key B. Asserts error.

**Security property**: Wrong key fails decryption — AES-GCM authentication tag enforcement.

---

### `TestDecryptInvalidBase64`
Passes `"not-valid-base64!!!***"` to `Decrypt()`. Asserts error.

**Security property**: Invalid ciphertext input handled gracefully without panic.

---

### `TestDecryptTooShort`
Passes a ciphertext truncated below nonce size (12 bytes) to `Decrypt()`. Asserts error.

**Security property**: Short/truncated ciphertext rejected — prevents nonce-extraction errors causing incorrect decryption.

---

### `TestLargeMessages`
Encrypts and decrypts a 1 MB random plaintext. Asserts successful round-trip.

**Security property**: Large credential values handled correctly without buffer overflow.

---

## Benchmarks (Security-Relevant)

| Benchmark | What It Measures |
|---|---|
| `BenchmarkParseToken` | JWT verification cost per API request (auth middleware overhead) |
| `BenchmarkSignToken` | Token issuance cost (login / refresh path) |
| `BenchmarkEncrypt` | AES-256-GCM encryption throughput |
| `BenchmarkDecrypt` | AES-256-GCM decryption throughput |
| `BenchmarkRateLimiterAllow` | Rate limiter per-principal check under 256-way concurrent load |

Run benchmarks:
```bash
go test -bench=. -benchmem ./pkg/core/auth/... ./pkg/core/crypto/... ./internal/api/middleware/...
```
