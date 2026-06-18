package scheduler

import (
	"context"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// TaskControlStore is the narrow store dependency the StoreController needs.
// The concrete store.ClusterRepo satisfies it.
type TaskControlStore interface {
	ListTaskDefinitions(ctx context.Context) ([]*store.ScheduledTaskDefinition, error)
	GetTaskDefinition(ctx context.Context, key string) (*store.ScheduledTaskDefinition, error)
	ListScheduledRuns(ctx context.Context, limit int) ([]*store.ScheduledRun, error)
	ListLatestScheduledRunsPerTask(ctx context.Context) ([]*store.ScheduledRun, error)
	UpdateTaskDefinition(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error
	RequestTaskTrigger(ctx context.Context, key string) error
}

// StoreController implements the API's task-control surface (handlers.TaskController)
// entirely through PostgreSQL, for the HTTP SERVER process where the scheduler runs
// out-of-process. List/Update operate on the shared task-definition table that the
// separate scheduler re-reads each loop; TriggerNow records a request the scheduler
// claims via pollTriggers.
//
// Status derivation here is store-only: it cannot observe the scheduler's in-memory
// "running" flag, so it infers a running task from a latest run that has no finish
// time. This matches what the operator sees in practice across processes.
type StoreController struct {
	repo TaskControlStore
}

// NewStoreController builds a cross-process task controller backed by the store.
func NewStoreController(repo TaskControlStore) *StoreController {
	return &StoreController{repo: repo}
}

// ListTasks returns task definitions enriched with latest run, next-run estimate,
// and a derived status — the same shape the in-process scheduler produces.
func (c *StoreController) ListTasks(ctx context.Context) ([]*store.ScheduledTaskDefinition, error) {
	defs, err := c.repo.ListTaskDefinitions(ctx)
	if err != nil {
		return nil, err
	}

	latest := map[string]*store.ScheduledRun{}
	if runs, err := c.repo.ListLatestScheduledRunsPerTask(ctx); err == nil {
		for _, r := range runs {
			latest[r.ProbeKey] = r
		}
	}

	now := time.Now()
	for _, d := range defs {
		d.LastRun = latest[d.ProbeKey]
		d.Status = storeDeriveStatus(d)

		interval := time.Duration(d.IntervalSeconds) * time.Second
		if d.Enabled && interval > 0 {
			next := now
			if d.LastRun != nil {
				next = d.LastRun.StartedAt.Add(interval)
			}
			d.NextRunAt = &next
		}
	}
	return defs, nil
}

// storeDeriveStatus infers task status from persisted state only (no in-memory flag).
func storeDeriveStatus(d *store.ScheduledTaskDefinition) string {
	if !d.Enabled {
		return StatusDisabled
	}
	if d.LastRun != nil {
		if d.LastRun.FinishedAt == nil {
			return StatusRunning
		}
		if d.LastRun.Status == "failed" {
			return StatusError
		}
	}
	return StatusWaiting
}

// UpdateTask persists schedule changes. The separate scheduler applies them on its
// next loop. Returns store.ErrNotFound when the key does not exist.
func (c *StoreController) UpdateTask(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error {
	if _, err := c.repo.GetTaskDefinition(ctx, key); err != nil {
		return err // store.ErrNotFound maps to 404 in the handler
	}
	return c.repo.UpdateTaskDefinition(ctx, key, enabled, intervalSeconds)
}

// TriggerNow records a cross-process run-now request the scheduler claims on its
// next loop. Returns store.ErrNotFound when the key does not exist.
func (c *StoreController) TriggerNow(ctx context.Context, key string) error {
	return c.repo.RequestTaskTrigger(ctx, key)
}
