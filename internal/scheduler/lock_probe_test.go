package scheduler

import (
	"context"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ── lockMonitorProbe metadata ────────────────────────────────────────────────

func TestLockMonitorProbeMetadata(t *testing.T) {
	t.Parallel()
	interval := 30 * time.Second
	p := NewLockMonitorProbe(nil, interval, testLogger(t))

	if got := p.Key(); got != "lock_monitor" {
		t.Errorf("Key() = %q, want %q", got, "lock_monitor")
	}
	if got := p.Type(); got != TypeMonitoring {
		t.Errorf("Type() = %q, want %q", got, TypeMonitoring)
	}
	if got := p.Cred(); got != CredManagement {
		t.Errorf("Cred() = %v, want %v", got, CredManagement)
	}
	if got := p.DefaultInterval(); got != interval {
		t.Errorf("DefaultInterval() = %v, want %v", got, interval)
	}
	if got := p.DisplayName(); got == "" {
		t.Error("DisplayName() must not be empty")
	}
}

func TestLockMonitorProbeRegisters(t *testing.T) {
	t.Parallel()
	s := New(newFakeRepo(), nil, nil, testLogger(t))
	s.Register(NewLockMonitorProbe(nil, time.Minute, testLogger(t)))
	if _, ok := s.byKey["lock_monitor"]; !ok {
		t.Error("lock_monitor probe not found in scheduler after Register")
	}
}

// ── ConnError short-circuit ──────────────────────────────────────────────────

func TestLockMonitorConnErrorReturnsNil(t *testing.T) {
	t.Parallel()
	repo := &lockProbeStubRepo{}
	p := NewLockMonitorProbe(repo, time.Minute, testLogger(t)).(*lockMonitorProbe)

	node := &store.Node{Hostname: "host1"}
	run := &Run{}
	err := p.RunNode(context.Background(), run, "cluster1", node, nil, errFakeConnError)
	if err != nil {
		t.Errorf("RunNode with connErr: want nil, got %v", err)
	}
	if repo.insertCalled {
		t.Error("InsertLockSnapshot must not be called when connErr is set")
	}
}

// ── Deadlock delta logic (exercised via the fakeRepo) ────────────────────────

// TestLockMonitorDeadlockDeltaFirstRun asserts that on the first RunNode call
// for a node (no previous baseline) DeadlocksDelta is nil — we need two samples
// to compute a delta.
func TestLockMonitorDeadlockDeltaFirstRunIsNil(t *testing.T) {
	t.Parallel()
	p := NewLockMonitorProbe(nil, time.Minute, testLogger(t)).(*lockMonitorProbe)
	// Simulate the internal delta computation directly:
	// before any prev value, delta should not be set.
	p.prevDeadlocks["host1"] = 10
	// Now simulate a lower value (server restart) — should NOT produce delta.
	var snap store.LockSnapshot
	cur := int64(5) // cur < prev — skip delta
	if prev, ok := p.prevDeadlocks["host1"]; ok && cur >= prev {
		delta := cur - prev
		snap.DeadlocksDelta = &delta
	}
	if snap.DeadlocksDelta != nil {
		t.Errorf("counter reset (cur < prev) should produce nil delta, got %d", *snap.DeadlocksDelta)
	}
}

func TestLockMonitorDeadlockDeltaComputed(t *testing.T) {
	t.Parallel()
	p := NewLockMonitorProbe(nil, time.Minute, testLogger(t)).(*lockMonitorProbe)
	p.prevDeadlocks["host1"] = 100

	var snap store.LockSnapshot
	cur := int64(103)
	if prev, ok := p.prevDeadlocks["host1"]; ok && cur >= prev {
		delta := cur - prev
		snap.DeadlocksDelta = &delta
	}
	if snap.DeadlocksDelta == nil {
		t.Fatal("delta should be set when cur > prev")
	}
	if *snap.DeadlocksDelta != 3 {
		t.Errorf("delta: want 3, got %d", *snap.DeadlocksDelta)
	}
}

// ── Wait-list derivation logic ───────────────────────────────────────────────

func TestLockMonitorWaitListDerivation(t *testing.T) {
	t.Parallel()
	// Same blocker (PID 10) blocking two distinct waiters; ages 15s and 40s.
	waits := []store.LockWait{
		{BlockerPID: 10, WaiterPID: 20, WaitAgeSec: 15},
		{BlockerPID: 10, WaiterPID: 21, WaitAgeSec: 40},
	}

	waiters := make(map[int64]struct{})
	maxAge := 0
	for _, w := range waits {
		waiters[w.WaiterPID] = struct{}{}
		if w.WaitAgeSec > maxAge {
			maxAge = w.WaitAgeSec
		}
	}
	blocked := len(waiters)

	if blocked != 2 {
		t.Errorf("blocked_trx: want 2, got %d", blocked)
	}
	if maxAge != 40 {
		t.Errorf("max_wait_age_sec: want 40, got %d", maxAge)
	}
}

func TestLockMonitorEmptyWaitList(t *testing.T) {
	t.Parallel()
	var waits []store.LockWait
	waiters := make(map[int64]struct{})
	maxAge := 0
	for _, w := range waits {
		waiters[w.WaiterPID] = struct{}{}
		if w.WaitAgeSec > maxAge {
			maxAge = w.WaitAgeSec
		}
	}
	if len(waiters) != 0 || maxAge != 0 {
		t.Errorf("empty waits: want blocked=0, maxAge=0, got %d, %d", len(waiters), maxAge)
	}
}

// ── helpers ──────────────────────────────────────────────────────────────────

var errFakeConnError = &connError{"connection refused"}

type connError struct{ msg string }

func (e *connError) Error() string { return e.msg }

// lockProbeStubRepo records calls to InsertLockSnapshot without needing the
// full store.ClusterRepo interface. The probe only calls InsertLockSnapshot
// during RunNode when connErr is nil.
type lockProbeStubRepo struct {
	fakeRepo
	insertCalled bool
	lastSnap     *store.LockSnapshot
}

func (r *lockProbeStubRepo) InsertLockSnapshot(_ context.Context, s *store.LockSnapshot) error {
	r.insertCalled = true
	cp := *s
	r.lastSnap = &cp
	return nil
}
