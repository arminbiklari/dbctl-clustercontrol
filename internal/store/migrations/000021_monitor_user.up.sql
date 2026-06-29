-- Adds a dedicated monitoring user credential tier.
-- The monitor_user has SELECT on performance_schema/information_schema + PROCESS +
-- REPLICATION CLIENT — enough for all probes and read-only handlers, but NOT
-- SUPER/SYSTEM_VARIABLES_ADMIN/REPLICATION_SLAVE_ADMIN/CREATE USER/GRANT OPTION.
-- When monitor_user is empty the application falls back to management_user.
ALTER TABLE clusters
    ADD COLUMN IF NOT EXISTS monitor_user    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS monitor_pwd_enc BYTEA;
