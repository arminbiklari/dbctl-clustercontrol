-- name: InsertSlowQuerySnapshot :exec
INSERT INTO slow_query_snapshots
    (cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
     exec_count, total_latency_ms, avg_latency_ms, max_latency_ms,
     avg_rows_examined, avg_rows_sent, sum_no_index_used, sum_no_good_index_used)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: ListSlowQuerySnapshots :many
SELECT id, cluster_name, node_hostname, snapshot_at, digest, schema_name, query_sample,
       exec_count, total_latency_ms, avg_latency_ms, max_latency_ms,
       avg_rows_examined, avg_rows_sent, sum_no_index_used, sum_no_good_index_used
FROM slow_query_snapshots
WHERE cluster_name = $1
  AND node_hostname = $2
  AND snapshot_at >= $3
ORDER BY snapshot_at DESC;

-- name: DeleteSlowQuerySnapshotsBefore :execrows
DELETE FROM slow_query_snapshots WHERE snapshot_at < $1;
