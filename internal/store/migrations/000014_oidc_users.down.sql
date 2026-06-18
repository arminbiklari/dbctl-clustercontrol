DROP INDEX IF EXISTS idx_dbctl_users_oidc_id;

ALTER TABLE dbctl_users DROP COLUMN IF EXISTS external_id;
ALTER TABLE dbctl_users DROP COLUMN IF EXISTS provider;

-- Restore NOT NULL. Any OIDC users with a NULL hash will block this step —
-- remove them first: DELETE FROM dbctl_users WHERE password_hash IS NULL;
UPDATE dbctl_users SET password_hash = '' WHERE password_hash IS NULL;
ALTER TABLE dbctl_users ALTER COLUMN password_hash SET NOT NULL;
