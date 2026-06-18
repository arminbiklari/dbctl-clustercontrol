-- Phase 1: prepare time-series tables for TimescaleDB hypertable promotion.
--
-- create_hypertable() rejects a table whose UNIQUE/PRIMARY KEY does not include
-- the partition (time) column. Five tables were defined with a bare
-- `id BIGSERIAL PRIMARY KEY`:
--   * query_digest_metrics, query_user_metrics  — never added to timeseriesTables,
--     so they are still flat tables (the capacity bottleneck).
--   * slow_query_snapshots, table_stat_snapshots, index_usage_snapshots — already
--     listed in timeseriesTables, so create_hypertable has been FAILING silently
--     for them (the error is swallowed into TimescaleResult.Warnings) and they have
--     stayed flat in production.
--
-- The established convention in this schema is that hypertables carry NO primary
-- key (node_status_samples, metrics_samples, innodb_samples, lock_snapshots,
-- long_running_query_snapshots all have none). So we DROP the bare-id primary key
-- (the `id` column itself is kept — it is referenced by generated query code and
-- keeps a unique default via its sequence). Dropping a constraint is metadata-only:
-- instant even on the ~390M-row query_digest_metrics table, with no index rebuild.
--
-- Promotion to hypertable + compression + retention is done at runtime by
-- store.MigrateTimescale (timescale.go), which is conditional on the timescaledb
-- extension being present, so plain-PostgreSQL deployments are unaffected by this
-- migration beyond losing a redundant single-column PK.
--
-- Deploy note: create_hypertable(migrate_data => TRUE) rewrites existing rows into
-- chunks at first startup. For the two QAN tables (highest row count, delta data
-- regenerated every cycle) it is far faster to TRUNCATE them just before deploying
-- the new binary so promotion runs on empty tables; this also discards rows written
-- under the pre-fix probe semantics. That TRUNCATE is intentionally left to the
-- operator and is NOT performed here.

ALTER TABLE query_digest_metrics  DROP CONSTRAINT IF EXISTS query_digest_metrics_pkey;
ALTER TABLE query_user_metrics    DROP CONSTRAINT IF EXISTS query_user_metrics_pkey;
ALTER TABLE slow_query_snapshots  DROP CONSTRAINT IF EXISTS slow_query_snapshots_pkey;
ALTER TABLE table_stat_snapshots  DROP CONSTRAINT IF EXISTS table_stat_snapshots_pkey;
ALTER TABLE index_usage_snapshots DROP CONSTRAINT IF EXISTS index_usage_snapshots_pkey;
