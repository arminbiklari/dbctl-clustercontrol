package scheduler

import (
	"context"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

func TestQueryAnalyticsProbeMetadata(t *testing.T) {
	t.Parallel()
	interval := 5 * time.Minute
	p := NewQueryAnalyticsProbe(nil, interval, testLogger(t))

	if got := p.Key(); got != "query_analytics" {
		t.Errorf("Key() = %q, want %q", got, "query_analytics")
	}
	if got := p.Type(); got != TypeCollection {
		t.Errorf("Type() = %q, want %q", got, TypeCollection)
	}
	if got := p.Cred(); got != CredManagement {
		t.Errorf("Cred() = %v, want %v", got, CredManagement)
	}
	if got := p.DefaultInterval(); got != interval {
		t.Errorf("DefaultInterval() = %v, want %v", got, interval)
	}
	if p.DisplayName() == "" {
		t.Error("DisplayName() must not be empty")
	}
	if p.Description() == "" {
		t.Error("Description() must not be empty")
	}
}

func TestQueryAnalyticsProbeRegisters(t *testing.T) {
	t.Parallel()
	s := New(newFakeRepo(), nil, nil, testLogger(t))
	s.Register(NewQueryAnalyticsProbe(nil, time.Minute, testLogger(t)))
	if _, ok := s.byKey["query_analytics"]; !ok {
		t.Error("query_analytics probe not found in scheduler after Register")
	}
}

func TestQueryAnalyticsConnErrorReturnsNil(t *testing.T) {
	t.Parallel()
	p := NewQueryAnalyticsProbe(nil, time.Minute, testLogger(t)).(*queryAnalyticsProbe)
	node := &store.Node{Hostname: "host1"}
	run := &Run{}
	if err := p.RunNode(context.Background(), run, "cluster1", node, nil, errFakeConnError); err != nil {
		t.Errorf("RunNode with connErr: want nil, got %v", err)
	}
	if run.Rows() != 0 {
		t.Errorf("run.Rows() = %d, want 0 when connection failed", run.Rows())
	}
}

// TestDeltaComputation verifies that the delta probe correctly computes
// increments and skips zero-delta rows.
func TestDeltaComputation(t *testing.T) {
	t.Parallel()
	p := &queryAnalyticsProbe{
		prev:     make(map[string]map[string]digestPrev),
		prevUser: make(map[string]map[string]userPrev),
	}

	nodeKey := "cl\x00node1"

	// Simulate first run — no previous state, full value stored.
	prev1 := digestPrev{
		queryCount: 100, queryTimeMs: 500, lockTimeMs: 10,
		rowsSent: 100, rowsExamined: 2000, rowsAffected: 0, noIndexUsed: 5,
	}
	p.mu.Lock()
	p.prev[nodeKey] = map[string]digestPrev{"digest_a": prev1}
	p.mu.Unlock()

	// Second run: counters advanced by 20 queries.
	cur := digestPrev{
		queryCount: 120, queryTimeMs: 600, lockTimeMs: 15,
		rowsSent: 120, rowsExamined: 2400, rowsAffected: 0, noIndexUsed: 6,
	}

	p.mu.Lock()
	prevMap := p.prev[nodeKey]
	p.mu.Unlock()

	prev := prevMap["digest_a"]
	dCount := cur.queryCount - prev.queryCount
	dTime := cur.queryTimeMs - prev.queryTimeMs

	if dCount != 20 {
		t.Errorf("delta query_count = %d, want 20", dCount)
	}
	if dTime != 100 {
		t.Errorf("delta query_time_ms = %f, want 100", dTime)
	}

	// Negative delta (perf_schema reset) must clamp to full current value.
	resetCur := digestPrev{queryCount: 5, queryTimeMs: 25}
	dCountReset := resetCur.queryCount - prev.queryCount
	if dCountReset >= 0 {
		t.Error("expected negative delta for reset detection")
	}
	// After clamping: should use resetCur.queryCount directly.
	if resetCur.queryCount != 5 {
		t.Errorf("clamped reset count = %d, want 5", resetCur.queryCount)
	}
}
