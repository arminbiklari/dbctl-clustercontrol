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

// TestBuildDigestRowsFirstObservation verifies the restart/first-observation
// guard: when there is no previous baseline (probe just started or restarted),
// the cumulative perf_schema counter must NOT be emitted as a bucket. It would
// inject a multi-billion-row spike that dwarfs real per-cycle deltas. The cycle
// must emit nothing and only seed the baseline for the next cycle.
func TestBuildDigestRowsFirstObservation(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	// A digest that has been accumulating for weeks: 9.9 billion executions.
	current := map[string]digestCurrent{
		"digest_a": {digest: "digest_a", queryCount: 9_900_000_000, queryTimeMs: 1e12},
	}

	out, newPrev := buildDigestRows(nil, false, current, meta)

	if len(out) != 0 {
		t.Fatalf("cold start must emit 0 rows, got %d (count=%d)", len(out), out[0].QueryCount)
	}
	if got := newPrev["digest_a"].queryCount; got != 9_900_000_000 {
		t.Errorf("baseline not seeded: prev count = %d, want 9900000000", got)
	}
}

// TestBuildDigestRowsDelta verifies the steady-state path: the second cycle
// emits the increment, not the cumulative value.
func TestBuildDigestRowsDelta(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	prev := map[string]digestPrev{
		"digest_a": {queryCount: 100, queryTimeMs: 500, lockTimeMs: 10, rowsSent: 100, rowsExamined: 2000, noIndexUsed: 5},
	}
	current := map[string]digestCurrent{
		"digest_a": {digest: "digest_a", queryCount: 120, queryTimeMs: 600, lockTimeMs: 15, rowsSent: 120, rowsExamined: 2400, noIndexUsed: 6},
	}

	out, newPrev := buildDigestRows(prev, true, current, meta)

	if len(out) != 1 {
		t.Fatalf("expected 1 delta row, got %d", len(out))
	}
	r := out[0]
	if r.QueryCount != 20 {
		t.Errorf("QueryCount = %d, want 20", r.QueryCount)
	}
	if r.QueryTimeMs != 100 {
		t.Errorf("QueryTimeMs = %f, want 100", r.QueryTimeMs)
	}
	if r.RowsExamined != 400 {
		t.Errorf("RowsExamined = %d, want 400", r.RowsExamined)
	}
	if r.NoIndexUsed != 1 {
		t.Errorf("NoIndexUsed = %d, want 1", r.NoIndexUsed)
	}
	if newPrev["digest_a"].queryCount != 120 {
		t.Errorf("baseline = %d, want 120", newPrev["digest_a"].queryCount)
	}
}

// TestBuildDigestRowsNewKeyAfterInit verifies the Bug-D fix: once a node has a
// baseline (initialized==true), a digest that appears with no prev is genuinely
// new within this interval, so its full current value IS emitted as the delta.
// This is what keeps one-shot DDL and rare queries visible in QAN. The synthetic
// "(overflow)" key is used here to also cover Bug B's overflow folding flowing
// through the delta machinery unchanged.
func TestBuildDigestRowsNewKeyAfterInit(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	// Non-empty prev => node already initialized. The unrelated key need not appear
	// in current.
	prev := map[string]digestPrev{"old_digest": {queryCount: 5}}
	current := map[string]digestCurrent{
		overflowDigestKey: {digest: overflowDigestKey, queryCount: 42, queryTimeMs: 100, rowsExamined: 7},
	}

	out, newPrev := buildDigestRows(prev, true, current, meta)
	if len(out) != 1 {
		t.Fatalf("new key on initialized node must emit 1 row, got %d", len(out))
	}
	if out[0].Digest != overflowDigestKey {
		t.Errorf("Digest = %q, want %q", out[0].Digest, overflowDigestKey)
	}
	if out[0].QueryCount != 42 {
		t.Errorf("new-key QueryCount = %d, want full current 42", out[0].QueryCount)
	}
	if out[0].RowsExamined != 7 {
		t.Errorf("new-key RowsExamined = %d, want 7", out[0].RowsExamined)
	}
	if newPrev[overflowDigestKey].queryCount != 42 {
		t.Errorf("baseline not seeded for new key: %d", newPrev[overflowDigestKey].queryCount)
	}
}

// TestBuildUserRowsNewKeyAfterInit is the per-user analogue of the Bug-D fix.
func TestBuildUserRowsNewKeyAfterInit(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now()}

	prev := map[string]userPrev{"old_user": {queryCount: 5}}
	current := map[string]userCurrent{"new_user": {queryCount: 99, queryTimeMs: 10}}

	out, _ := buildUserRows(prev, true, current, meta)
	if len(out) != 1 {
		t.Fatalf("new user on initialized node must emit 1 row, got %d", len(out))
	}
	if out[0].QueryCount != 99 {
		t.Errorf("new-user QueryCount = %d, want full current 99", out[0].QueryCount)
	}
}

// TestBuildDigestRowsReset verifies that a negative delta (perf_schema reset on
// MySQL restart) emits the full post-reset current value rather than being dropped.
func TestBuildDigestRowsReset(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	prev := map[string]digestPrev{"digest_a": {queryCount: 1000, queryTimeMs: 5000}}
	current := map[string]digestCurrent{
		"digest_a": {digest: "digest_a", queryCount: 5, queryTimeMs: 25},
	}

	out, _ := buildDigestRows(prev, true, current, meta)
	if len(out) != 1 {
		t.Fatalf("reset must emit 1 row, got %d", len(out))
	}
	if out[0].QueryCount != 5 {
		t.Errorf("reset QueryCount = %d, want full current 5", out[0].QueryCount)
	}
}

// TestBuildDigestRowsZeroDelta verifies idle digests (no new executions) refresh
// the baseline but emit nothing.
func TestBuildDigestRowsZeroDelta(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	prev := map[string]digestPrev{"digest_a": {queryCount: 100, queryTimeMs: 500}}
	current := map[string]digestCurrent{"digest_a": {digest: "digest_a", queryCount: 100, queryTimeMs: 500}}

	out, newPrev := buildDigestRows(prev, true, current, meta)
	if len(out) != 0 {
		t.Fatalf("zero delta must emit 0 rows, got %d", len(out))
	}
	if _, ok := newPrev["digest_a"]; !ok {
		t.Error("zero-delta baseline must still be retained")
	}
}

// TestBuildUserRowsFirstObservation is the per-user analogue of the digest guard:
// the cumulative-since-server-start counter must not be emitted on first sight.
// This is the dominant source of the user-tab count inflation (was ~88% of totals).
func TestBuildUserRowsFirstObservation(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now()}

	current := map[string]userCurrent{
		"exchange-backend": {queryCount: 4_158_467_519, queryTimeMs: 9e11},
	}

	out, newPrev := buildUserRows(nil, false, current, meta)
	if len(out) != 0 {
		t.Fatalf("cold start must emit 0 rows, got %d (count=%d)", len(out), out[0].QueryCount)
	}
	if newPrev["exchange-backend"].queryCount != 4_158_467_519 {
		t.Errorf("baseline not seeded: %d", newPrev["exchange-backend"].queryCount)
	}
}

// TestEffectivePeriodSec verifies the bucket width reflects the TRUE elapsed gap
// between observations, not the static interval — so a late cycle (cadence drift)
// is labelled with its real span and delta/period rates stay correct.
func TestEffectivePeriodSec(t *testing.T) {
	t.Parallel()
	now := time.Now()

	// Cold start (no prior observation): fall back to the configured interval.
	if got := effectivePeriodSec(time.Time{}, false, now, 300); got != 300 {
		t.Errorf("cold start: got %d, want 300", got)
	}
	// On-time cycle: ~300s elapsed → 300.
	if got := effectivePeriodSec(now.Add(-300*time.Second), true, now, 300); got != 300 {
		t.Errorf("on-time: got %d, want 300", got)
	}
	// Late cycle: 480s actually elapsed → 480, NOT the 300 nominal.
	if got := effectivePeriodSec(now.Add(-480*time.Second), true, now, 300); got != 480 {
		t.Errorf("late cycle: got %d, want 480", got)
	}
	// Clock skew / non-positive gap: fall back to interval.
	if got := effectivePeriodSec(now.Add(1*time.Second), true, now, 300); got != 300 {
		t.Errorf("skew: got %d, want 300", got)
	}
	// Zero fallback is normalised to 300.
	if got := effectivePeriodSec(time.Time{}, false, now, 0); got != 300 {
		t.Errorf("zero fallback: got %d, want 300", got)
	}
}

// TestBuildUserRowsDelta verifies the steady-state per-user increment.
func TestBuildUserRowsDelta(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now()}

	prev := map[string]userPrev{"u": {queryCount: 1000, queryTimeMs: 200, rowsExamined: 50}}
	current := map[string]userCurrent{"u": {queryCount: 1007, queryTimeMs: 210, rowsExamined: 90}}

	out, _ := buildUserRows(prev, true, current, meta)
	if len(out) != 1 {
		t.Fatalf("expected 1 row, got %d", len(out))
	}
	if out[0].QueryCount != 7 {
		t.Errorf("QueryCount = %d, want 7", out[0].QueryCount)
	}
	if out[0].RowsExamined != 40 {
		t.Errorf("RowsExamined = %d, want 40", out[0].RowsExamined)
	}
}
