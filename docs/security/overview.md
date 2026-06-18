# Security Overview

## Threat Model

dbctld manages production MySQL clusters. The assumed deployment context:
- The API endpoint is reachable only from trusted internal networks (VPN, private subnet)
- PostgreSQL is not externally accessible — dbctld is the only client
- The threat actors are: compromised internal accounts, stolen tokens/keys, and accidental destructive operations

Given that context, the security design focuses on four goals:
1. **Authentication integrity** — only legitimate users can call the API
2. **Authorization correctness** — users can only act within their granted scope
3. **Credential confidentiality** — MySQL passwords never leave the system in plaintext
4. **Auditability** — every operation is traceable to a user, time, and outcome

The defense-in-depth layer stack is described below, with direct references to the implementing packages.

---

## Defense Layers

### Layer 1 — Transport Security

`internal/api/server.go:207`:
```go
if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
    httpSrv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
}
```

When TLS is configured in-process, the minimum version is TLS 1.3 (eliminates CBC ciphers, BEAST, POODLE, CRIME). For deployments where TLS is terminated upstream (nginx, load balancer), the server runs plain HTTP on the internal interface only. The `Strict-Transport-Security` header is only emitted when `r.TLS != nil` — it will never be sent over a plain HTTP connection (`internal/api/middleware/security.go:SecurityHeaders`).

---

### Layer 2 — Authentication (`internal/api/middleware/auth.go`)

`Authenticator(apiKey string, verifier TokenVerifier)` — mandatory on all `/api` paths, fails closed.

**Two accepted credentials:**

**Bearer JWT** (interactive users):
```go
// auth.go:37 — token extracted and verified
if tok := bearerToken(r); tok != "" && verifier != nil {
    role, clusters, subject, err := verifier.VerifyAccessToken(tok)
    if err != nil {
        unauthorized(w); return
    }
    r = WithUser(r, &User{Username: subject, Role: Role(role), Clusters: clusters})
```

Verification is handled by `pkg/core/auth/token.go:parseToken()`:
```go
// token.go — algorithm pinned before signature check
if hdr.Alg != "HS256" {
    return nil, fmt.Errorf("%w: unexpected alg %q", ErrInvalidToken, hdr.Alg)
}
// Constant-time signature comparison (CWE-208)
if subtle.ConstantTimeCompare(expected, got) != 1 {
    return nil, ErrInvalidToken
}
```
`alg=none` and RS/HS confusion attacks are rejected at the algorithm-pinning check before any payload is trusted.

**X-API-Key** (machine clients):
```go
// auth.go:49 — constant-time comparison
if key := apiKeyHeader(r); key != "" && apiKey != "" && constantTimeCompare(key, apiKey) {
```
```go
// auth.go:68
func constantTimeCompare(a, b string) bool {
    return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
```
Timing-safe comparison prevents key enumeration via response time differences (CWE-208). API key access maps to `RoleAdmin` with `Clusters: ["*"]`.

**Public paths** (bypass auth):
```go
// auth.go:isPublicPath
case "/", "/api/v1/health", "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout":
    return true
// Non-/api/ paths are SPA static assets
return !strings.HasPrefix(p, "/api/")
```

**No-user-enumeration on login** (`pkg/core/auth/service.go`): when a username is not found, a dummy bcrypt hash computation runs before returning 401. The timing is indistinguishable from a wrong-password failure.

---

### Layer 3 — Request Signing (`internal/api/middleware/signing.go`) — NOT CURRENTLY ENABLED

> **Status: available but not wired into the router.** `RequestSignerMiddleware` is
> implemented but is **not** registered in `internal/api/server.go`, so write
> requests are **not** HMAC-signed today. Write authorization rests on Layers 1–2
> (Bearer JWT / X-API-Key) plus Layer 4 (RBAC). Do not rely on request-signing or
> replay protection until this middleware is mounted. The CORS allow-list still
> advertises the `X-Signature` / `X-Timestamp` headers for when it is.

The implemented (but inactive) middleware validates HMAC-SHA256 signatures on write requests:

```go
const maxSignedBody = 10 << 20 // 10 MiB — CWE-770 body size cap
const signatureWindow = 30 * time.Second // replay window

// Canonical message covers method, path+query, body, timestamp
message := fmt.Sprintf("%s\n%s\n%s\n%s", r.Method, path, body, timestamp)
expectedSig := computeSignature(secret, message)

// hmac.Equal is constant-time
if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
    http.Error(w, "invalid signature", http.StatusUnauthorized)
    return
}
```

When enabled, the ±30-second window means a captured request cannot be replayed after 30 seconds (CWE-294), and the body is read with `io.LimitReader(r.Body, maxSignedBody)` to bound memory use during signature computation.

---

### Layer 4 — RBAC + Cluster ACL (`internal/api/middleware/rbac.go`)

**Role hierarchy**:
```go
const (
    RoleViewer   Role = "viewer"
    RoleOperator Role = "operator"
    RoleDBA      Role = "dba"
    RoleAdmin    Role = "admin"
)
```

`RBACMiddleware(allowedRoles ...Role)` checks `user.Role` against the per-route allowed set. Applied in `server.go`:
```go
adminOnly := apimiddleware.RBACMiddleware(apimiddleware.RoleAdmin)
dbaUp     := apimiddleware.RBACMiddleware(apimiddleware.RoleDBA, apimiddleware.RoleAdmin)
opUp      := apimiddleware.RBACMiddleware(apimiddleware.RoleOperator, apimiddleware.RoleDBA, apimiddleware.RoleAdmin)
```

**Per-cluster ACL** — `ClusterAccessMiddleware(log)`:
```go
func (u *User) CanAccessCluster(name string) bool {
    for _, c := range u.Clusters {
        if c == ClusterWildcard || c == name { return true }
    }
    return false
}
```
Every route with `{cluster}` in the path runs `clusterAccess` middleware. A user restricted to `["prod"]` gets 403 on any request targeting `staging`.

**Rate limiting** — runs **after** the Authenticator so buckets are keyed by authenticated principal, not source IP (important behind corporate NAT):
```go
// security.go:rateLimitKey
func rateLimitKey(r *http.Request) string {
    if u := GetUser(r); u != nil && u.Username != "" {
        return "user:" + u.Username  // principal-keyed
    }
    return "ip:" + clientIP(r)       // IP fallback for public paths
}
```
Idle buckets are evicted every 10 minutes to prevent unbounded map growth.

---

### Layer 5 — Credential Encryption (`pkg/core/crypto/encryption.go`)

AES-256-GCM authenticated encryption for MySQL passwords at rest.

```go
// NewCipher rejects anything that isn't exactly 32 bytes
func NewCipher(key []byte) (*Cipher, error) {
    if len(key) != 32 {
        return nil, fmt.Errorf("key must be 32 bytes, got %d", len(key))
    }
    return &Cipher{key: key}, nil
}

// Encrypt: fresh random nonce per encryption → different ciphertext for same plaintext
func (c *Cipher) Encrypt(plaintext []byte) (string, error) {
    nonce := make([]byte, gcm.NonceSize())  // 12 bytes
    io.ReadFull(rand.Reader, nonce)
    ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)  // tag appended
    return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt: GCM Open verifies tag (constant-time) before decrypting
func (c *Cipher) Decrypt(encoded string) ([]byte, error) {
    nonce, ciphertext := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
    return gcm.Open(nil, nonce, ciphertext, nil)
}
```

The authentication tag prevents ciphertext tampering — modified bytes cause `gcm.Open` to return an error without revealing plaintext. Random nonce prevents known-plaintext analysis (same password in two clusters produces different ciphertext).

After decryption, credentials are zeroed: `defer credentials.ZeroBytes(mgmtPwd)` (analyzer.go:87).

---

### Layer 6 — SQL Safety Gate (`internal/query/executor.go`)

`Executor.Validate(query string) (bool, string)` runs before every execution — there is no caller-supplied flag to bypass it (CWE-284):

```go
// Blacklist — compiled regex patterns
dangerousPatterns: []*regexp.Regexp{
    regexp.MustCompile(`(?i)\bDROP\b`),
    regexp.MustCompile(`(?i)\bTRUNCATE\b`),
    regexp.MustCompile(`(?i)\bDELETE\s+FROM`),
    regexp.MustCompile(`(?i)\bCREATE\s+USER\b`),
    regexp.MustCompile(`(?i)\bDROP\s+USER\b`),
    regexp.MustCompile(`(?i)\bGRANT\b`),
    regexp.MustCompile(`(?i)\bREVOKE\b`),
    regexp.MustCompile(`(?i)\bALTER\s+(TABLE|DATABASE|USER)\b`),
},

// Comment injection blocked
if strings.Contains(query, "/*") || strings.Contains(query, "--") || strings.Contains(query, "#") {
    return false, "queries with comments are not allowed"
}

// Multi-statement blocked
if validStmts > 1 {
    return false, "only single statements are allowed"
}

// Whitelist — only these prefixes allowed
allowedStarters := []string{"SELECT", "SHOW", "EXPLAIN", "DESCRIBE", "DESC"}
```

`Execute()` adds `LIMIT 1000` automatically to any SELECT without one:
```go
if strings.HasPrefix(strings.ToUpper(query), "SELECT") {
    if !strings.Contains(strings.ToUpper(query), "LIMIT") {
        query += " LIMIT 1000"
    }
}
```

---

### Layer 7 — Audit Logging (`pkg/core/audit/logger.go`)

`AuditMiddleware` in `internal/api/middleware/audit.go` wraps every request. After the handler returns, it constructs an `Entry` and calls `logger.Log(entry)`:

```go
// audit.go — dual-write
func (l *Logger) Log(entry Entry) {
    l.appendMemory(entry)  // ring buffer (max 10,000 entries, FIFO)
    if l.db != nil {
        go l.writeToDB(entry)  // async PostgreSQL write, 5s timeout
    }
}
```

**Action derivation** — `deriveAction(r, override)` maps HTTP method + path to semantic labels (`auth.login`, `cluster.create`, `query.execute`, `replication.change_master`, etc.) so the audit log is human-readable without URL pattern knowledge.

**Log injection protection** (CWE-117):
```go
func sanitize(s string) string {
    r := strings.NewReplacer("\n", "\\n", "\r", "\\r", "\t", "\\t")
    return r.Replace(s)
}
// Applied to: Username, Cluster, Action, APIPath, Result in Entry.String()
```

**Fallback**: on PostgreSQL write failure, `logErr()` is called (structured log) and the entry is already in the ring buffer. `List(filters)` falls back to ring buffer when DB query fails, so the UI always shows audit data.

---

### Layer 8 — Security Headers (`internal/api/middleware/security.go`)

`SecurityHeaders` middleware (OWASP ASVS V14.4):
```go
h.Set("X-Content-Type-Options", "nosniff")
h.Set("X-Frame-Options", "DENY")
h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
// API responses are never cached
if strings.HasPrefix(r.URL.Path, "/api/") {
    h.Set("Cache-Control", "no-store")
}
// HSTS only over TLS
if r.TLS != nil {
    h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
}
```

---

## Shift-Left CI Security Pipeline

Security checks are embedded in CI, not added post-hoc. Both `.github/workflows/ci.yml` and `.gitlab-ci.yml` run these on every push and pull/merge request.

### Static Analysis — `golangci-lint`
```yaml
# .github/workflows/ci.yml
- uses: golangci/golangci-lint-action@v6
  with:
    version: latest
```
Runs `staticcheck`, `gosimple`, `errcheck`, `govet`, `ineffassign`, `unused`, `revive`. Security-relevant: unchecked errors on auth paths, suspicious constructs, shadow variables.

### Race Detector — `go test -race`
```yaml
- run: go test -race -coverprofile=coverage.out ./...
```
Detects concurrent access without synchronization. Critical for the rate-limiter's per-principal map (`security.go:rateLimiter`), the audit ring buffer (`logger.go:appendMemory`), and the caching MySQL connection factory (`mysql/clientcache.go`).

### Container Vulnerability Scanning — Trivy
```yaml
# .github/workflows/ci.yml
- uses: aquasecurity/trivy-action@master
  with:
    image-ref: dbctld:ci
    severity: CRITICAL,HIGH
    exit-code: "1"        # fails the build
    ignore-unfixed: true  # only fails on CVEs that have a fix available
```
Scans OS packages (Alpine) and Go dependencies against the NVD database. SARIF results uploaded to GitHub Security tab.

### Database Migration Safety — up/down/up
```yaml
# .gitlab-ci.yml — test:migration job
- migrate ... up
- migrate ... down -all
- migrate ... up
```
Verifies every migration can be applied, fully rolled back, and re-applied. Catches broken foreign key constraints and type mismatches that could corrupt encrypted credential columns.

### TypeScript type-check + ESLint
```bash
npm run type-check   # tsc --noEmit
npm run lint         # ESLint with no-eval, no-new-func, no-script-url rules
```
Prevents runtime crashes from incorrect API response handling and blocks `eval`-class injection vectors in the frontend.

### SQLC Code Generation Check
```yaml
- run: sqlc diff  # fails if .sql.go files are out of sync with migrations
```
Ensures generated database query code matches the current schema — prevents type-unsafe access to security-sensitive columns (password hashes, encrypted credentials).

---

## OWASP Top 10 Mapping

| Risk | Mechanism | Package Path |
|---|---|---|
| A01 Broken Access Control | `RBACMiddleware` per-route + `ClusterAccessMiddleware` per-cluster | `internal/api/middleware/rbac.go` |
| A02 Cryptographic Failures | AES-256-GCM for credentials; HS256 with alg pinning; bcrypt (cost 10) | `pkg/core/crypto/`, `pkg/core/auth/token.go` |
| A03 Injection | SQL whitelist + blacklist + comment rejection; no ORM string concat | `internal/query/executor.go` |
| A04 Insecure Design | Least-privilege MySQL credential tiers; last-admin guard; credential zeroing | `pkg/core/credentials/`, `pkg/core/auth/service.go` |
| A05 Security Misconfiguration | Security headers middleware; CORS allow-list; pprof localhost-only | `internal/api/middleware/security.go` |
| A06 Vulnerable Components | Trivy CRITICAL/HIGH image scan on every build | `.github/workflows/ci.yml` |
| A07 Auth Failures | Constant-time comparisons; dummy bcrypt on user-not-found; token expiry | `internal/api/middleware/auth.go`, `pkg/core/auth/` |
| A08 Software Integrity | `go test -race` on every push; SQLC diff check | `.github/workflows/ci.yml`, `.gitlab-ci.yml` |
| A09 Logging Failures | Dual-write audit (PG + ring buffer); log injection sanitization | `pkg/core/audit/logger.go`, `internal/api/middleware/audit.go` |
| A10 SSRF | No outbound HTTP from user URLs; PMM address is admin-configured only | `internal/api/handlers/settings.go` |
