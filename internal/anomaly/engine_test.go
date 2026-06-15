package anomaly

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// fakeSource is an in-memory Source for the detector tests.
type fakeSource struct {
	metrics      []*store.MetricsSample
	status       []*store.NodeStatusSample
	innodb       []*store.InnoDBSample
	serverConfig []byte
}

func (f *fakeSource) ListMetricsSamplesRange(_ context.Context, _, _ string, _ time.Time) ([]*store.MetricsSample, error) {
	return f.metrics, nil
}
func (f *fakeSource) ListNodeStatusSamplesRange(_ context.Context, _, _ string, _ time.Time) ([]*store.NodeStatusSample, error) {
	return f.status, nil
}
func (f *fakeSource) ListInnoDBSamplesRange(_ context.Context, _, _ string, _ time.Time) ([]*store.InnoDBSample, error) {
	return f.innodb, nil
}
func (f *fakeSource) ListMetricsHourly(_ context.Context, _, _ string, _ time.Time) ([]*store.MetricsHourlyBucket, error) {
	return nil, nil
}
func (f *fakeSource) GetServerConfig(_ context.Context, _, _ string) ([]byte, error) {
	return f.serverConfig, nil
}

// flatQPS builds a stable-baseline qps series ending at `end`, one sample/minute.
func flatQPS(end time.Time, n int, value, qps float64) []*store.MetricsSample {
	out := make([]*store.MetricsSample, n)
	for i := 0; i < n; i++ {
		v := qps
		out[i] = &store.MetricsSample{
			CapturedAt: end.Add(-time.Duration(n-1-i) * time.Minute),
			QPS:        &v,
		}
	}
	return out
}

func findEvent(events []Event, metric, kind string) (Event, bool) {
	for _, e := range events {
		if e.Metric == metric && e.Kind == kind {
			return e, true
		}
	}
	return Event{}, false
}

func eng(src Source, now time.Time) *Engine {
	return NewEngine(src, Config{BaselineDays: 14, Now: func() time.Time { return now }})
}

// TestNoAnomalyOnFlatSeries — a perfectly stable node must produce zero events.
func TestNoAnomalyOnFlatSeries(t *testing.T) {
	now := time.Now()
	src := &fakeSource{metrics: flatQPS(now, 120, 0, 200)}
	events, _ := eng(src, now).Scan(context.Background(), "c", "n")
	for _, e := range events {
		t.Errorf("unexpected anomaly on flat series: %+v", e)
	}
}

// TestQPSSpikeDetected — baseline ~200 qps, last 15 min jump to 2000 → spike.
func TestQPSSpikeDetected(t *testing.T) {
	now := time.Now()
	samples := flatQPS(now, 120, 0, 200)
	// Overwrite the last 15 samples (the recent window) with a big spike.
	for i := len(samples) - 15; i < len(samples); i++ {
		v := 2000.0
		samples[i].QPS = &v
	}
	src := &fakeSource{metrics: samples}
	events, _ := eng(src, now).Scan(context.Background(), "c", "n")

	ev, ok := findEvent(events, "qps", "spike")
	if !ok {
		t.Fatalf("expected qps spike, got %+v", events)
	}
	if ev.Severity != SevCritical {
		t.Errorf("severity = %q, want critical (score %.1f)", ev.Severity, ev.Score)
	}
	if ev.Observed < 1500 {
		t.Errorf("observed = %.0f, want ~2000", ev.Observed)
	}
}

// TestQPSDropDetected — qps collapses to near zero (stall/outage signal).
func TestQPSDropDetected(t *testing.T) {
	now := time.Now()
	samples := flatQPS(now, 120, 0, 500)
	for i := len(samples) - 15; i < len(samples); i++ {
		v := 1.0
		samples[i].QPS = &v
	}
	events, _ := eng(&fakeSource{metrics: samples}, now).Scan(context.Background(), "c", "n")
	if _, ok := findEvent(events, "qps", "drop"); !ok {
		t.Fatalf("expected qps drop, got %+v", events)
	}
}

// TestConnectionSaturationForecast — connections climbing toward max_connections.
func TestConnectionSaturationForecast(t *testing.T) {
	now := time.Now()
	n := 60
	var samples []*store.MetricsSample
	for i := 0; i < n; i++ {
		// linear climb 100 → 190 over the last hour; max_connections = 200.
		c := int64(100 + i)
		samples = append(samples, &store.MetricsSample{
			CapturedAt:       now.Add(-time.Duration(n-1-i) * time.Minute),
			ThreadsConnected: &c,
		})
	}
	cfg, _ := json.Marshal(map[string]any{"variables": map[string]string{"max_connections": "200"}})
	src := &fakeSource{metrics: samples, serverConfig: cfg}
	events, _ := eng(src, now).Scan(context.Background(), "c", "n")

	ev, ok := findEvent(events, "threads_connected", "saturation")
	if !ok {
		t.Fatalf("expected saturation event, got %+v", events)
	}
	if ev.Severity == "" {
		t.Error("saturation event missing severity")
	}
}

// TestReplicationLagTrend — seconds_behind climbing steadily on a replica.
func TestReplicationLagTrend(t *testing.T) {
	now := time.Now()
	n := 20
	var status []*store.NodeStatusSample
	for i := 0; i < n; i++ {
		lag := int64(i * 20) // +20s each minute
		status = append(status, &store.NodeStatusSample{
			CapturedAt:    now.Add(-time.Duration(n-1-i) * time.Minute),
			Reachable:     true,
			SecondsBehind: &lag,
		})
	}
	events, _ := eng(&fakeSource{status: status}, now).Scan(context.Background(), "c", "n")
	if _, ok := findEvent(events, "seconds_behind", "trend"); !ok {
		t.Fatalf("expected replication lag trend, got %+v", events)
	}
}

// TestReachabilityFlap — repeated unreachable polls in the window.
func TestReachabilityFlap(t *testing.T) {
	now := time.Now()
	n := 10
	var status []*store.NodeStatusSample
	for i := 0; i < n; i++ {
		status = append(status, &store.NodeStatusSample{
			CapturedAt: now.Add(-time.Duration(n-1-i) * time.Minute),
			Reachable:  i%2 == 0, // flapping
		})
	}
	events, _ := eng(&fakeSource{status: status}, now).Scan(context.Background(), "c", "n")
	if _, ok := findEvent(events, "reachable", "flap"); !ok {
		t.Fatalf("expected reachability flap, got %+v", events)
	}
}

// TestInsufficientHistoryNoEvents — too few points → no scoring, no false alarms.
func TestInsufficientHistoryNoEvents(t *testing.T) {
	now := time.Now()
	src := &fakeSource{metrics: flatQPS(now, 5, 0, 200)}
	events, _ := eng(src, now).Scan(context.Background(), "c", "n")
	if len(events) != 0 {
		t.Errorf("want no events with thin history, got %+v", events)
	}
}
