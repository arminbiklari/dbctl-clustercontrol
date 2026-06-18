package jobs

import (
	"context"
	"encoding/json"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// storeAdapter implements Persister on top of a store.JobStore, translating
// between the jobs.Job domain type and the store's row-oriented API. All write
// operations are best-effort: errors are logged, never propagated, so a transient
// PostgreSQL failure can never break a live database operation.
type storeAdapter struct {
	js  store.JobStore
	log *logger.Logger
}

// NewStorePersister returns a Persister backed by a store.JobStore.
func NewStorePersister(js store.JobStore, log *logger.Logger) Persister {
	return &storeAdapter{js: js, log: log}
}

const persistTimeout = 5 * time.Second

func (a *storeAdapter) SaveJob(job *Job) {
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()
	if err := a.js.InsertJob(ctx, job.ID, job.Type, job.Cluster, job.StartedAt); err != nil {
		a.log.Warn().Err(err).Str("job", job.ID).Msg("persist job failed")
	}
}

func (a *storeAdapter) UpdateJob(job *Job) {
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()

	var resultJSON []byte
	if job.Result != nil {
		if b, err := json.Marshal(job.Result); err == nil {
			resultJSON = b
		}
	}
	if err := a.js.UpdateJob(ctx, job.ID, string(job.Status), job.Error, job.FinishedAt, resultJSON, job.UpdatedAt); err != nil {
		a.log.Warn().Err(err).Str("job", job.ID).Msg("persist job update failed")
	}
}

func (a *storeAdapter) SaveStep(jobID string, step Step) {
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()
	if err := a.js.AppendJobStep(ctx, jobID, step.Number, step.Name, step.Target, step.Status, step.Detail, step.Timestamp); err != nil {
		a.log.Warn().Err(err).Str("job", jobID).Msg("persist job step failed")
	}
}

func (a *storeAdapter) DeleteJob(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()
	if err := a.js.DeleteJob(ctx, id); err != nil {
		a.log.Warn().Err(err).Str("job", id).Msg("persist delete job failed")
	}
}

func (a *storeAdapter) LoadJobs(limit int) ([]*Job, error) {
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()

	rows, err := a.js.LoadJobs(ctx, limit)
	if err != nil {
		return nil, err
	}
	jobs := make([]*Job, 0, len(rows))
	for _, r := range rows {
		jobs = append(jobs, rowToJob(r))
	}
	return jobs, nil
}

func rowToJob(r *store.JobRow) *Job {
	j := &Job{
		ID:         r.ID,
		Type:       r.Type,
		Cluster:    r.Cluster,
		Status:     Status(r.Status),
		StartedAt:  r.StartedAt,
		UpdatedAt:  r.UpdatedAt,
		FinishedAt: r.FinishedAt,
	}
	if r.ErrorMsg != nil {
		j.Error = *r.ErrorMsg
	}
	if len(r.Result) > 0 {
		_ = json.Unmarshal(r.Result, &j.Result)
	}
	for _, s := range r.Steps {
		step := Step{
			Number:    s.Number,
			Name:      s.Name,
			Target:    s.Target,
			Status:    s.Status,
			Timestamp: s.Timestamp,
		}
		if s.Detail != nil {
			step.Detail = *s.Detail
		}
		j.Steps = append(j.Steps, step)
	}
	return j
}
