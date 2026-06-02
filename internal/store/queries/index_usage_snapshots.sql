-- name: InsertIndexUsageSnapshot :exec
INSERT INTO index_usage_snapshots
    (cluster_name, node_hostname, schema_name, table_name, index_name,
     captured_at, rows_read, rows_inserted, rows_updated, rows_deleted)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListIndexUsageSnapshots :many
SELECT id, cluster_name, node_hostname, schema_name, table_name, index_name,
       captured_at, rows_read, rows_inserted, rows_updated, rows_deleted
FROM index_usage_snapshots
WHERE cluster_name = $1
  AND node_hostname = $2
  AND ($3::text = '' OR schema_name = $3)
  AND ($4::text = '' OR table_name  = $4)
  AND captured_at >= $5
ORDER BY captured_at DESC;

-- name: DeleteIndexUsageSnapshotsBefore :execrows
DELETE FROM index_usage_snapshots WHERE captured_at < $1;
