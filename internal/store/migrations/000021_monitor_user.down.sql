ALTER TABLE clusters
    DROP COLUMN IF EXISTS monitor_user,
    DROP COLUMN IF EXISTS monitor_pwd_enc;
