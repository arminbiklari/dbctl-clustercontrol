package scheduler

import (
	"context"
	"testing"
	"time"
)

// TestCleanupTaskHypertableNoop confirms hypertable-backed cleanups no-op when
// TimescaleDB owns retention, and flat-table cleanups always run.
func TestCleanupTaskHypertableNoop(t *testing.T) {
	var called bool
	del := func(context.Context, time.Time) (int64, error) { called = true; return 0, nil }

	// Hypertable task with Timescale enabled → must not call deleteFn.
	hyper := &cleanupTask{key: "k", retentionDays: 30, deleteFn: del, hypertable: true, timescale: true}
	if err := hyper.Run(context.Background(), &Run{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if called {
		t.Error("hypertable cleanup must no-op when Timescale owns retention")
	}

	// Flat task → always runs.
	called = false
	flat := &cleanupTask{key: "k2", retentionDays: 30, deleteFn: del, hypertable: false, timescale: true}
	if err := flat.Run(context.Background(), &Run{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !called {
		t.Error("flat-table cleanup must always run")
	}
}
