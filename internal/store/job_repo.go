package store

import (
	"context"
	"time"
)

// JobStore persists async jobs and their steps to PostgreSQL.
// pgClusterRepo satisfies this interface through the methods in cluster_repo.go.
type JobStore interface {
	InsertJob(ctx context.Context, jobID, jobType, cluster string, startedAt time.Time) error
	UpdateJob(ctx context.Context, jobID, status, errorMsg string, finishedAt *time.Time, resultJSON []byte, updatedAt time.Time) error
	AppendJobStep(ctx context.Context, jobID string, stepNumber int, stepName, target, status, detail string, ts time.Time) error
	LoadJobs(ctx context.Context, limit int) ([]*JobRow, error)
	GetJob(ctx context.Context, jobID string) (*JobRow, error)
	DeleteJob(ctx context.Context, jobID string) error
}

// NewJobStore returns a PostgreSQL-backed JobStore.
func NewJobStore(pool *Pool) JobStore { return &pgClusterRepo{pool: pool, q: newQueries(pool)} }
