-- Reverse of 000020: restore a primary key on each table.
--
-- The original bare `(id)` primary key cannot be re-added once a table has been
-- promoted to a hypertable (the partition column must be part of any unique key),
-- so we restore a COMPOSITE primary key `(id, <time column>)` instead. This is
-- valid both on a promoted hypertable and on a still-flat table, making the down
-- migration safe regardless of whether MigrateTimescale ran. It does not
-- de-hypertable the tables — TimescaleDB conversion is one-way in practice.

ALTER TABLE query_digest_metrics  ADD PRIMARY KEY (id, collected_at);
ALTER TABLE query_user_metrics    ADD PRIMARY KEY (id, collected_at);
ALTER TABLE slow_query_snapshots  ADD PRIMARY KEY (id, snapshot_at);
ALTER TABLE table_stat_snapshots  ADD PRIMARY KEY (id, captured_at);
ALTER TABLE index_usage_snapshots ADD PRIMARY KEY (id, captured_at);
