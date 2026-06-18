-- name: InsertNodeStatusSample :exec
INSERT INTO node_status_samples
    (cluster_name, node_hostname, captured_at, reachable, role,
     is_master, server_version, seconds_behind, io_running, sql_running,
     gtid_executed, connect_error)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: LatestNodeStatusSamples :many
SELECT DISTINCT ON (node_hostname)
    cluster_name, node_hostname, captured_at, reachable, role,
    is_master, server_version, seconds_behind, io_running, sql_running,
    gtid_executed, connect_error
FROM node_status_samples
WHERE cluster_name = $1
ORDER BY node_hostname, captured_at DESC;

-- name: DeleteNodeStatusSamplesBefore :execrows
DELETE FROM node_status_samples WHERE captured_at < $1;

-- name: InsertMetricsSample :exec
INSERT INTO metrics_samples
    (cluster_name, node_hostname, captured_at, uptime,
     threads_connected, threads_running, questions, slow_queries, qps)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: LatestMetricsSamples :many
SELECT DISTINCT ON (node_hostname)
    cluster_name, node_hostname, captured_at, uptime,
    threads_connected, threads_running, questions, slow_queries, qps
FROM metrics_samples
WHERE cluster_name = $1
ORDER BY node_hostname, captured_at DESC;

-- name: DeleteMetricsSamplesBefore :execrows
DELETE FROM metrics_samples WHERE captured_at < $1;
