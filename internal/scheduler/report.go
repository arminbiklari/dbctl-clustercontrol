package scheduler

import (
	"context"
	"encoding/json"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// monthlyReportTask aggregates collected data into a stored report row. It runs on
// a monthly cadence by default and can also be triggered manually (run-now).
type monthlyReportTask struct {
	repo       store.ClusterRepo
	interval   time.Duration
	windowDays int
}

// NewMonthlyReportTask builds the report task. windowDays defaults to 30.
func NewMonthlyReportTask(repo store.ClusterRepo, interval time.Duration, windowDays int) Maintenance {
	if windowDays <= 0 {
		windowDays = 30
	}
	return &monthlyReportTask{repo: repo, interval: interval, windowDays: windowDays}
}

func (t *monthlyReportTask) Key() string                  { return "monthly_report" }
func (t *monthlyReportTask) DisplayName() string          { return "Monthly report" }
func (t *monthlyReportTask) Description() string {
	return "Aggregates the period's cluster topology, lag incidents, and collection failures into a stored report"
}
func (t *monthlyReportTask) Type() string                 { return TypeReport }
func (t *monthlyReportTask) DefaultInterval() time.Duration { return t.interval }

// reportPayload is the v1 report shape; stored as JSON so it can evolve freely.
type reportPayload struct {
	PeriodDays         int                 `json:"period_days"`
	GeneratedAt        time.Time           `json:"generated_at"`
	Clusters           []reportClusterInfo `json:"clusters"`
	TotalNodes         int                 `json:"total_nodes"`
	LagIncidents       int                 `json:"lag_incidents"`
	CollectionFailures int                 `json:"collection_failures"`
}

type reportClusterInfo struct {
	Name  string `json:"name"`
	Nodes int    `json:"nodes"`
}

func (t *monthlyReportTask) Run(ctx context.Context, run *Run) error {
	now := time.Now()
	since := now.AddDate(0, 0, -t.windowDays)

	payload := reportPayload{PeriodDays: t.windowDays, GeneratedAt: now}

	if summaries, err := t.repo.List(ctx); err == nil {
		for _, s := range summaries {
			payload.Clusters = append(payload.Clusters, reportClusterInfo{Name: s.Name, Nodes: s.NodeCount})
			payload.TotalNodes += s.NodeCount
		}
	}

	if n, err := t.repo.CountFailedScheduledRuns(ctx, "replication_lag", since); err == nil {
		payload.LagIncidents = n
	}

	// Collection failures across all probes in the window.
	if runs, err := t.repo.ListScheduledRuns(ctx, 1000); err == nil {
		for _, r := range runs {
			if r.Status == "failed" && !r.StartedAt.Before(since) && r.ProbeKey != "replication_lag" {
				payload.CollectionFailures++
			}
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	_, err = t.repo.InsertReport(ctx, &store.Report{
		ReportType:  "monthly",
		PeriodStart: &since,
		PeriodEnd:   &now,
		GeneratedAt: now,
		Payload:     body,
	})
	if err != nil {
		return err
	}
	run.AddRows(1)
	return nil
}
