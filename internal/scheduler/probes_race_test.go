package scheduler

import (
	"sync"
	"testing"
	"time"
)

// TestClusterPollQPSDeltaConcurrent reproduces the concurrent-map-write panic the
// scheduler hit (probes.go RunNode writes prevQueries/prevAt from per-node
// goroutines). Run with -race to catch regressions.
func TestClusterPollQPSDeltaConcurrent(t *testing.T) {
	p := NewClusterPollProbe(nil, time.Minute, testLogger(t)).(*clusterPollProbe)

	const goroutines = 16
	const iterations = 200
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := "cluster/host" + string(rune('A'+id%4)) // a few shared keys → real contention
			base := time.Now()
			for i := 0; i < iterations; i++ {
				p.qpsDelta(key, int64(i*10), base.Add(time.Duration(i)*time.Second))
			}
		}(g)
	}
	wg.Wait()
}

// TestLockMonitorDeadlockDeltaConcurrent guards the same pattern on lockMonitorProbe.
func TestLockMonitorDeadlockDeltaConcurrent(t *testing.T) {
	p := NewLockMonitorProbe(nil, time.Minute, testLogger(t)).(*lockMonitorProbe)

	const goroutines = 16
	const iterations = 200
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := "cluster/host" + string(rune('A'+id%4))
			for i := 0; i < iterations; i++ {
				p.deadlockDelta(key, int64(i))
			}
		}(g)
	}
	wg.Wait()
}

// TestQPSDeltaValue checks the delta math on a single key (sequential).
func TestQPSDeltaValue(t *testing.T) {
	p := NewClusterPollProbe(nil, time.Minute, testLogger(t)).(*clusterPollProbe)
	t0 := time.Now()
	if got := p.qpsDelta("c/h", 1000, t0); got != nil {
		t.Errorf("first sample should have no QPS, got %v", *got)
	}
	got := p.qpsDelta("c/h", 1100, t0.Add(10*time.Second))
	if got == nil || *got != 10 {
		t.Errorf("qps = %v, want 10", got)
	}
	// Counter reset (cur < prev) → no value, but state updates.
	if got := p.qpsDelta("c/h", 5, t0.Add(20*time.Second)); got != nil {
		t.Errorf("counter reset should yield nil, got %v", *got)
	}
}
