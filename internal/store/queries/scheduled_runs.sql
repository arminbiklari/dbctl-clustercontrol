-- name: StartScheduledRun :one
INSERT INTO scheduled_job_runs (probe_key, started_at, status)
VALUES ($1, $2, 'running')
RETURNING id;

-- name: FinishScheduledRun :exec
UPDATE scheduled_job_runs
SET status        = $2,
    finished_at   = $3,
    clusters_seen = $4,
    nodes_seen    = $5,
    rows_written  = $6,
    error_msg     = $7
WHERE id = $1;

-- name: ListScheduledRuns :many
SELECT id, probe_key, started_at, finished_at, status,
       clusters_seen, nodes_seen, rows_written, error_msg
FROM scheduled_job_runs
ORDER BY started_at DESC
LIMIT $1;
