-- OIDC support: allow users to authenticate via Keycloak instead of a local
-- password. Key changes:
--   1. password_hash is now nullable — OIDC-provisioned users have no local password.
--   2. provider column tracks how the account was created ('local' or 'oidc').
--   3. external_id stores the stable Keycloak sub so the same account is found
--      across username changes on the IdP side.

ALTER TABLE dbctl_users ALTER COLUMN password_hash DROP NOT NULL;

ALTER TABLE dbctl_users
    ADD COLUMN IF NOT EXISTS provider    TEXT NOT NULL DEFAULT 'local',
    ADD COLUMN IF NOT EXISTS external_id TEXT;

-- One dbctl account per (provider, external_id) pair prevents duplicate provisioning.
CREATE UNIQUE INDEX idx_dbctl_users_oidc_id
    ON dbctl_users(provider, external_id)
    WHERE external_id IS NOT NULL;
