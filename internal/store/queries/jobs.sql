-- name: InsertJob :exec
INSERT INTO jobs (id, job_type, cluster_name, status, started_at, updated_at)
VALUES ($1, $2, $3, $4, $5, NOW());

-- name: UpdateJob :exec
UPDATE jobs
SET status      = $2,
    error_msg   = $3,
    finished_at = $4,
    result      = $5,
    updated_at  = $6
WHERE id = $1;

-- name: AppendJobStep :exec
INSERT INTO job_steps (job_id, step_number, name, target, status, detail, ts)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: LoadJobs :many
SELECT id, job_type, cluster_name, status, started_at, updated_at,
       finished_at, error_msg, result, created_at
FROM jobs
ORDER BY created_at DESC
LIMIT $1;

-- name: GetJob :one
SELECT id, job_type, cluster_name, status, started_at, updated_at,
       finished_at, error_msg, result, created_at
FROM jobs
WHERE id = $1;

-- name: LoadJobSteps :many
SELECT job_id, step_number, name, target, status, detail, ts
FROM job_steps
WHERE job_id = ANY($1::text[])
ORDER BY job_id, step_number;
