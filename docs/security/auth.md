# Authentication & RBAC

## Authentication Methods

### 1. Bearer JWT (Interactive Users)

```
Authorization: Bearer <access-token>
```

Obtained via `POST /api/v1/auth/login`. Used by the React UI and CLI tooling.

**Token structure**:

```json
Header:  {"alg":"HS256","typ":"JWT"}
Payload: {
  "sub":      "alice",
  "role":     "dba",
  "clusters": ["prod","staging"],
  "iat":      1717000000,
  "exp":      1717000900
}
```

**Token lifetimes**:

- Access token: **15 minutes** (short TTL minimizes exposure window)
- Refresh token: **7 days** (stored as SHA256 hash in PostgreSQL, single-use)

**Algorithm pinning**: The `alg` header is validated against `HS256` before signature verification. Tokens with `alg=none` or any other algorithm are rejected (prevents algorithm-confusion attacks).

**Signature verification**: `crypto/subtle.ConstantTimeCompare` on recomputed HMAC-SHA256 — prevents timing oracle attacks.

### 2. X-API-Key (Machine / Automation)

```
X-API-Key: <key>
```

The key is set via `server.api_key` config or `DBCTL_SERVER_API_KEY`. Compared with `constant_time_compare`. API key access is treated as **admin** role with wildcard cluster access.

Use X-API-Key for:

- CI/CD pipelines
- Monitoring scripts
- Automation that doesn't need user-level access control

### 3. OIDC / SSO (Keycloak)

Enabled via `oidc.enabled: true`. Adds a "Login with SSO" button to the UI and two public endpoints:

```
GET /api/v1/auth/oidc/begin   → redirect to Keycloak
GET /api/v1/auth/oidc         → callback (redirect_uri)
```

**Flow** (OAuth2 authorization code + PKCE):

```
1. GET /auth/oidc/begin
   - Generate state (CSRF) + PKCE code_verifier
   - Store state:code_verifier in a short-lived (5-min) HttpOnly,
     SameSite=Lax cookie scoped to /api/v1/auth/oidc
   - 302 → Keycloak authorize URL (code_challenge = S256(verifier))

2. User authenticates at Keycloak

3. Keycloak 302 → /auth/oidc?code=...&state=...
   - Validate state vs cookie (crypto/subtle.ConstantTimeCompare)
   - Exchange code + code_verifier at the token endpoint (PKCE)
   - Verify the RS256 ID token against the realm JWKS:
       · alg pinned to RS256 (alg=none / HS confusion rejected)
       · iss, aud, exp validated
   - Map Keycloak roles → dbctl role (oidc.role_mappings)
   - Find-or-provision the dbctl user
   - Issue a normal dbctl session: HS256 access token + refresh cookie

4. 302 → / (SPA silent-refreshes and picks up the session)
```

After step 3 the OIDC user holds an ordinary dbctl session — the same HS256 access token and single-use refresh cookie as a local login. Keycloak tokens are never exposed to the browser.

**Auto-provisioning** (`oidc.auto_provision`): defaults to **false** (secure by default). When false, a dbctl account must be pre-created by an admin before SSO works — this prevents any member of the Keycloak realm from self-provisioning access. When true, the first SSO login creates an account with the mapped role (or `oidc.default_role`, default `viewer`) and an empty cluster ACL.

**SSO-only accounts and account linking**: An admin creates an SSO-only account by leaving the password blank (`POST /admin/users` with empty `password`). Such an account is stored with a NULL password hash, so **local password login always fails** — the user can only enter via SSO. On the user's first OIDC login, the account is *linked*: matched by username, its Keycloak `sub` is recorded as `external_id` and `provider` flips to `oidc`; subsequent logins match directly on `sub`.

Linking is deliberately restricted to **password-less** local accounts. A local account that has a real password is **never** auto-claimed by SSO, even on a username match. This closes an account-takeover vector: if Keycloak permits self-registration, an attacker could otherwise register a Keycloak username equal to an existing dbctl admin's and hijack that account on first SSO login. Requiring the target account to be explicitly password-less means linking only happens for accounts an admin provisioned *for* SSO.

**Role sync**: On every OIDC login the role mapped from the freshly-verified ID token is re-applied to the existing dbctl account. An IdP-side role change (upgrade or downgrade) therefore propagates on the user's next login instead of being frozen at provisioning time. Cluster ACLs are **not** overwritten — the IdP supplies none, so they remain admin-managed in dbctl.

**Deprovisioning caveat**: dbctl does not contact Keycloak on token refresh — `POST /auth/refresh` validates only against the local PostgreSQL token store and the `is_active` flag, re-issuing a fresh 7-day refresh token each time. Consequences when a user is removed in Keycloak:

- They cannot start a **new** SSO session (Keycloak refuses authentication, so the callback is never reached).
- An **existing** dbctl session keeps working until its refresh token expires, and a user who refreshes at least weekly can extend it indefinitely.
- Role downgrades only land on the next SSO login (above), not on refresh.

To fully revoke an OIDC user, an admin must disable the dbctl account (`PUT /admin/users/{id}` with `is_active: false`) — this deletes all their refresh tokens. Offboarding in the IdP **must** be paired with deactivation in dbctl.

---

## Login Flow

```
POST /api/v1/auth/login
  Body: {"username": "alice", "password": "..."}

1. Look up user by username
   - If not found: compute dummy bcrypt hash (prevents timing-based user enumeration)
   - Return 401 (indistinguishable from wrong password)

2. bcrypt.CompareHashAndPassword(storedHash, password)
   - Password minimum: 12 characters
   - Password maximum: 72 bytes (bcrypt cap; input >72 bytes rejected before hashing)
   - If mismatch: return 401

3. Check user.is_active — inactive users get 401

4. Generate access token (JWT HS256, 15-min TTL)
5. Generate refresh token (32 random bytes from crypto/rand)
6. Store SHA256(refresh_token) in PostgreSQL
7. Update user.last_login_at

Response:
  {"access_token": "eyJ..."}
  Set-Cookie: refresh_token=<token>; HttpOnly; SameSite=Strict; Path=/api/v1/auth
```

---

## Token Refresh Flow

```
POST /api/v1/auth/refresh
  Cookie: refresh_token=<token>

1. Hash the token: SHA256(token)
2. Look up hash in PostgreSQL — if not found: 401
3. Verify token is not expired (TTL stored alongside hash)
4. DELETE the hash (single-use — prevents replay)
5. Generate new access token
6. Generate new refresh token
7. Store new SHA256(refresh_token)

Response:
  {"access_token": "eyJ..."}
  Set-Cookie: refresh_token=<new-token>; HttpOnly; ...
```

Stolen refresh tokens can only be used once. When the legitimate user's next refresh fails (hash deleted), it signals a potential compromise.

---

## Session Revocation

Sessions are revoked (all refresh tokens deleted) when:

- User changes their password (`PUT /auth/me/password`)
- Admin deactivates the user (`PUT /admin/users/{id}` with `is_active: false`)
- Admin resets the user's password (`POST /admin/users/{id}/reset-password`)

---

## Bootstrap Admin

On first startup with an empty user table:

1. `BootstrapAdmin()` runs automatically
2. Creates user with username from `server.bootstrap_admin_username` (default: `admin`)
3. Generates 24-character random password via `crypto/rand`
4. Sets `must_change_password = true`
5. Logs password once: `INITIAL ADMIN PASSWORD for 'admin': <password>`

The generated password is never stored in plaintext. Only the bcrypt hash is persisted.

---

## RBAC

### Four Roles


| Role         | Description                                                                   |
| ------------ | ----------------------------------------------------------------------------- |
| **viewer**   | Read-only access to all accessible clusters                                   |
| **operator** | viewer + monitoring task control and low-risk collection triggers             |
| **dba**      | operator + ad-hoc query execution                                             |
| **admin**    | dba + all MySQL write workflows, cluster CRUD, credentials, users, settings   |


### Per-Route Enforcement

Routes are guarded with one of three middleware combinations:

```go
adminOnly := RBACMiddleware(RoleAdmin)
dbaUp     := RBACMiddleware(RoleDBA, RoleAdmin)
opUp      := RBACMiddleware(RoleOperator, RoleDBA, RoleAdmin)
// no RBAC middleware = any authenticated user (viewer+)
```

The RBAC middleware checks the role in the request context (set by the Authenticator middleware from the JWT claims or API key default). Returns `403 Forbidden` for insufficient role.

### Per-Cluster ACL

Each user has a `clusters` claim (`["prod","staging"]` or `["*"]` for all clusters).

`ClusterAccessMiddleware` runs on every route with a `{cluster}` path parameter:

```go
func ClusterAccessMiddleware(log *logger.Logger) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        // extract cluster from chi.URLParam(r, "cluster")
        // extract user from GetUser(r)
        // check: user.CanAccessCluster(cluster)
        // → 403 if not in user.Clusters and user.Clusters != ["*"]
    }
}
```

A user can be DBA on cluster A and viewer on cluster B by assigning them different role/cluster combinations (currently: role is global, clusters list controls access scope — admin can see all).

### Last Admin Guard

`DeleteUser` and `UpdateUser` (deactivate or demote) verify the operation would not leave zero active admin accounts:

```go
// Reject if: user is admin AND active AND this would be last one
if isLastActiveAdmin(ctx, user) {
    return domain.ErrLastAdmin
}
```

Returns `409 Conflict`. Prevents accidental lockout.

### Role Validation

`domain.ValidRole(r)` rejects any role string not in `{viewer, operator, dba, admin}`. This runs on user creation and update, preventing crafted requests from injecting undefined roles.

---

## Role Permission Matrix


| Endpoint Group                                                | viewer | operator | dba | admin |
| ------------------------------------------------------------- | ------ | -------- | --- | ----- |
| `GET /clusters`, `GET /clusters/{c}`                          | ✓      | ✓        | ✓   | ✓     |
| `GET /clusters/{c}/status`, `/metrics`                        | ✓      | ✓        | ✓   | ✓     |
| `GET /clusters/{c}/binlog/**`                                 | —      | —        | ✓   | ✓     |
| `GET /clusters/{c}/nodes/**` (read)                           | ✓      | ✓        | ✓   | ✓     |
| `GET /clusters/{c}/replication`                               | ✓      | ✓        | ✓   | ✓     |
| `GET /clusters/{c}/users/**` (read)                           | ✓      | ✓        | ✓   | ✓     |
| `GET /clusters/{c}/**/advisor`                                | —      | —        | ✓   | ✓     |
| `GET /clusters/{c}/**/slow-queries`, query analytics          | ✓      | ✓        | ✓   | ✓     |
| `GET /jobs`, `/audit/log`                                     | ✓      | ✓        | ✓   | ✓     |
| `DELETE /jobs`, `PUT/POST /jobs/scheduled/tasks/**`           | —      | ✓        | ✓   | ✓     |
| `POST /clusters/{c}/nodes/{n}/slow-queries/snapshot`          | —      | ✓        | ✓   | ✓     |
| `POST /clusters/{c}/replication/change-master`                | —      | —        | —   | ✓     |
| `POST /clusters/{c}/nodes/{n}/replication/stop/start/delay`   | —      | —        | —   | ✓     |
| `POST /clusters/{c}/nodes/{n}/action`                         | —      | —        | —   | ✓     |
| `POST /clusters/{c}/nodes/{n}/variables`                      | —      | —        | —   | ✓     |
| `POST /clusters/{c}/nodes/{n}/processlist/{id}/kill`          | —      | —        | —   | ✓     |
| `POST/PUT/DELETE /clusters/{c}/users/**`                      | —      | —        | —   | ✓     |
| `POST /clusters/{c}/nodes/{n}/query`                          | —      | —        | ✓   | ✓     |
| `POST /clusters`, `PUT /clusters/{c}`, `DELETE /clusters/{c}` | —      | —        | —   | ✓     |
| `POST/GET/PUT/DELETE /admin/users/**`                         | —      | —        | —   | ✓     |
| `PUT /clusters/{c}/credentials`                               | —      | —        | —   | ✓     |
| `PUT /admin/settings/**`                                      | —      | —        | —   | ✓     |
