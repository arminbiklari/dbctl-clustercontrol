# Vault Database Secret Engine Setup Guide

This guide explains how to configure HashiCorp Vault's Database Secret Engine so dbctld can
generate **dynamic short-lived MySQL credentials** for each cluster, instead of using stored static passwords.

---

## Architecture

```
dbctld  ──── Vault Database Secret Engine ────▶  MySQL cluster
              (generates: username + password)
              (TTL: 1 hour, auto-revoked on expiry)
```

1. Vault authenticates to MySQL once (using a high-privilege "vault-admin" account).
2. When dbctld needs to connect to a cluster, it calls `vault read database/creds/{role}`.
3. Vault creates a new temporary MySQL user with the defined privileges.
4. dbctld uses those credentials for the single request, then the credentials expire.

---

## Prerequisites

- Vault server running and accessible (tested with: `https://localhost:8200`)
- A Vault token with permission to manage the `database` secrets engine
- A MySQL user with `CREATE USER`, `GRANT`, `DROP USER` privileges (the "vault-admin" account)

---

## Step 1: Enable Database Secrets Engine

```bash
export VAULT_ADDR="https://localhost:8200"
export VAULT_TOKEN="hvs.M6Duy6H47sXKpr3hxTC1a660"
export VAULT_SKIP_VERIFY=true  # for self-signed cert in dev

vault secrets enable database
```

---

## Step 2: Register a MySQL Cluster in Vault

Replace `HOST`, `PORT`, and credentials with your actual cluster values.

```bash
# Example: wallex staging cluster
vault write database/config/wallex-staging \
    plugin_name=mysql-database-plugin \
    connection_url="{{username}}:{{password}}@tcp(172.16.85.21:3306)/" \
    allowed_roles="dbctl-wallex-staging,dbctl-wallex-staging-mgmt" \
    username="vault-admin" \
    password="VAULT_ADMIN_MYSQL_PASSWORD"
```

> **Security note**: `vault-admin` credentials are stored inside Vault's encrypted storage.
> dbctld never sees them. Only Vault uses them to create/revoke dynamic users.

---

## Step 3: Create Vault Roles

### Replication role (for status checks, SHOW REPLICA STATUS, etc.)

```bash
vault write database/roles/dbctl-wallex-staging \
    db_name=wallex-staging \
    creation_statements="CREATE USER '{{name}}'@'%' IDENTIFIED BY '{{password}}' PASSWORD EXPIRE NEVER;
        GRANT REPLICATION SLAVE, REPLICATION CLIENT, PROCESS, SELECT, RELOAD ON *.* TO '{{name}}'@'%';
        FLUSH PRIVILEGES;" \
    revocation_statements="DROP USER IF EXISTS '{{name}}'@'%'; FLUSH PRIVILEGES;" \
    default_ttl=1h \
    max_ttl=24h
```

### Management role (for CREATE USER, GRANT, REVOKE — user management endpoints)

```bash
vault write database/roles/dbctl-wallex-staging-mgmt \
    db_name=wallex-staging \
    creation_statements="CREATE USER '{{name}}'@'%' IDENTIFIED BY '{{password}}' PASSWORD EXPIRE NEVER;
        GRANT ALL PRIVILEGES ON *.* TO '{{name}}'@'%' WITH GRANT OPTION;
        FLUSH PRIVILEGES;" \
    revocation_statements="DROP USER IF EXISTS '{{name}}'@'%'; FLUSH PRIVILEGES;" \
    default_ttl=1h \
    max_ttl=24h
```

---

## Step 4: Test Credential Generation

```bash
# Should return a temporary username + password
vault read database/creds/dbctl-wallex-staging
```

Expected output:
```
Key                Value
---                -----
lease_id           database/creds/dbctl-wallex-staging/aBcDeF123...
lease_duration     1h
lease_renewable    true
password           A1b-RandomPass-XyZ
username           v-token-dbctl-wal-AbCdEfGh
```

---

## Step 5: Configure dbctl Cluster to Use Vault DB Engine

### Via GUI

1. Open `http://localhost:8081` → click **Settings** (gear icon in sidebar)
2. Click **Edit** on your cluster (or create a new one)
3. Go to the **Credentials** tab
4. Select **Vault DB Engine (Recommended)**
5. Enter the role names:
   - **Vault DB Role (Replication)**: `dbctl-wallex-staging`
   - **Vault DB Role (Management)**: `dbctl-wallex-staging-mgmt`
6. Click **Save Credentials**
7. Click **Test Connection** — should show `"status": "ok"`

### Via API

```bash
curl -X PUT http://localhost:8081/api/v1/clusters/wallex_staging_db/credentials \
  -H "Content-Type: application/json" \
  -d '{
    "cred_backend": "vault_db_engine",
    "vault_db_repl_role": "dbctl-wallex-staging",
    "vault_db_mgmt_role": "dbctl-wallex-staging-mgmt"
  }'

# Test
curl http://localhost:8081/api/v1/clusters/wallex_staging_db/credentials/test
```

---

## Step 6: Configure dbctld to Connect to Vault

In `config.yaml`:

```yaml
vault:
  enabled: true
  address: "https://localhost:8200"
  tls_skip_verify: true   # set false in production with proper TLS
  auth:
    role_id_env_var: VAULT_ROLE_ID       # AppRole (preferred)
    secret_id_env_var: VAULT_SECRET_ID   # AppRole (preferred)
    token_env_var: VAULT_TOKEN           # token fallback

credentials:
  backend: vault_db_engine   # use Vault DB SE for all clusters
```

Set environment variables:

```bash
# Token auth (dev/quick):
export VAULT_TOKEN="hvs.M6Duy6H47sXKpr3hxTC1a660"

# AppRole auth (production — more secure):
export VAULT_ROLE_ID="<role-id>"
export VAULT_SECRET_ID="<secret-id>"
```

---

## AppRole Setup (Production Auth)

AppRole is more secure than a static token because:
- The secret-id can be wrapped and revoked independently
- The role-id is not a secret (can be in config files)
- Tokens are short-lived and auto-renewed

```bash
# Enable AppRole
vault auth enable approle

# Create policy
vault policy write dbctl - <<EOF
path "database/creds/dbctl-*" {
  capabilities = ["read"]
}
path "sys/leases/renew" {
  capabilities = ["update"]
}
path "sys/leases/revoke" {
  capabilities = ["update"]
}
EOF

# Create role
vault write auth/approle/role/dbctl \
    token_policies="dbctl" \
    token_ttl=1h \
    token_max_ttl=4h

# Get role-id (not secret, can go in config)
vault read auth/approle/role/dbctl/role-id

# Generate secret-id (keep this secret — treat like a password)
vault write -f auth/approle/role/dbctl/secret-id
```

Then:
```bash
export VAULT_ROLE_ID="<role-id from above>"
export VAULT_SECRET_ID="<secret-id from above>"
# Do NOT set VAULT_TOKEN when using AppRole
```

---

## Credential Flow During a Request

```
HTTP request arrives at dbctld
    ↓
Handler calls creds.GetReplicationPassword(ctx, cluster)
    ↓
VaultDBProvider calls vault.GetMySQLCreds(ctx, "dbctl-wallex-staging")
    ↓
Vault creates temp MySQL user: v-token-dbctl-wal-AbCdEfGh
    ↓
dbctld opens MySQL connection with temp credentials
    ↓
Operation executes
    ↓
Connection closed, []byte password zeroed in memory
    ↓
Vault expires the temp user after 1h (or on explicit revoke)
```

---

## Troubleshooting

### "vault DB SE GenerateCredentials role=... mount=..."
- Verify the role name in dbctld matches `vault write database/roles/<name>` exactly
- Check `vault read database/creds/<role>` works from CLI

### "connection_url uses strict isolation"
- Verify MySQL host/port in the `database/config` entry is reachable from Vault

### "permission denied" from Vault
- Check the token/AppRole has `database/creds/*` read permission

### "error reading database credentials"
- Verify the vault-admin MySQL user has `CREATE USER`, `GRANT`, `DROP USER` privileges
- Verify `allowed_roles` in `database/config` includes the role name you're using

---

## Mixed Backends

You can mix per-cluster:
- Cluster A: `cred_backend: vault_db_engine` (production)
- Cluster B: `cred_backend: store` (dev/testing)

The global `credentials.backend` in config.yaml sets the **default** for the
credential provider, but each cluster stores its own `cred_backend` value in
PostgreSQL. The provider routes per-cluster based on the cluster's stored value.

> **Note**: Even if global `credentials.backend: store`, a cluster with
> `cred_backend: vault_db_engine` will still use Vault for its credentials.
> The cluster-level setting takes precedence. (The current implementation
> uses the global provider — mixed backends require the global backend to
> support both types. For now, set the global to the most common backend
> you use across clusters.)

---

## Scheduler & scaling note (Vault backend)

The background scheduler reuses connection pools across cycles for the **store**
backend (pools are cached per `host:port|username`). With the **vault_db_engine**
backend the dynamic credentials rotate per request, so pools cannot be
username-cached — the scheduler opens a fresh connection pool per node per cycle.

The number of simultaneous node connections (and therefore simultaneous Vault
lease requests) per cycle is bounded by `collector.node_concurrency` (default 8).
Tune it down on Vault deployments with many clusters if you want to reduce lease
churn, or up to keep high-frequency probes within their interval on large fleets.

> A per-cluster lease-cache optimization (cache dynamic creds for a fraction of
> the lease TTL, with `RenewLease`/`RevokeLease`) is tracked as a follow-up and is
> not yet implemented.
