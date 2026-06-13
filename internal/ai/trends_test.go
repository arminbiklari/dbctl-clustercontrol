package ai

import (
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

func i64p(n int64) *int64 { return &n }

// TestComputeTableTrends verifies growth-rate math on newest-first input and the
// schema ACL applied before aggregation.
func TestComputeTableTrends(t *testing.T) {
	now := time.Now()
	snaps := []*store.TableStatSnapshot{
		// sales.orders: 2 GiB now, 1 GiB four days ago → +256 MiB/day
		{SchemaName: "sales", TableName: "orders", CapturedAt: now,
			DataLength: i64p(2 << 30), IndexLength: i64p(0)},
		{SchemaName: "sales", TableName: "orders", CapturedAt: now.Add(-96 * time.Hour),
			DataLength: i64p(1 << 30), IndexLength: i64p(0)},
		// hr.salaries grows too but must be dropped by the filter.
		{SchemaName: "hr", TableName: "salaries", CapturedAt: now,
			DataLength: i64p(5 << 30), IndexLength: i64p(0)},
		{SchemaName: "hr", TableName: "salaries", CapturedAt: now.Add(-96 * time.Hour),
			DataLength: i64p(1 << 30), IndexLength: i64p(0)},
	}

	total, growth, top := computeTableTrends(snaps, func(s string) bool { return s == "sales" })
	if total != 2<<30 {
		t.Errorf("total = %d, want %d", total, int64(2<<30))
	}
	wantRate := int64(float64(1<<30) / 4)
	if growth < wantRate-1024 || growth > wantRate+1024 {
		t.Errorf("growth/day = %d, want ~%d", growth, wantRate)
	}
	if len(top) != 1 || top[0].Table != "sales.orders" {
		t.Fatalf("top growing = %+v, want only sales.orders", top)
	}

	// Single snapshot (no span) → no rate, but size still counted.
	total, growth, top = computeTableTrends(snaps[:1], nil)
	if total != 2<<30 || growth != 0 || len(top) != 0 {
		t.Errorf("single snapshot: total=%d growth=%d top=%v", total, growth, top)
	}
}

func TestAggregateSlowWindow(t *testing.T) {
	a, b := 100.0, 300.0
	w := aggregateSlowWindow([]*store.SlowQuerySnapshot{
		{Digest: "d1", ExecCount: i64p(10), AvgLatencyMs: &a},
		{Digest: "d1", ExecCount: i64p(5), AvgLatencyMs: &b},
		{Digest: "d2", ExecCount: i64p(2)},
	})
	if w.Digests != 2 {
		t.Errorf("digests = %d, want 2", w.Digests)
	}
	if w.TotalExec != 17 {
		t.Errorf("total exec = %d, want 17", w.TotalExec)
	}
	if w.AvgLatencyMs != 200 {
		t.Errorf("avg latency = %f, want 200", w.AvgLatencyMs)
	}
}
