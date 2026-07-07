package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

type reportTestRepo struct {
	store.ClusterRepo
	clusters  map[string]*store.Cluster
	listErr   error
	status    []*store.NodeStatusSample
	metrics   []*store.MetricsSample
	anomalies []*store.AnomalyEvent
	runs      []*store.ScheduledRun
	reports   []*store.Report
}

func (r *reportTestRepo) List(context.Context) ([]*store.ClusterSummary, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	out := make([]*store.ClusterSummary, 0, len(r.clusters))
	for _, c := range r.clusters {
		out = append(out, &store.ClusterSummary{Name: c.Name, NodeCount: len(c.Nodes)})
	}
	return out, nil
}

func (r *reportTestRepo) Get(_ context.Context, name string) (*store.Cluster, error) {
	if c, ok := r.clusters[name]; ok {
		return c, nil
	}
	return nil, store.ErrNotFound
}

func (r *reportTestRepo) InsertReport(_ context.Context, rep *store.Report) (int64, error) {
	rep.ID = int64(len(r.reports) + 1)
	cp := *rep
	cp.Payload = append([]byte(nil), rep.Payload...)
	r.reports = append(r.reports, &cp)
	return rep.ID, nil
}

func (r *reportTestRepo) ListClusterNodeStatusSamplesRange(_ context.Context, clusterName string, since time.Time) ([]*store.NodeStatusSample, error) {
	var out []*store.NodeStatusSample
	for _, s := range r.status {
		if s.ClusterName == clusterName && !s.CapturedAt.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *reportTestRepo) ListClusterMetricsSamplesRange(_ context.Context, clusterName string, since time.Time) ([]*store.MetricsSample, error) {
	var out []*store.MetricsSample
	for _, s := range r.metrics {
		if s.ClusterName == clusterName && !s.CapturedAt.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *reportTestRepo) ListClusterAnomalyEvents(_ context.Context, clusterName string, since time.Time, activeOnly bool, severity string, limit int) ([]*store.AnomalyEvent, error) {
	var out []*store.AnomalyEvent
	for _, e := range r.anomalies {
		if e.ClusterName != clusterName || e.LastSeenAt.Before(since) {
			continue
		}
		if activeOnly && e.ResolvedAt != nil {
			continue
		}
		if severity != "" && e.Severity != severity {
			continue
		}
		out = append(out, e)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *reportTestRepo) ListScheduledRuns(_ context.Context, limit int) ([]*store.ScheduledRun, error) {
	if limit > 0 && len(r.runs) > limit {
		return r.runs[:limit], nil
	}
	return r.runs, nil
}

func TestGenerateClusterReportAtUsesClusterWindowAndDetails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -30)
	repo := &reportTestRepo{clusters: map[string]*store.Cluster{
		"alpha": {ID: uuid.New(), Name: "alpha", Nodes: []*store.Node{{Hostname: "alpha-1"}}},
		"bravo": {ID: uuid.New(), Name: "bravo", Nodes: []*store.Node{{Hostname: "bravo-1"}}},
	}}
	lag45 := int64(45)
	lag0 := int64(0)
	qps100 := 100.0
	qps200 := 200.0
	slow10 := int64(10)
	slow25 := int64(25)
	repo.status = []*store.NodeStatusSample{
		{ClusterName: "alpha", NodeHostname: "alpha-1", CapturedAt: since.Add(time.Hour), Reachable: true, SecondsBehind: &lag0},
		{ClusterName: "alpha", NodeHostname: "alpha-1", CapturedAt: now.Add(-time.Hour), Reachable: true, SecondsBehind: &lag45},
		{ClusterName: "bravo", NodeHostname: "bravo-1", CapturedAt: now.Add(-time.Hour), Reachable: true, SecondsBehind: &lag0},
	}
	repo.metrics = []*store.MetricsSample{
		{ClusterName: "alpha", NodeHostname: "alpha-1", CapturedAt: since.Add(time.Hour), QPS: &qps100, SlowQueries: &slow10},
		{ClusterName: "alpha", NodeHostname: "alpha-1", CapturedAt: now.Add(-time.Hour), QPS: &qps200, SlowQueries: &slow25},
	}
	repo.anomalies = []*store.AnomalyEvent{{
		ID: 7, ClusterName: "alpha", NodeHostname: "alpha-1", Metric: "threads_running",
		Kind: "spike", Severity: "warning", Score: 9.1, Description: "threads_running spike",
		StartedAt: now.Add(-2 * time.Hour), LastSeenAt: now.Add(-time.Hour),
	}}
	repo.runs = []*store.ScheduledRun{{
		ProbeKey: "cluster_poll", StartedAt: now.Add(-2 * time.Hour), Status: "failed",
	}}

	rep, err := GenerateClusterReportAt(ctx, repo, "alpha", 30, now)
	if err != nil {
		t.Fatalf("GenerateClusterReportAt: %v", err)
	}
	if rep.ClusterName != "alpha" || len(repo.reports) != 1 {
		t.Fatalf("report scope wrong: cluster=%q reports=%d", rep.ClusterName, len(repo.reports))
	}
	if !rep.PeriodStart.Equal(since) || !rep.PeriodEnd.Equal(now) {
		t.Fatalf("period = %v - %v, want %v - %v", rep.PeriodStart, rep.PeriodEnd, since, now)
	}

	var payload map[string]any
	if err := json.Unmarshal(rep.Payload, &payload); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	if payload["version"].(float64) != 3 {
		t.Fatalf("version = %v", payload["version"])
	}
	if payload["active_anomalies"].(float64) != 1 {
		t.Fatalf("active anomalies = %v", payload["active_anomalies"])
	}
	if payload["lag_incidents"].(float64) != 1 {
		t.Fatalf("lag incidents = %v", payload["lag_incidents"])
	}
	if payload["collection_failures"].(float64) != 0 {
		t.Fatalf("collection failures should not duplicate global scheduler failures: %v", payload["collection_failures"])
	}
	anomalies := payload["anomalies"].(map[string]any)
	if len(anomalies["details"].([]any)) != 1 {
		t.Fatalf("anomaly details missing: %#v", anomalies)
	}
	load := payload["mysql_load"].(map[string]any)
	if load["slow_queries"].(float64) != 15 {
		t.Fatalf("slow query delta = %v", load["slow_queries"])
	}
	scheduler := payload["scheduler"].(map[string]any)
	if scheduler["scope"] != "global" || scheduler["failed_runs"].(float64) != 1 {
		t.Fatalf("scheduler summary wrong: %#v", scheduler)
	}
}

func TestMonthlyReportRunReturnsClusterListError(t *testing.T) {
	want := errors.New("store unavailable")
	task := &monthlyReportTask{repo: &reportTestRepo{listErr: want}, interval: time.Hour, windowDays: 30}

	err := task.Run(context.Background(), &Run{})
	if !errors.Is(err, want) {
		t.Fatalf("Run error = %v, want %v", err, want)
	}
}
