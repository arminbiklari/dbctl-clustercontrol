# Encryption

## Credentials at Rest — AES-256-GCM (store backend)

MySQL cluster passwords (replication user + management user) are encrypted with AES-256-GCM authenticated encryption before storage in PostgreSQL.

### Key Requirements

- **Size**: exactly 32 bytes (256 bits)
- **Format**: base64-encoded string
- **Source**: `credentials.encryption_key` config field (direct) or `DBCTL_ENCRYPTION_KEY` env var

Generate a key:
```bash
openssl rand -base64 32
# Example output: 5K7pQmX3rL9vN2wZ8tY1uA6bC4dE0fGh==
```

The key is validated at startup — dbctld refuses to start if the key decodes to anything other than 32 bytes.

### Encrypt Flow (`pkg/core/crypto/encryption.go`)

```
plaintext password
  │
  ├─ gcm.NonceSize() → 12 bytes (GCM standard)
  ├─ nonce ← crypto/rand.Read(12 bytes)   [fresh per encryption]
  ├─ ciphertext+tag ← gcm.Seal(nonce, nonce, plaintext, nil)
  │     Seal appends 16-byte authentication tag to ciphertext
  └─ return base64(nonce || ciphertext || tag)
```

The random nonce means the same plaintext produces a different ciphertext every time, preventing known-plaintext analysis.

### Decrypt Flow

```
stored base64 string
  │
  ├─ base64.Decode(stored)
  ├─ nonce ← first 12 bytes
  ├─ ciphertext+tag ← remaining bytes
  ├─ gcm.Open(nil, nonce, ciphertext+tag, nil)
  │     Open verifies authentication tag (constant-time) BEFORE decrypting
  │     → any tampering with stored bytes causes immediate failure
  └─ return plaintext
```

The authentication tag prevents ciphertext modification attacks — an attacker who can write to PostgreSQL cannot produce valid ciphertext without the key.

### Usage Locations

| What | Table | Column |
|---|---|---|
| MySQL replication user password | `clusters` | `encrypted_replication_password` |
| MySQL management user password | `clusters` | `encrypted_management_password` |
| PMM API password | `app_settings` | `pmm_encrypted_password` |

### Memory Safety

After decryption, plaintext passwords are passed as `[]byte` and zeroed after use:
```go
mgmtUser, mgmtPwd, err := creds.GetManagementPassword(ctx, cluster)
defer credentials.ZeroBytes(mgmtPwd)
```

Passwords are never serialized to JSON, never logged, and never appear in API responses.

### Limitations

- No built-in key rotation. To rotate: decrypt all stored passwords with the old key, re-encrypt with the new key, update the config.
- For automated key rotation, use Vault Transit Engine as the encryption backend (requires custom credential provider implementation).

---

## Dynamic Credentials — Vault Database Secret Engine (vault_db_engine backend)

When `credentials.backend = vault_db_engine`, MySQL passwords are never stored in PostgreSQL. Instead, ephemeral credentials are generated per-connection via HashiCorp Vault.

### Setup

```yaml
credentials:
  backend: "vault_db_engine"

vault:
  enabled: true
  address: "https://vault.example.com:8200"
  database:
    mount: "database"   # Vault mount path for the DB secret engine
```

See [vault.md](../vault.md) for full Vault role configuration.

### Authentication to Vault

Two methods, tried in order:

**AppRole (production-recommended)**:
```bash
export VAULT_ROLE_ID=<role-id>
export VAULT_SECRET_ID=<secret-id>
```
AppRole provides short-lived secret IDs that can be rotated without changing application config.

**Static token (fallback / development)**:
```bash
export VAULT_TOKEN=<token>
```
Used when AppRole env vars are not set.

If neither is set and `vault.enabled = true`, dbctld logs a warning and continues without Vault — clusters using `vault_db_engine` will fail to connect.

### Credential Generation Flow

```
credentials.Provider.GetManagementPassword(ctx, cluster)
  │
  └─ vaultDBProvider.get(ctx, cluster.Name, "management")
       │
       └─ vault.Client.GenerateCredentials(roleName)
            │
            GET /v1/database/creds/{cluster-name}-management
            │
            Response: {
              "username": "v-approle-dbctld-AbcXyz",
              "password": "A1B2C3D4...",
              "lease_id": "database/creds/...",
              "lease_duration": 3600
            }
```

Dynamic usernames are created in MySQL by Vault and dropped when the lease expires or is revoked.

### Lease Management

| Operation | When Used |
|---|---|
| `RenewLease(leaseID, incrementSeconds)` | Before lease TTL expires — extends the dynamic user's lifetime |
| `RevokeLease(leaseID)` | Immediate cleanup — drops the dynamic MySQL user |

### Connection Factory with Vault

When `vault_db_engine` is active, a **non-caching** `NodeClientFactory` is used. Each API request that needs a MySQL connection fetches fresh Vault credentials and opens a new connection. Connection pools are not reused across requests because the credentials change per lease.

This has a latency cost (Vault API call per MySQL operation) but eliminates the risk of long-lived MySQL credentials being compromised.

---

## JWT Signing (HS256)

Access tokens and refresh tokens are signed with HMAC-SHA256 using `server.jwt_secret`.

**Key requirements**:
- Set via `DBCTL_SERVER_JWT_SECRET`
- When empty: 32 random bytes generated at startup (sessions invalidated on restart)
- Production: persist a stable secret

**Algorithm pinning**: header `alg` field is checked to equal `HS256` before verification. Any other value (including `none`) is rejected.

**Verification**:
```go
// Recompute expected signature
expected := hmac.New(sha256.New, secret)
expected.Write([]byte(headerB64 + "." + payloadB64))
got := base64url.Decode(signatureB64)

// Constant-time comparison — no early exit on mismatch
if !subtle.ConstantTimeCompare(expected.Sum(nil), got) {
    return ErrInvalidToken
}
```

---

## Password Hashing (bcrypt)

User passwords are hashed with bcrypt at `DefaultCost` (cost factor 10, ~100ms per hash).

```go
// Hash at registration / password change
hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)

// Verify at login
err := bcrypt.CompareHashAndPassword(hash, []byte(password))
```

**Protections**:
- Minimum 12 characters enforced before hashing
- Maximum 72 bytes enforced before hashing (bcrypt silently truncates — we reject instead)
- Dummy hash computed on user-not-found path to prevent timing-based user enumeration
- All refresh tokens deleted when password changes (session revocation)
