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

-- Persist jobs and steps across daemon restarts
CREATE TABLE IF NOT EXISTS jobs (
    id                  TEXT        PRIMARY KEY,
    job_type            VARCHAR(50) NOT NULL,
    cluster_name        VARCHAR(255) NOT NULL,
    status              VARCHAR(20) NOT NULL DEFAULT 'pending',
    started_at          TIMESTAMPTZ,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at         TIMESTAMPTZ,
    error_msg           TEXT,
    result              JSONB,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_jobs_cluster ON jobs(cluster_name, created_at DESC);

CREATE TABLE IF NOT EXISTS job_steps (
    id                  BIGSERIAL   PRIMARY KEY,
    job_id              TEXT        NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    step_number         INTEGER     NOT NULL,
    name                VARCHAR(255) NOT NULL,
    target              VARCHAR(255) NOT NULL DEFAULT '',
    status              VARCHAR(20) NOT NULL,
    detail              TEXT,
    ts                  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_job_steps_job ON job_steps(job_id, step_number);

-- Audit trail for every SET GLOBAL variable change
CREATE TABLE IF NOT EXISTS variable_changes (
    id                  BIGSERIAL   PRIMARY KEY,
    cluster_name        VARCHAR(255) NOT NULL,
    node_hostname       VARCHAR(255) NOT NULL,
    variable_name       VARCHAR(255) NOT NULL,
    old_value           TEXT,
    new_value           TEXT        NOT NULL,
    changed_by          VARCHAR(255) NOT NULL DEFAULT 'system',
    changed_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_varchange_cluster ON variable_changes(cluster_name, node_hostname, changed_at DESC);

-- Periodic slow-query digest snapshots from performance_schema for trend analysis
CREATE TABLE IF NOT EXISTS slow_query_snapshots (
    id                  BIGSERIAL   PRIMARY KEY,
    cluster_name        VARCHAR(255) NOT NULL,
    node_hostname       VARCHAR(255) NOT NULL,
    snapshot_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    digest              VARCHAR(64) NOT NULL,
    schema_name         VARCHAR(255),
    query_sample        TEXT,
    exec_count          BIGINT,
    total_latency_ms    DOUBLE PRECISION,
    avg_latency_ms      DOUBLE PRECISION,
    max_latency_ms      DOUBLE PRECISION,
    avg_rows_examined   DOUBLE PRECISION,
    avg_rows_sent       DOUBLE PRECISION
);
CREATE INDEX IF NOT EXISTS idx_sqsnap_cluster ON slow_query_snapshots(cluster_name, node_hostname, snapshot_at DESC);
