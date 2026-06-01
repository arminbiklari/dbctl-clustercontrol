package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// JobStore persists async jobs and their steps to PostgreSQL. The pgClusterRepo
// satisfies this interface; the jobs package wraps it in an adapter so that the
// in-memory job manager can write through without importing the store types.
type JobStore interface {
	InsertJob(ctx context.Context, jobID, jobType, cluster string, startedAt time.Time) error
	UpdateJob(ctx context.Context, jobID, status, errorMsg string, finishedAt *time.Time, resultJSON []byte, updatedAt time.Time) error
	AppendJobStep(ctx context.Context, jobID string, stepNumber int, stepName, target, status, detail string, ts time.Time) error
	LoadJobs(ctx context.Context, limit int) ([]*JobRow, error)
	GetJob(ctx context.Context, jobID string) (*JobRow, error)
}

// NewJobStore returns a PostgreSQL-backed JobStore.
func NewJobStore(pool *Pool) JobStore { return &pgClusterRepo{pool: pool} }

// LoadJobs returns the most recent jobs (newest first) with their steps attached.
func (r *pgClusterRepo) LoadJobs(ctx context.Context, limit int) ([]*JobRow, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, job_type, cluster_name, status, started_at, updated_at, finished_at, error_msg, result, created_at
		FROM jobs
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}

	var jobs []*JobRow
	index := make(map[string]*JobRow)
	for rows.Next() {
		j := &JobRow{}
		if err := rows.Scan(&j.ID, &j.Type, &j.Cluster, &j.Status, &j.StartedAt, &j.UpdatedAt,
			&j.FinishedAt, &j.ErrorMsg, &j.Result, &j.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		jobs = append(jobs, j)
		index[j.ID] = j
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return jobs, nil
	}

	return jobs, r.attachSteps(ctx, index)
}

// GetJob returns a single job with its steps, or ErrNotFound.
func (r *pgClusterRepo) GetJob(ctx context.Context, jobID string) (*JobRow, error) {
	j := &JobRow{}
	err := r.pool.QueryRow(ctx, `
		SELECT id, job_type, cluster_name, status, started_at, updated_at, finished_at, error_msg, result, created_at
		FROM jobs WHERE id = $1
	`, jobID).Scan(&j.ID, &j.Type, &j.Cluster, &j.Status, &j.StartedAt, &j.UpdatedAt,
		&j.FinishedAt, &j.ErrorMsg, &j.Result, &j.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := r.attachSteps(ctx, map[string]*JobRow{j.ID: j}); err != nil {
		return nil, err
	}
	return j, nil
}

// attachSteps loads all steps for the given jobs and appends them in step order.
func (r *pgClusterRepo) attachSteps(ctx context.Context, index map[string]*JobRow) error {
	ids := make([]string, 0, len(index))
	for id := range index {
		ids = append(ids, id)
	}
	stepRows, err := r.pool.Query(ctx, `
		SELECT job_id, step_number, name, target, status, detail, ts
		FROM job_steps
		WHERE job_id = ANY($1)
		ORDER BY job_id, step_number
	`, ids)
	if err != nil {
		return err
	}
	defer stepRows.Close()

	for stepRows.Next() {
		var jobID string
		var s StepRow
		if err := stepRows.Scan(&jobID, &s.Number, &s.Name, &s.Target, &s.Status, &s.Detail, &s.Timestamp); err != nil {
			return err
		}
		if j, ok := index[jobID]; ok {
			j.Steps = append(j.Steps, s)
		}
	}
	return stepRows.Err()
}
