-- name: InsertTableStatSnapshot :exec
INSERT INTO table_stat_snapshots
    (cluster_name, node_hostname, schema_name, table_name, captured_at,
     engine, row_count, avg_row_length, data_length, index_length, data_free, auto_increment)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ListTableStatSnapshots :many
SELECT id, cluster_name, node_hostname, schema_name, table_name, captured_at,
       engine, row_count, avg_row_length, data_length, index_length, data_free, auto_increment
FROM table_stat_snapshots
WHERE cluster_name = $1
  AND node_hostname = $2
  AND ($3::text = '' OR schema_name = $3)
  AND ($4::text = '' OR table_name  = $4)
  AND captured_at >= $5
ORDER BY captured_at DESC;

-- name: DeleteTableStatSnapshotsBefore :execrows
DELETE FROM table_stat_snapshots WHERE captured_at < $1;
