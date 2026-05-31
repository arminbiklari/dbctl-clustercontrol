-- dbctld configuration schema
-- All DDL is idempotent (IF NOT EXISTS / IF EXISTS guards throughout).

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS clusters (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    name                VARCHAR(255) UNIQUE NOT NULL,
    instance_name       VARCHAR(255) NOT NULL DEFAULT '',
    mysql_port          INTEGER      NOT NULL DEFAULT 3306,
    replication_user    VARCHAR(255) NOT NULL DEFAULT 'infra-replication-user',
    management_user     VARCHAR(255) NOT NULL DEFAULT '',

    -- 'store' — credentials encrypted in this DB
    -- 'vault_db_engine' — Vault Database Secret Engine role names
    cred_backend        VARCHAR(20)  NOT NULL DEFAULT 'store',

    -- Vault DB SE role names (vault_db_engine backend)
    vault_db_repl_role  TEXT NOT NULL DEFAULT '',
    vault_db_mgmt_role  TEXT NOT NULL DEFAULT '',

    -- Encrypted credentials (store backend): nonce(12 bytes) || ciphertext
    repl_pwd_enc        BYTEA,
    mgmt_pwd_enc        BYTEA,

    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS cluster_nodes (
    id                      UUID    PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_id              UUID    NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    hostname                VARCHAR(255) NOT NULL,
    host                    VARCHAR(255) NOT NULL,
    port                    INTEGER NOT NULL DEFAULT 3306,
    ssh_port                INTEGER NOT NULL DEFAULT 22,
    proxysql_reader_weight  INTEGER NOT NULL DEFAULT 50,
    is_backup_node          BOOLEAN NOT NULL DEFAULT FALSE,
    is_data_node            BOOLEAN NOT NULL DEFAULT FALSE,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(cluster_id, hostname)
);
