package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

func TestStoreControllerListTasksStatus(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()

	// Three tasks exercising each derived status.
	_ = repo.SeedTaskDefinition(ctx, &store.ScheduledTaskDefinition{ProbeKey: "enabled_waiting", Enabled: true, IntervalSeconds: 60})
	_ = repo.SeedTaskDefinition(ctx, &store.ScheduledTaskDefinition{ProbeKey: "disabled", Enabled: false, IntervalSeconds: 60})
	_ = repo.SeedTaskDefinition(ctx, &store.ScheduledTaskDefinition{ProbeKey: "running", Enabled: true, IntervalSeconds: 60})

	// "running" has an in-progress run (no finished_at).
	id, _ := repo.StartScheduledRun(ctx, "running", time.Now())
	_ = id
	// "enabled_waiting" has a finished successful run.
	wid, _ := repo.StartScheduledRun(ctx, "enabled_waiting", time.Now().Add(-time.Minute))
	_ = repo.FinishScheduledRun(ctx, wid, "success", time.Now().Add(-30*time.Second), 1, 1, 10, "", "")

	c := NewStoreController(repo)
	defs, err := c.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}

	got := map[string]string{}
	for _, d := range defs {
		got[d.ProbeKey] = d.Status
	}
	if got["enabled_waiting"] != StatusWaiting {
		t.Errorf("enabled_waiting: want %q, got %q", StatusWaiting, got["enabled_waiting"])
	}
	if got["disabled"] != StatusDisabled {
		t.Errorf("disabled: want %q, got %q", StatusDisabled, got["disabled"])
	}
	if got["running"] != StatusRunning {
		t.Errorf("running: want %q, got %q", StatusRunning, got["running"])
	}
}

func TestStoreControllerUpdateTaskNotFound(t *testing.T) {
	repo := newFakeRepo()
	c := NewStoreController(repo)
	enabled := true
	if err := c.UpdateTask(context.Background(), "ghost", &enabled, nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("want store.ErrNotFound for unknown task, got %v", err)
	}
}

func TestStoreControllerTriggerNow(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()
	_ = repo.SeedTaskDefinition(ctx, &store.ScheduledTaskDefinition{ProbeKey: "cluster_poll", Enabled: true, IntervalSeconds: 60})

	c := NewStoreController(repo)
	if err := c.TriggerNow(ctx, "cluster_poll"); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}

	// The scheduler process would claim it on its next loop.
	claimed, err := repo.ClaimTriggeredTasks(ctx)
	if err != nil {
		t.Fatalf("ClaimTriggeredTasks: %v", err)
	}
	if len(claimed) != 1 || claimed[0] != "cluster_poll" {
		t.Errorf("want [cluster_poll] claimed, got %v", claimed)
	}
	// Second claim is empty — trigger consumed exactly once.
	if again, _ := repo.ClaimTriggeredTasks(ctx); len(again) != 0 {
		t.Errorf("trigger should be claimed once, got %v", again)
	}
}

func TestStoreControllerTriggerNowUnknown(t *testing.T) {
	repo := newFakeRepo()
	c := NewStoreController(repo)
	if err := c.TriggerNow(context.Background(), "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("want store.ErrNotFound, got %v", err)
	}
}
