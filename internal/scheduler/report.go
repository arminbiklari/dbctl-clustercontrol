package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

const reportLagThresholdSeconds int64 = 30

// monthlyReportTask aggregates collected data into a stored report row. It runs on
// a monthly cadence by default and can also be triggered manually (run-now).
type monthlyReportTask struct {
	repo       store.ClusterRepo
	interval   time.Duration
	windowDays int
	alerts     *alerting.Engine
}

// NewMonthlyReportTask builds the report task. windowDays defaults to 30.
func NewMonthlyReportTask(repo store.ClusterRepo, interval time.Duration, windowDays int) Maintenance {
	return NewMonthlyReportTaskWithAlerting(repo, interval, windowDays, nil)
}

func NewMonthlyReportTaskWithAlerting(repo store.ClusterRepo, interval time.Duration, windowDays int, alerts *alerting.Engine) Maintenance {
	if windowDays <= 0 {
		windowDays = 30
	}
	return &monthlyReportTask{repo: repo, interval: interval, windowDays: windowDays, alerts: alerts}
}

func (t *monthlyReportTask) Key() string         { return "monthly_report" }
func (t *monthlyReportTask) DisplayName() string { return "Monthly report" }
func (t *monthlyReportTask) Description() string {
	return "Aggregates the period's cluster topology, lag incidents, and collection failures into a stored report"
}
func (t *monthlyReportTask) Type() string                   { return TypeReport }
func (t *monthlyReportTask) DefaultInterval() time.Duration { return t.interval }

// reportPayload is stored as JSON so it can evolve freely. Keep old top-level
// counters for existing UI cards; detailed sections below explain each count.
type reportPayload struct {
	Version            int                 `json:"version"`
	PeriodDays         int                 `json:"period_days"`
	PeriodStart        time.Time           `json:"period_start"`
	PeriodEnd          time.Time           `json:"period_end"`
	GeneratedAt        time.Time           `json:"generated_at"`
	Scope              string              `json:"scope"`
	Clusters           []reportClusterInfo `json:"clusters"`
	TotalNodes         int                 `json:"total_nodes"`
	LagIncidents       int                 `json:"lag_incidents"`
	CollectionFailures int                 `json:"collection_failures"`
	NodeHealth         reportNodeHealth    `json:"node_health"`
	Replication        reportReplication   `json:"replication"`
	MySQLLoad          reportMySQLLoad     `json:"mysql_load"`
	ActiveAnomalies    int                 `json:"active_anomalies"`
	Anomalies          reportAnomalySet    `json:"anomalies"`
	Scheduler          reportScheduler     `json:"scheduler"`
}

type reportClusterInfo struct {
	Name  string `json:"name"`
	Nodes int    `json:"nodes"`
}

type reportNodeHealth struct {
	Reachable   int                      `json:"reachable"`
	Unreachable int                      `json:"unreachable"`
	Unknown     int                      `json:"unknown"`
	Nodes       []reportNodeHealthDetail `json:"nodes"`
}

type reportNodeHealthDetail struct {
	Hostname           string     `json:"hostname"`
	Status             string     `json:"status"`
	LastSeenAt         *time.Time `json:"last_seen_at,omitempty"`
	Role               string     `json:"role,omitempty"`
	IsMaster           bool       `json:"is_master"`
	SecondsBehind      *int64     `json:"seconds_behind,omitempty"`
	SampleCount        int        `json:"sample_count"`
	ReachableSamples   int        `json:"reachable_samples"`
	UnreachableSamples int        `json:"unreachable_samples"`
	AvailabilityPct    *float64   `json:"availability_pct,omitempty"`
	ConnectError       string     `json:"connect_error,omitempty"`
}

type reportReplication struct {
	Replicas            int                   `json:"replicas"`
	LaggingReplicas     int                   `json:"lagging_replicas"`
	LagThresholdSeconds int64                 `json:"lag_threshold_seconds"`
	MaxLagSeconds       *int64                `json:"max_lag_seconds,omitempty"`
	AvgLagSeconds       *float64              `json:"avg_lag_seconds,omitempty"`
	P95LagSeconds       *float64              `json:"p95_lag_seconds,omitempty"`
	LagSamples          int                   `json:"lag_samples"`
	LaggingSamples      int                   `json:"lagging_samples"`
	ReplicaDetails      []reportReplicaDetail `json:"replica_details"`
}

type reportReplicaDetail struct {
	Hostname          string     `json:"hostname"`
	CurrentLagSeconds *int64     `json:"current_lag_seconds,omitempty"`
	MaxLagSeconds     *int64     `json:"max_lag_seconds,omitempty"`
	AvgLagSeconds     *float64   `json:"avg_lag_seconds,omitempty"`
	P95LagSeconds     *float64   `json:"p95_lag_seconds,omitempty"`
	LagSamples        int        `json:"lag_samples"`
	LaggingSamples    int        `json:"lagging_samples"`
	StoppedSamples    int        `json:"stopped_samples"`
	IORunning         string     `json:"io_running,omitempty"`
	SQLRunning        string     `json:"sql_running,omitempty"`
	LastSeenAt        *time.Time `json:"last_seen_at,omitempty"`
}

type reportMySQLLoad struct {
	AvgQPS              *float64                `json:"avg_qps,omitempty"`
	P95QPS              *float64                `json:"p95_qps,omitempty"`
	MaxQPS              *float64                `json:"max_qps,omitempty"`
	MaxThreadsRunning   *int64                  `json:"max_threads_running,omitempty"`
	MaxThreadsConnected *int64                  `json:"max_threads_connected,omitempty"`
	SlowQueries         *int64                  `json:"slow_queries,omitempty"`
	SlowQueriesReliable bool                    `json:"slow_queries_reliable"`
	CounterResets       int                     `json:"counter_resets"`
	SampleCount         int                     `json:"sample_count"`
	Nodes               []reportMySQLLoadDetail `json:"nodes"`
}

type reportMySQLLoadDetail struct {
	Hostname            string   `json:"hostname"`
	SampleCount         int      `json:"sample_count"`
	AvgQPS              *float64 `json:"avg_qps,omitempty"`
	MaxQPS              *float64 `json:"max_qps,omitempty"`
	MaxThreadsRunning   *int64   `json:"max_threads_running,omitempty"`
	MaxThreadsConnected *int64   `json:"max_threads_connected,omitempty"`
	SlowQueries         *int64   `json:"slow_queries,omitempty"`
	CounterReset        bool     `json:"counter_reset"`
}

type reportAnomalySet struct {
	Active  int                   `json:"active"`
	Total   int                   `json:"total"`
	Details []reportAnomalyDetail `json:"details"`
}

type reportAnomalyDetail struct {
	ID              int64      `json:"id"`
	NodeHostname    string     `json:"node_hostname"`
	Metric          string     `json:"metric"`
	Kind            string     `json:"kind"`
	Severity        string     `json:"severity"`
	Score           float64    `json:"score"`
	Observed        *float64   `json:"observed,omitempty"`
	Baseline        *float64   `json:"baseline,omitempty"`
	Unit            string     `json:"unit,omitempty"`
	Description     string     `json:"description"`
	StartedAt       time.Time  `json:"started_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	Active          bool       `json:"active"`
	Assessment      string     `json:"assessment,omitempty"`
	AssessmentModel string     `json:"assessment_model,omitempty"`
}

type reportScheduler struct {
	Scope         string                   `json:"scope"`
	RecentRuns    int                      `json:"recent_runs"`
	FailedRuns    int                      `json:"failed_runs"`
	ClusterScoped bool                     `json:"cluster_scoped"`
	Failures      []reportSchedulerFailure `json:"failures"`
}

type reportSchedulerFailure struct {
	ProbeKey   string     `json:"probe_key"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
}

func (t *monthlyReportTask) Run(ctx context.Context, run *Run) error {
	now := time.Now()

	summaries, err := t.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list clusters for monthly report: %w", err)
	}
	for _, s := range summaries {
		rep, err := GenerateClusterReportAt(ctx, t.repo, s.Name, t.windowDays, now)
		if err != nil {
			return err
		}
		if t.alerts != nil {
			n, err := t.alerts.SendReport(ctx, rep)
			if err != nil {
				return err
			}
			run.AddRows(n)
		}
		run.AddRows(1)
	}
	return nil
}

// GenerateClusterReport creates one rolling-window report for one cluster. It is
// used by the cluster-scoped HTTP run endpoint and by the global scheduled task.
func GenerateClusterReport(ctx context.Context, repo store.ClusterRepo, clusterName string, windowDays int) (*store.Report, error) {
	return GenerateClusterReportAt(ctx, repo, clusterName, windowDays, time.Now())
}

func GenerateClusterReportAt(ctx context.Context, repo store.ClusterRepo, clusterName string, windowDays int, now time.Time) (*store.Report, error) {
	if windowDays <= 0 {
		windowDays = 30
	}
	if now.IsZero() {
		now = time.Now()
	}
	since := now.AddDate(0, 0, -windowDays)
	cl, err := repo.Get(ctx, clusterName)
	if err != nil {
		return nil, fmt.Errorf("get cluster %q for report: %w", clusterName, err)
	}
	payload, err := buildClusterReportPayload(ctx, repo, cl, since, now, windowDays)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal report payload: %w", err)
	}
	rep := &store.Report{
		ClusterName: cl.Name,
		ReportType:  "monthly",
		PeriodStart: &since,
		PeriodEnd:   &now,
		GeneratedAt: now,
		Payload:     body,
	}
	id, err := repo.InsertReport(ctx, rep)
	if err != nil {
		return nil, err
	}
	rep.ID = id
	return rep, nil
}

func buildClusterReportPayload(ctx context.Context, repo store.ClusterRepo, cl *store.Cluster, since, now time.Time, windowDays int) (reportPayload, error) {
	payload := reportPayload{
		Version:     3,
		PeriodDays:  windowDays,
		PeriodStart: since,
		PeriodEnd:   now,
		GeneratedAt: now,
		Scope:       "cluster",
		Clusters:    []reportClusterInfo{{Name: cl.Name, Nodes: len(cl.Nodes)}},
		TotalNodes:  len(cl.Nodes),
		Replication: reportReplication{LagThresholdSeconds: reportLagThresholdSeconds},
		Scheduler:   reportScheduler{Scope: "global", ClusterScoped: false},
		MySQLLoad:   reportMySQLLoad{SlowQueriesReliable: false},
		NodeHealth:  reportNodeHealth{Nodes: make([]reportNodeHealthDetail, 0, len(cl.Nodes))},
		Anomalies:   reportAnomalySet{Details: []reportAnomalyDetail{}},
	}

	statusSamples, err := repo.ListClusterNodeStatusSamplesRange(ctx, cl.Name, since)
	if err != nil {
		return payload, fmt.Errorf("load node status samples for report: %w", err)
	}
	metricsSamples, err := repo.ListClusterMetricsSamplesRange(ctx, cl.Name, since)
	if err != nil {
		return payload, fmt.Errorf("load metrics samples for report: %w", err)
	}
	events, err := repo.ListClusterAnomalyEvents(ctx, cl.Name, since, false, "", 500)
	if err != nil {
		return payload, fmt.Errorf("load anomaly events for report: %w", err)
	}
	runs, err := repo.ListScheduledRuns(ctx, 1000)
	if err != nil {
		return payload, fmt.Errorf("load scheduler runs for report: %w", err)
	}

	statusByNode := groupStatusSamples(statusSamples)
	metricsByNode := groupMetricsSamples(metricsSamples)
	aggregateNodeHealthAndReplication(&payload, cl.Nodes, statusByNode)
	aggregateMySQLLoad(&payload, cl.Nodes, metricsByNode)
	aggregateAnomalies(&payload, events)
	aggregateScheduler(&payload, runs, since)

	return payload, nil
}

func groupStatusSamples(samples []*store.NodeStatusSample) map[string][]*store.NodeStatusSample {
	out := make(map[string][]*store.NodeStatusSample)
	for _, s := range samples {
		out[s.NodeHostname] = append(out[s.NodeHostname], s)
	}
	return out
}

func groupMetricsSamples(samples []*store.MetricsSample) map[string][]*store.MetricsSample {
	out := make(map[string][]*store.MetricsSample)
	for _, s := range samples {
		out[s.NodeHostname] = append(out[s.NodeHostname], s)
	}
	return out
}

func aggregateNodeHealthAndReplication(payload *reportPayload, nodes []*store.Node, byNode map[string][]*store.NodeStatusSample) {
	var allLag []float64
	for _, node := range nodes {
		samples := byNode[node.Hostname]
		detail := reportNodeHealthDetail{Hostname: node.Hostname, Status: "unknown"}
		if len(samples) == 0 {
			payload.NodeHealth.Unknown++
			payload.NodeHealth.Nodes = append(payload.NodeHealth.Nodes, detail)
			continue
		}

		last := samples[len(samples)-1]
		detail.SampleCount = len(samples)
		detail.LastSeenAt = &last.CapturedAt
		detail.Role = stringValue(last.Role)
		detail.IsMaster = last.IsMaster
		detail.SecondsBehind = last.SecondsBehind
		detail.ConnectError = stringValue(last.ConnectError)
		for _, s := range samples {
			if s.Reachable {
				detail.ReachableSamples++
			} else {
				detail.UnreachableSamples++
			}
		}
		availability := float64(detail.ReachableSamples) / float64(detail.SampleCount) * 100
		detail.AvailabilityPct = &availability
		if last.Reachable {
			detail.Status = "reachable"
			payload.NodeHealth.Reachable++
		} else {
			detail.Status = "unreachable"
			payload.NodeHealth.Unreachable++
		}
		payload.NodeHealth.Nodes = append(payload.NodeHealth.Nodes, detail)

		replica, replicaDetail, lagValues := summarizeReplica(node.Hostname, samples)
		if !replica {
			continue
		}
		payload.Replication.Replicas++
		if replicaDetail.CurrentLagSeconds != nil && *replicaDetail.CurrentLagSeconds > reportLagThresholdSeconds {
			payload.Replication.LaggingReplicas++
		}
		payload.Replication.LagSamples += replicaDetail.LagSamples
		payload.Replication.LaggingSamples += replicaDetail.LaggingSamples
		payload.LagIncidents += replicaDetail.LaggingSamples
		if replicaDetail.MaxLagSeconds != nil && (payload.Replication.MaxLagSeconds == nil || *replicaDetail.MaxLagSeconds > *payload.Replication.MaxLagSeconds) {
			v := *replicaDetail.MaxLagSeconds
			payload.Replication.MaxLagSeconds = &v
		}
		allLag = append(allLag, lagValues...)
		payload.Replication.ReplicaDetails = append(payload.Replication.ReplicaDetails, replicaDetail)
	}
	payload.Replication.AvgLagSeconds = avg(allLag)
	payload.Replication.P95LagSeconds = percentile(allLag, 0.95)
}

func summarizeReplica(hostname string, samples []*store.NodeStatusSample) (bool, reportReplicaDetail, []float64) {
	detail := reportReplicaDetail{Hostname: hostname}
	var values []float64
	for _, s := range samples {
		if s.SecondsBehind == nil || *s.SecondsBehind < 0 {
			continue
		}
		lag := *s.SecondsBehind
		values = append(values, float64(lag))
		detail.LagSamples++
		detail.LastSeenAt = &s.CapturedAt
		detail.CurrentLagSeconds = &lag
		detail.IORunning = stringValue(s.IORunning)
		detail.SQLRunning = stringValue(s.SQLRunning)
		if lag > reportLagThresholdSeconds {
			detail.LaggingSamples++
		}
		if replicationThreadStopped(s.IORunning) || replicationThreadStopped(s.SQLRunning) {
			detail.StoppedSamples++
		}
		if detail.MaxLagSeconds == nil || lag > *detail.MaxLagSeconds {
			v := lag
			detail.MaxLagSeconds = &v
		}
	}
	if len(values) == 0 {
		return false, detail, nil
	}
	detail.AvgLagSeconds = avg(values)
	detail.P95LagSeconds = percentile(values, 0.95)
	return true, detail, values
}

func aggregateMySQLLoad(payload *reportPayload, nodes []*store.Node, byNode map[string][]*store.MetricsSample) {
	var allQPS []float64
	var totalSlow int64
	var validSlowDeltas int
	for _, node := range nodes {
		samples := byNode[node.Hostname]
		detail := reportMySQLLoadDetail{Hostname: node.Hostname, SampleCount: len(samples)}
		var qpsValues []float64
		var firstSlow, lastSlow *int64
		for _, s := range samples {
			payload.MySQLLoad.SampleCount++
			if s.QPS != nil {
				qpsValues = append(qpsValues, *s.QPS)
				allQPS = append(allQPS, *s.QPS)
			}
			maxInt64Ptr(&detail.MaxThreadsRunning, s.ThreadsRunning)
			maxInt64Ptr(&detail.MaxThreadsConnected, s.ThreadsConnected)
			maxInt64Ptr(&payload.MySQLLoad.MaxThreadsRunning, s.ThreadsRunning)
			maxInt64Ptr(&payload.MySQLLoad.MaxThreadsConnected, s.ThreadsConnected)
			if s.SlowQueries != nil {
				v := *s.SlowQueries
				if firstSlow == nil {
					firstSlow = &v
				}
				lastSlow = &v
			}
		}
		detail.AvgQPS = avg(qpsValues)
		detail.MaxQPS = maxFloat(qpsValues)
		maxFloatPtr(&payload.MySQLLoad.MaxQPS, detail.MaxQPS)
		if firstSlow != nil && lastSlow != nil {
			if *lastSlow >= *firstSlow {
				delta := *lastSlow - *firstSlow
				detail.SlowQueries = &delta
				totalSlow += delta
				validSlowDeltas++
			} else {
				detail.CounterReset = true
				payload.MySQLLoad.CounterResets++
			}
		}
		payload.MySQLLoad.Nodes = append(payload.MySQLLoad.Nodes, detail)
	}
	payload.MySQLLoad.AvgQPS = avg(allQPS)
	payload.MySQLLoad.P95QPS = percentile(allQPS, 0.95)
	if validSlowDeltas > 0 {
		payload.MySQLLoad.SlowQueries = &totalSlow
		payload.MySQLLoad.SlowQueriesReliable = payload.MySQLLoad.CounterResets == 0
	}
}

func aggregateAnomalies(payload *reportPayload, events []*store.AnomalyEvent) {
	payload.Anomalies.Total = len(events)
	for _, e := range events {
		active := e.ResolvedAt == nil
		if active {
			payload.Anomalies.Active++
			payload.ActiveAnomalies++
		}
		detail := reportAnomalyDetail{
			ID:           e.ID,
			NodeHostname: e.NodeHostname,
			Metric:       e.Metric,
			Kind:         e.Kind,
			Severity:     e.Severity,
			Score:        e.Score,
			Observed:     e.Observed,
			Baseline:     e.Baseline,
			Unit:         e.Unit,
			Description:  e.Description,
			StartedAt:    e.StartedAt,
			LastSeenAt:   e.LastSeenAt,
			ResolvedAt:   e.ResolvedAt,
			Active:       active,
		}
		if e.Assessment != nil {
			detail.Assessment = *e.Assessment
		}
		if e.AssessmentModel != nil {
			detail.AssessmentModel = *e.AssessmentModel
		}
		payload.Anomalies.Details = append(payload.Anomalies.Details, detail)
	}
}

func aggregateScheduler(payload *reportPayload, runs []*store.ScheduledRun, since time.Time) {
	for _, r := range runs {
		if r.StartedAt.Before(since) {
			continue
		}
		payload.Scheduler.RecentRuns++
		if r.Status != "failed" {
			continue
		}
		payload.Scheduler.FailedRuns++
		f := reportSchedulerFailure{
			ProbeKey:   r.ProbeKey,
			Status:     r.Status,
			StartedAt:  r.StartedAt,
			FinishedAt: r.FinishedAt,
			Error:      stringValue(r.ErrorMsg),
		}
		if len(payload.Scheduler.Failures) < 20 {
			payload.Scheduler.Failures = append(payload.Scheduler.Failures, f)
		}
	}
}

func stringValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func replicationThreadStopped(v *string) bool {
	if v == nil || *v == "" {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(*v))
	return s != "yes" && s != "running"
}

func avg(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var total float64
	for _, v := range values {
		total += v
	}
	out := total / float64(len(values))
	return &out
}

func percentile(values []float64, p float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	out := cp[idx]
	return &out
}

func maxFloat(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	out := values[0]
	for _, v := range values[1:] {
		if v > out {
			out = v
		}
	}
	return &out
}

func maxFloatPtr(dst **float64, candidate *float64) {
	if candidate == nil {
		return
	}
	if *dst == nil || *candidate > **dst {
		v := *candidate
		*dst = &v
	}
}

func maxInt64Ptr(dst **int64, candidate *int64) {
	if candidate == nil {
		return
	}
	if *dst == nil || *candidate > **dst {
		v := *candidate
		*dst = &v
	}
}
