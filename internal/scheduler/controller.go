package scheduler

import (
	"context"
	"errors"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// Status values surfaced to the UI for the Tasks table.
const (
	StatusWaiting  = "waiting"
	StatusRunning  = "running"
	StatusDisabled = "disabled"
	StatusError    = "error"
)

// ListTasks returns every persisted task definition enriched with its latest run,
// next-run estimate, and a derived status. It powers the Scheduled Tasks table.
func (s *Scheduler) ListTasks(ctx context.Context) ([]*store.ScheduledTaskDefinition, error) {
	defs, err := s.repo.ListTaskDefinitions(ctx)
	if err != nil {
		return nil, err
	}

	// Latest run per task key.
	latest := map[string]*store.ScheduledRun{}
	if runs, err := s.repo.ListScheduledRuns(ctx, 1000); err == nil {
		for _, r := range runs {
			if _, seen := latest[r.ProbeKey]; !seen {
				latest[r.ProbeKey] = r
			}
		}
	}

	now := time.Now()
	for _, d := range defs {
		d.LastRun = latest[d.ProbeKey]
		d.Status = s.deriveStatus(d)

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

func (s *Scheduler) deriveStatus(d *store.ScheduledTaskDefinition) string {
	if !d.Enabled {
		return StatusDisabled
	}
	s.mu.Lock()
	running := s.running[d.ProbeKey]
	s.mu.Unlock()
	if running {
		return StatusRunning
	}
	if d.LastRun != nil && d.LastRun.Status == "failed" {
		return StatusError
	}
	return StatusWaiting
}

// UpdateTask persists schedule changes (enable/disable, interval). nil fields are
// left unchanged. Changes take effect on the scheduler's next loop iteration.
func (s *Scheduler) UpdateTask(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error {
	if _, ok := s.byKey[key]; !ok {
		return ErrUnknownTask
	}
	return s.repo.UpdateTaskDefinition(ctx, key, enabled, intervalSeconds)
}

// TriggerNow runs a task immediately in the background, regardless of its schedule
// (so manual-only tasks and disabled tasks can still be run on demand). It returns
// ErrTaskRunning if the task is already executing, and ErrUnknownTask if the key is
// not registered.
//
// Note: in a decoupled deployment the scheduler runs out-of-process from the HTTP
// API, so direct TriggerNow is unreachable from handlers — they use the store-backed
// trigger (RequestTaskTrigger) which this scheduler claims via pollTriggers.
func (s *Scheduler) TriggerNow(ctx context.Context, key string) error {
	if _, ok := s.byKey[key]; !ok {
		return ErrUnknownTask
	}
	return s.trigger(key)
}

// trigger launches a task in the background once, guarded so a task never runs
// concurrently with itself. Returns ErrTaskRunning when already executing.
func (s *Scheduler) trigger(key string) error {
	t, ok := s.byKey[key]
	if !ok {
		return ErrUnknownTask
	}

	s.mu.Lock()
	if s.running[key] {
		s.mu.Unlock()
		return ErrTaskRunning
	}
	s.running[key] = true
	s.mu.Unlock()

	go func() {
		// Detach from the request context so a returning HTTP handler does not
		// cancel the run; cap it so a stuck task cannot hold the guard forever.
		runCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		switch tt := t.(type) {
		case NodeCollector:
			s.runNodeCollectors(runCtx, []NodeCollector{tt})
			s.release(key)
		case Maintenance:
			s.runMaintenance(runCtx, tt)
			s.release(key)
		default:
			s.release(key)
		}
	}()
	return nil
}

// pollTriggers claims any cross-process "run now" requests and starts them.
// Called once per scheduler loop. Unknown or already-running tasks are skipped.
func (s *Scheduler) pollTriggers(ctx context.Context) {
	keys, err := s.repo.ClaimTriggeredTasks(ctx)
	if err != nil {
		s.log.Warn().Err(err).Msg("scheduler: claiming triggered tasks failed")
		return
	}
	for _, key := range keys {
		switch err := s.trigger(key); {
		case err == nil:
			s.log.Info().Str("task", key).Msg("scheduler: running on-demand trigger")
		case errors.Is(err, ErrTaskRunning):
			// Already running — the trigger is satisfied; nothing to do.
		case errors.Is(err, ErrUnknownTask):
			s.log.Warn().Str("task", key).Msg("scheduler: ignoring trigger for unknown task")
		}
	}
}
