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

	out, newPrev := buildDigestRows(nil, current, meta)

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

	out, newPrev := buildDigestRows(prev, current, meta)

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

// TestBuildDigestRowsNoPrevSeedsAndSkips is the regression guard for the prod
// dump bug: a key with NO prev — even on a node that already has a baseline (e.g.
// a digest reappearing after eviction, or a by_user row churned by proxysql
// multiplexing) — carries the perf_schema lifetime-cumulative counter, NOT a
// single interval. It must seed the baseline and emit NOTHING. (Prod symptom: a
// single bucket = 431,280,531, the full statement/com/Execute counter.) The
// synthetic "(overflow)" key also covers Bug B's overflow folding flowing through.
func TestBuildDigestRowsNoPrevSeedsAndSkips(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now(), periodSec: 300}

	// Non-empty prev => node already initialized, but the current key is absent
	// from it (reappeared this cycle with a huge lifetime-cumulative value).
	prev := map[string]digestPrev{"old_digest": {queryCount: 5}}
	current := map[string]digestCurrent{
		overflowDigestKey: {digest: overflowDigestKey, queryCount: 431_280_531, queryTimeMs: 100, rowsExamined: 7},
	}

	out, newPrev := buildDigestRows(prev, current, meta)
	if len(out) != 0 {
		t.Fatalf("no-prev key must emit 0 rows (seed only), got %d (count=%d)", len(out), out[0].QueryCount)
	}
	if newPrev[overflowDigestKey].queryCount != 431_280_531 {
		t.Errorf("baseline not seeded for no-prev key: %d", newPrev[overflowDigestKey].queryCount)
	}
}

// TestBuildUserRowsNoPrevSeedsAndSkips is the per-user analogue — this is the path
// that produced the goldex_prod_user 862M inflation in prod.
func TestBuildUserRowsNoPrevSeedsAndSkips(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "node1", now: time.Now()}

	prev := map[string]userPrev{"old_user": {queryCount: 5}}
	current := map[string]userCurrent{"goldex_prod_user": {queryCount: 431_280_609, queryTimeMs: 10}}

	out, newPrev := buildUserRows(prev, current, meta)
	if len(out) != 0 {
		t.Fatalf("no-prev user must emit 0 rows (seed only), got %d (count=%d)", len(out), out[0].QueryCount)
	}
	if newPrev["goldex_prod_user"].queryCount != 431_280_609 {
		t.Errorf("baseline not seeded for no-prev user: %d", newPrev["goldex_prod_user"].queryCount)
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

	out, _ := buildDigestRows(prev, current, meta)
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

	out, newPrev := buildDigestRows(prev, current, meta)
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

	out, newPrev := buildUserRows(nil, current, meta)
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

	out, _ := buildUserRows(prev, current, meta)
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

// TestNormalizeSQL checks comment-stripping and whitespace collapse so prepared
// statements group stably across instances and cosmetic formatting.
func TestNormalizeSQL(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"/* ApplicationName=DBeaver */ SELECT  *\n FROM  t": "SELECT * FROM t",
		"  insert into\t`x` (a,b) values (?,?) ":            "insert into `x` (a,b) values (?,?)",
		"SELECT 1":                                          "SELECT 1",
	}
	for in, want := range cases {
		if got := normalizeSQL(in); got != want {
			t.Errorf("normalizeSQL(%q) = %q, want %q", in, got, want)
		}
	}
	// Identical statements with different whitespace must share a digest.
	if sqlDigest(normalizeSQL("SELECT  *  FROM t")) != sqlDigest(normalizeSQL("SELECT * FROM\nt")) {
		t.Error("whitespace-only differences must produce the same digest")
	}
	// Different statements must not collide.
	if sqlDigest("SELECT 1") == sqlDigest("SELECT 2") {
		t.Error("distinct statements must produce distinct digests")
	}
}

// TestAggregatePreparedRows verifies per-instance delta rows collapse into one row
// per (schema, digest): counts/time/rows summed, QueryTimeMax is the max, avg recomputed.
func TestAggregatePreparedRows(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "n1", now: time.Now(), periodSec: 300}
	sch := "arbitrage"
	d := sqlDigest("update deals set x = ?")
	// Two instances of the same statement plus one of a different statement.
	d2 := sqlDigest("select * from rate_logs where id = ?")
	rows := []*store.QueryDigestMetric{
		{Digest: d, SchemaName: &sch, QueryCount: 10, QueryTimeMs: 100, QueryTimeMax: 8, NoIndexUsed: 1},
		{Digest: d, SchemaName: &sch, QueryCount: 30, QueryTimeMs: 270, QueryTimeMax: 12, NoIndexUsed: 2},
		{Digest: d2, SchemaName: &sch, QueryCount: 5, QueryTimeMs: 50, QueryTimeMax: 20},
	}

	out := aggregatePreparedRows(rows, meta)
	if len(out) != 2 {
		t.Fatalf("expected 2 aggregated rows, got %d", len(out))
	}
	var deals *store.QueryDigestMetric
	for _, r := range out {
		if r.Digest == d {
			deals = r
		}
	}
	if deals == nil {
		t.Fatal("update-deals digest missing from aggregate")
	}
	if deals.QueryCount != 40 {
		t.Errorf("QueryCount = %d, want 40", deals.QueryCount)
	}
	if deals.QueryTimeMs != 370 {
		t.Errorf("QueryTimeMs = %f, want 370", deals.QueryTimeMs)
	}
	if deals.QueryTimeMax != 12 {
		t.Errorf("QueryTimeMax = %f, want 12 (max across instances)", deals.QueryTimeMax)
	}
	if deals.NoIndexUsed != 3 {
		t.Errorf("NoIndexUsed = %d, want 3", deals.NoIndexUsed)
	}
	if deals.QueryTimeAvg != 370.0/40.0 {
		t.Errorf("QueryTimeAvg = %f, want %f", deals.QueryTimeAvg, 370.0/40.0)
	}
}

// TestPreparedInstanceChurnNoInflation is the regression guard for the inflation
// bug: when one instance of a statement CLOSES (drops out of the snapshot) while
// another still runs, the total must reflect ONLY the live instance's real delta —
// NOT the whole cumulative sum re-emitted via the reset branch. This is what broke
// when the old code aggregated instances first and deltaed second.
func TestPreparedInstanceChurnNoInflation(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "n1", now: time.Now(), periodSec: 300}
	sch := "arbitrage"
	d := sqlDigest("update deals set x = ?")

	// Cycle 1 baseline: two instances of the same statement, each with big lifetime
	// cumulative counters (instances prepared long ago).
	prev := map[string]digestPrev{
		"100": {queryCount: 5_000_000},
		"200": {queryCount: 8_000_000},
	}
	// Cycle 2: instance 200 closed (gone). Instance 100 advanced by 7.
	current := map[string]digestCurrent{
		"100": {digest: d, schemaName: &sch, queryCount: 5_000_007},
	}

	instanceRows, newPrev := buildPreparedRows(prev, current, meta)
	out := aggregatePreparedRows(instanceRows, meta)

	if len(out) != 1 {
		t.Fatalf("expected 1 aggregated row, got %d", len(out))
	}
	if out[0].QueryCount != 7 {
		t.Errorf("QueryCount = %d, want 7 — closed instance must NOT dump its 8M cumulative", out[0].QueryCount)
	}
	// Closed instance's baseline must be pruned (newPrev built from current only).
	if _, ok := newPrev["200"]; ok {
		t.Error("closed instance 200 must be pruned from newPrev, not retained")
	}
}

// TestPreparedAddressReuseNoNegativeRows is the regression guard for the negative
// rows_sent/rows_examined bug. OBJECT_INSTANCE_BEGIN is a memory address; after an
// instance closes the address is reused by a NEW instance whose cumulative counters
// are unrelated to the previous occupant's. Here the reused instance's COUNT_EXECUTE
// happens to be HIGHER than the old baseline (positive count delta, so the old
// buildDigestRows reset guard did NOT fire) while its rows counters are LOWER — which
// previously produced negative deltas that summed to impossible negative ROWS values.
// buildPreparedRows must seed+skip the whole instance instead.
func TestPreparedAddressReuseNoNegativeRows(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "n1", now: time.Now(), periodSec: 300}
	sch := "arbitrage"
	d := sqlDigest("update deals set x = ?")

	// Baseline: address 100 held an old instance with large cumulative counters.
	prev := map[string]digestPrev{
		"100": {queryCount: 50, queryTimeMs: 500, rowsSent: 500, rowsExamined: 5000, rowsAffected: 50},
	}
	// Address 100 reused: count went UP (no reset trigger on count) but rows went DOWN.
	current := map[string]digestCurrent{
		"100": {digest: d, schemaName: &sch, queryCount: 55, queryTimeMs: 60, rowsSent: 20, rowsExamined: 200, rowsAffected: 2},
	}

	instanceRows, newPrev := buildPreparedRows(prev, current, meta)
	if len(instanceRows) != 0 {
		t.Fatalf("address-reuse instance must seed+skip (emit nothing), got %d rows", len(instanceRows))
	}
	out := aggregatePreparedRows(instanceRows, meta)
	if len(out) != 0 {
		t.Fatalf("no aggregated rows expected, got %d", len(out))
	}
	// Baseline re-seeded to the reused instance's current values.
	if newPrev["100"].rowsExamined != 200 {
		t.Errorf("newPrev rowsExamined = %d, want 200 (re-seeded to current)", newPrev["100"].rowsExamined)
	}
}

// TestPreparedWriteRowsSentStaysZero verifies a write statement (UPDATE/INSERT/DELETE),
// whose SUM_ROWS_SENT is always 0, emits RowsSent == 0 across clean intervals — never a
// negative or spurious value.
func TestPreparedWriteRowsSentStaysZero(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "n1", now: time.Now(), periodSec: 300}
	sch := "arbitrage"
	d := sqlDigest("update deals set status = ?")

	prev := map[string]digestPrev{
		"100": {queryCount: 1000, queryTimeMs: 2000, rowsSent: 0, rowsExamined: 1000, rowsAffected: 1000},
	}
	current := map[string]digestCurrent{
		"100": {digest: d, schemaName: &sch, queryCount: 1010, queryTimeMs: 2020, rowsSent: 0, rowsExamined: 1010, rowsAffected: 1010},
	}

	instanceRows, _ := buildPreparedRows(prev, current, meta)
	out := aggregatePreparedRows(instanceRows, meta)
	if len(out) != 1 {
		t.Fatalf("expected 1 aggregated row, got %d", len(out))
	}
	if out[0].RowsSent != 0 {
		t.Errorf("RowsSent = %d, want 0 for a write statement", out[0].RowsSent)
	}
	if out[0].RowsExamined != 10 {
		t.Errorf("RowsExamined = %d, want 10", out[0].RowsExamined)
	}
	if out[0].QueryCount != 10 {
		t.Errorf("QueryCount = %d, want 10", out[0].QueryCount)
	}
}

// TestBuildDigestRowsCompositeKey verifies the prepared-statement path: the map key
// may be a composite (schema\x00digest) but the emitted row carries the real digest
// from cur.digest, not the key — so different schemas keep their own buckets.
func TestBuildDigestRowsCompositeKey(t *testing.T) {
	t.Parallel()
	meta := rowMeta{clusterName: "cl", hostname: "n1", now: time.Now(), periodSec: 300}
	sch := "arbitrage"
	digest := sqlDigest("update deals set x = ?")
	key := sch + "\x00" + digest

	prev := map[string]digestPrev{key: {queryCount: 1000, queryTimeMs: 500}}
	cur := map[string]digestCurrent{key: {
		digest: digest, schemaName: &sch,
		queryCount: 1100, queryTimeMs: 560,
	}}

	out, _ := buildDigestRows(prev, cur, meta)
	if len(out) != 1 {
		t.Fatalf("expected 1 row, got %d", len(out))
	}
	if out[0].Digest != digest {
		t.Errorf("Digest = %q, want the real digest %q (not the composite key)", out[0].Digest, digest)
	}
	if out[0].SchemaName == nil || *out[0].SchemaName != sch {
		t.Errorf("SchemaName = %v, want %q", out[0].SchemaName, sch)
	}
	if out[0].QueryCount != 100 {
		t.Errorf("QueryCount = %d, want 100", out[0].QueryCount)
	}
}
