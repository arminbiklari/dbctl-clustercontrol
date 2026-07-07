package handlers

import (
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

func TestInsightBucketUsesMaxIntegerReplicaLag(t *testing.T) {
	b := &bucketAgg{ts: time.Unix(0, 0)}
	zero := int64(0)
	one := int64(1)

	b.addStatus(&store.NodeStatusSample{Reachable: true, SecondsBehind: &zero})
	b.addStatus(&store.NodeStatusSample{Reachable: true, SecondsBehind: &one})

	p := b.point()
	if p.ReplicaLag == nil {
		t.Fatal("replica lag missing")
	}
	if got := *p.ReplicaLag; got != 1 {
		t.Fatalf("replica lag = %v, want max integer 1", got)
	}
}

func TestInsightCounterDeltasClampReset(t *testing.T) {
	buckets := map[int64]*bucketAgg{
		0: {ts: time.Unix(0, 0), slowQueriesSum: 10, slowQueriesN: 1, rowsReadMax: floatPtr(100)},
		1: {ts: time.Unix(60, 0), slowQueriesSum: 15, slowQueriesN: 1, rowsReadMax: floatPtr(130)},
		2: {ts: time.Unix(120, 0), slowQueriesSum: 3, slowQueriesN: 1, rowsReadMax: floatPtr(20)},
	}

	deriveCounterDeltas(map[string]map[int64]*bucketAgg{"db-1": buckets})

	if buckets[0].slowQueriesDelta != nil {
		t.Fatalf("first bucket delta = %v, want nil", *buckets[0].slowQueriesDelta)
	}
	if got := *buckets[1].slowQueriesDelta; got != 5 {
		t.Fatalf("slow query delta = %v, want 5", got)
	}
	if got := *buckets[1].rowsReadDelta; got != 30 {
		t.Fatalf("rows read delta = %v, want 30", got)
	}
	if got := *buckets[2].slowQueriesDelta; got != 0 {
		t.Fatalf("reset slow query delta = %v, want clamp 0", got)
	}
	if got := *buckets[2].rowsReadDelta; got != 0 {
		t.Fatalf("reset rows read delta = %v, want clamp 0", got)
	}
}

func TestTableGrowthEmptyReason(t *testing.T) {
	if got := tableGrowthEmptyReason(nil, nil); got == "" {
		t.Fatal("empty coverage should explain missing samples")
	}
	if got := tableGrowthEmptyReason(nil, &store.TableGrowthInsightCoverage{SampleCount: 1, TableCount: 1}); got == "" {
		t.Fatal("single sample should explain growth needs two samples")
	}
	if got := tableGrowthEmptyReason(nil, &store.TableGrowthInsightCoverage{SampleCount: 4, TableCount: 2}); got == "" {
		t.Fatal("no positive growth should explain snapshots exist")
	}
	if got := tableGrowthEmptyReason([]*store.TableGrowthInsight{{ClusterName: "alpha"}}, &store.TableGrowthInsightCoverage{}); got != "" {
		t.Fatalf("rows present reason = %q, want empty", got)
	}
}

func floatPtr(v float64) *float64 {
	return &v
}
