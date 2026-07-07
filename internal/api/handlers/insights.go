package handlers

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// InsightHandler serves database-observability dashboard data from PostgreSQL
// samples. It must not query MySQL live; scheduler/analyzer own collection.
type InsightHandler struct {
	repo     store.ClusterRepo
	jobs     *jobs.Manager
	auditLog *audit.Logger
	log      *logger.Logger
}

func NewInsightHandler(repo store.ClusterRepo, jobs *jobs.Manager, auditLog *audit.Logger, log *logger.Logger) *InsightHandler {
	return &InsightHandler{repo: repo, jobs: jobs, auditLog: auditLog, log: log}
}

type insightOverviewResponse struct {
	ClusterName  string        `json:"cluster_name"`
	Range        string        `json:"range"`
	Since        time.Time     `json:"since"`
	Until        time.Time     `json:"until"`
	Health       insightHealth `json:"health"`
	LatestReport *store.Report `json:"latest_report,omitempty"`
}

type insightHealth struct {
	TotalNodes        int     `json:"total_nodes"`
	ReachableNodes    int     `json:"reachable_nodes"`
	HealthPercentage  float64 `json:"health_percentage"`
	MaxReplicaLag     float64 `json:"max_replica_lag"`
	ActiveIncidents   int     `json:"active_incidents"`
	CriticalIncidents int     `json:"critical_incidents"`
}

type metricTimeseriesResponse struct {
	ClusterName string             `json:"cluster_name"`
	Range       string             `json:"range"`
	Since       time.Time          `json:"since"`
	Until       time.Time          `json:"until"`
	BucketSec   int                `json:"bucket_sec"`
	Series      []nodeMetricSeries `json:"series"`
}

type nodeMetricSeries struct {
	NodeHostname string                `json:"node_hostname"`
	Points       []metricTimelinePoint `json:"points"`
}

type metricTimelinePoint struct {
	TS                 time.Time `json:"ts"`
	QPS                *float64  `json:"qps,omitempty"`
	ThreadsConnected   *float64  `json:"threads_connected,omitempty"`
	ThreadsRunning     *float64  `json:"threads_running,omitempty"`
	SlowQueries        *float64  `json:"slow_queries,omitempty"`
	SlowQueriesDelta   *float64  `json:"slow_queries_delta,omitempty"`
	ReplicaLag         *float64  `json:"replica_lag,omitempty"`
	Reachable          *bool     `json:"reachable,omitempty"`
	BufferPoolHitRatio *float64  `json:"buffer_pool_hit_ratio,omitempty"`
	RowsRead           *float64  `json:"rows_read,omitempty"`
	RowsInserted       *float64  `json:"rows_inserted,omitempty"`
	RowsUpdated        *float64  `json:"rows_updated,omitempty"`
	RowsDeleted        *float64  `json:"rows_deleted,omitempty"`
	Deadlocks          *float64  `json:"deadlocks,omitempty"`
	RowsReadDelta      *float64  `json:"rows_read_delta,omitempty"`
	RowsInsertedDelta  *float64  `json:"rows_inserted_delta,omitempty"`
	RowsUpdatedDelta   *float64  `json:"rows_updated_delta,omitempty"`
	RowsDeletedDelta   *float64  `json:"rows_deleted_delta,omitempty"`
	DeadlocksDelta     *float64  `json:"deadlocks_delta,omitempty"`
}

type insightSlowQueryRepo interface {
	ListTopSlowQueryInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*store.SlowQueryInsight, error)
}

type insightGrowthRepo interface {
	ListTableGrowthInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*store.TableGrowthInsight, error)
	GetTableGrowthInsightCoverage(ctx context.Context, clusterName string, since time.Time) (*store.TableGrowthInsightCoverage, error)
}

type slowQueriesInsightResponse struct {
	ClusterName string                    `json:"cluster_name"`
	Range       string                    `json:"range"`
	Since       time.Time                 `json:"since"`
	Until       time.Time                 `json:"until"`
	Queries     []*store.SlowQueryInsight `json:"queries"`
}

type growthInsightResponse struct {
	ClusterName string                            `json:"cluster_name"`
	Range       string                            `json:"range"`
	Since       time.Time                         `json:"since"`
	Until       time.Time                         `json:"until"`
	Tables      []*store.TableGrowthInsight       `json:"tables"`
	Coverage    *store.TableGrowthInsightCoverage `json:"coverage,omitempty"`
	EmptyReason string                            `json:"empty_reason,omitempty"`
}

type jobsInsightResponse struct {
	ClusterName   string                `json:"cluster_name"`
	LatestJobs    []*jobs.Job           `json:"latest_jobs"`
	ScheduledRuns []*store.ScheduledRun `json:"scheduled_runs"`
	FailedJobs    int                   `json:"failed_jobs"`
	FailedRuns    int                   `json:"failed_runs"`
}

type authInsightResponse struct {
	Range                 string            `json:"range"`
	Since                 time.Time         `json:"since"`
	Until                 time.Time         `json:"until"`
	TotalAttempts         int               `json:"total_attempts"`
	FailedAttempts        int               `json:"failed_attempts"`
	SuccessCount          int               `json:"success_count"`
	RefreshErrors         int               `json:"refresh_errors"`
	ByUser                []authUserSummary `json:"by_user"`
	ByAction              map[string]int    `json:"by_action"`
	RecentFailures        []auditEntry      `json:"recent_failures"`
	RecentRefreshFailures []auditEntry      `json:"recent_refresh_failures"`
}

type authUserSummary struct {
	Username string `json:"username"`
	Success  int    `json:"success"`
	Failed   int    `json:"failed"`
	Total    int    `json:"total"`
}

// Overview returns rollup values for the Insight landing dashboard.
func (h *InsightHandler) Overview(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	cluster, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rangeKey, since, until := resolvePresetWindow(r)
	status, err := h.repo.LatestNodeStatusSamples(r.Context(), clusterName)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	incidents, err := h.repo.ListClusterAnomalyEvents(r.Context(), clusterName, since, true, "", 500)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	reports, err := h.repo.ListReports(r.Context(), clusterName, 1)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	statusByNode := make(map[string]*store.NodeStatusSample, len(status))
	for _, s := range status {
		statusByNode[s.NodeHostname] = s
	}

	var reachable int
	var maxLag float64
	for _, n := range cluster.Nodes {
		s := statusByNode[n.Hostname]
		if s == nil {
			continue
		}
		if s.Reachable {
			reachable++
		}
		if s.SecondsBehind != nil && *s.SecondsBehind > int64(maxLag) {
			maxLag = float64(*s.SecondsBehind)
		}
	}

	critical := 0
	for _, e := range incidents {
		if e.Severity == "critical" {
			critical++
		}
	}
	resp := insightOverviewResponse{
		ClusterName: clusterName,
		Range:       rangeKey,
		Since:       since,
		Until:       until,
		Health: insightHealth{
			TotalNodes:        len(cluster.Nodes),
			ReachableNodes:    reachable,
			HealthPercentage:  percentage(reachable, len(cluster.Nodes)),
			MaxReplicaLag:     maxLag,
			ActiveIncidents:   len(incidents),
			CriticalIncidents: critical,
		},
	}
	if len(reports) > 0 {
		resp.LatestReport = reports[0]
	}
	respondOK(w, resp)
}

// MetricsTimeseries returns raw-sample rollups suitable for dashboard charts.
func (h *InsightHandler) MetricsTimeseries(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	cluster, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rangeKey, since, until := resolvePresetWindow(r)
	bucketSec := parseBucket(r, since, until)
	nodeFilter := r.URL.Query().Get("node")

	baselineSince := since.Add(-time.Duration(bucketSec) * time.Second)
	metrics, err := h.repo.ListClusterMetricsBuckets(r.Context(), clusterName, baselineSince, bucketSec)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status, err := h.repo.ListClusterNodeStatusBuckets(r.Context(), clusterName, since, bucketSec)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	innodb, err := h.repo.ListClusterInnoDBBuckets(r.Context(), clusterName, baselineSince, bucketSec)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	nodes := make([]string, 0, len(cluster.Nodes))
	for _, n := range cluster.Nodes {
		if nodeFilter != "" && nodeFilter != "all" && n.Hostname != nodeFilter {
			continue
		}
		nodes = append(nodes, n.Hostname)
	}
	if len(nodes) == 0 && nodeFilter != "" && nodeFilter != "all" {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	byNode := make(map[string]map[int64]*bucketAgg, len(nodes))
	for _, node := range nodes {
		byNode[node] = map[int64]*bucketAgg{}
	}
	for _, s := range metrics {
		if _, ok := byNode[s.NodeHostname]; !ok {
			continue
		}
		agg := bucketFor(byNode[s.NodeHostname], s.CapturedAt, since, bucketSec)
		agg.addMetrics(s)
	}
	for _, s := range status {
		if _, ok := byNode[s.NodeHostname]; !ok {
			continue
		}
		agg := bucketFor(byNode[s.NodeHostname], s.CapturedAt, since, bucketSec)
		agg.addStatus(s)
	}
	for _, s := range innodb {
		if _, ok := byNode[s.NodeHostname]; !ok {
			continue
		}
		agg := bucketFor(byNode[s.NodeHostname], s.CapturedAt, since, bucketSec)
		agg.addInnoDB(s)
	}

	deriveCounterDeltas(byNode)

	series := make([]nodeMetricSeries, 0, len(nodes))
	for _, node := range nodes {
		keys := make([]int64, 0, len(byNode[node]))
		for k := range byNode[node] {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		points := make([]metricTimelinePoint, 0, len(keys))
		for _, k := range keys {
			p := byNode[node][k].point()
			if !p.TS.Before(since) && !p.TS.After(until) {
				points = append(points, p)
			}
		}
		series = append(series, nodeMetricSeries{NodeHostname: node, Points: points})
	}

	respondOK(w, metricTimeseriesResponse{
		ClusterName: clusterName,
		Range:       rangeKey,
		Since:       since,
		Until:       until,
		BucketSec:   bucketSec,
		Series:      series,
	})
}

// SlowQueries returns top persisted slow-query digest rows for Insight.
func (h *InsightHandler) SlowQueries(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	repo, ok := h.repo.(insightSlowQueryRepo)
	if !ok {
		respondError(w, http.StatusInternalServerError, "insight slow-query repository unavailable")
		return
	}

	limit := queryLimit(r, 5, 20)
	rangeKey, since, until := resolvePresetWindow(r)
	if apimiddleware.SchemaRestricted(r) && len(apimiddleware.AllowedSchemas(r)) == 0 {
		respondOK(w, slowQueriesInsightResponse{ClusterName: clusterName, Range: rangeKey, Since: since, Until: until, Queries: []*store.SlowQueryInsight{}})
		return
	}
	queries, err := repo.ListTopSlowQueryInsights(r.Context(), clusterName, since, limit, apimiddleware.AllowedSchemas(r))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, slowQueriesInsightResponse{
		ClusterName: clusterName,
		Range:       rangeKey,
		Since:       since,
		Until:       until,
		Queries:     queries,
	})
}

// Growth returns top persisted table-size deltas for Insight.
func (h *InsightHandler) Growth(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	repo, ok := h.repo.(insightGrowthRepo)
	if !ok {
		respondError(w, http.StatusInternalServerError, "insight growth repository unavailable")
		return
	}

	limit := queryLimit(r, 10, 50)
	rangeKey, since, until := resolvePresetWindow(r)
	if apimiddleware.SchemaRestricted(r) && len(apimiddleware.AllowedSchemas(r)) == 0 {
		coverage, err := repo.GetTableGrowthInsightCoverage(r.Context(), clusterName, since)
		if err != nil {
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		respondOK(w, growthInsightResponse{ClusterName: clusterName, Range: rangeKey, Since: since, Until: until, Tables: []*store.TableGrowthInsight{}, Coverage: coverage, EmptyReason: "schema access denies all table growth rows"})
		return
	}
	tables, err := repo.ListTableGrowthInsights(r.Context(), clusterName, since, limit, apimiddleware.AllowedSchemas(r))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	coverage, err := repo.GetTableGrowthInsightCoverage(r.Context(), clusterName, since)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, growthInsightResponse{
		ClusterName: clusterName,
		Range:       rangeKey,
		Since:       since,
		Until:       until,
		Tables:      tables,
		Coverage:    coverage,
		EmptyReason: tableGrowthEmptyReason(tables, coverage),
	})
}

// Jobs returns latest one-shot and recurring job status for Insight.
func (h *InsightHandler) Jobs(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	limit := queryLimit(r, 8, 50)
	latestJobs := make([]*jobs.Job, 0, limit)
	failedJobs := 0
	if h.jobs != nil {
		for _, job := range h.jobs.List() {
			if job.Cluster != clusterName {
				continue
			}
			if job.Status == jobs.StatusFailed {
				failedJobs++
			}
			if len(latestJobs) < limit {
				latestJobs = append(latestJobs, job)
			}
		}
	}

	runs, err := h.repo.ListScheduledRuns(r.Context(), limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	failedRuns := 0
	for _, run := range runs {
		if run.Status == "failed" {
			failedRuns++
		}
	}
	respondOK(w, jobsInsightResponse{
		ClusterName:   clusterName,
		LatestJobs:    latestJobs,
		ScheduledRuns: runs,
		FailedJobs:    failedJobs,
		FailedRuns:    failedRuns,
	})
}

// AuthMonitoring returns dbctl authentication activity. Admin-only by router and handler.
func (h *InsightHandler) AuthMonitoring(w http.ResponseWriter, r *http.Request) {
	u := apimiddleware.GetUser(r)
	if u == nil || u.Role != apimiddleware.RoleAdmin {
		respondError(w, http.StatusForbidden, "admin access required")
		return
	}
	if h.auditLog == nil {
		respondError(w, http.StatusServiceUnavailable, "audit log unavailable")
		return
	}
	rangeKey, since, until := resolvePresetWindow(r)
	entries, _, err := h.auditLog.List(audit.ListFilters{
		Action: "auth.",
		Since:  &since,
		Until:  &until,
		Limit:  1000,
	})
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "auth insight query failed", err)
		return
	}

	userMap := map[string]*authUserSummary{}
	byAction := map[string]int{}
	var recentFailures []auditEntry
	var recentRefreshFailures []auditEntry
	var failed, success, refreshErrors int
	for _, e := range entries {
		byAction[e.Action]++
		if e.Action != "auth.login" {
			if e.Action == "auth.refresh" && e.Result == "error" {
				refreshErrors++
				if len(recentRefreshFailures) < 5 {
					recentRefreshFailures = append(recentRefreshFailures, toAuditEntry(e))
				}
			}
			continue
		}
		username := e.Username
		if username == "" {
			username = "(unknown)"
		}
		row := userMap[username]
		if row == nil {
			row = &authUserSummary{Username: username}
			userMap[username] = row
		}
		row.Total++
		if e.Result == "error" {
			failed++
			row.Failed++
			if len(recentFailures) < 8 {
				recentFailures = append(recentFailures, toAuditEntry(e))
			}
		} else {
			success++
			row.Success++
		}
	}

	byUser := make([]authUserSummary, 0, len(userMap))
	for _, row := range userMap {
		byUser = append(byUser, *row)
	}
	sort.Slice(byUser, func(i, j int) bool {
		if byUser[i].Failed == byUser[j].Failed {
			return byUser[i].Total > byUser[j].Total
		}
		return byUser[i].Failed > byUser[j].Failed
	})
	if len(byUser) > 10 {
		byUser = byUser[:10]
	}

	respondOK(w, authInsightResponse{
		Range:                 rangeKey,
		Since:                 since,
		Until:                 until,
		TotalAttempts:         failed + success,
		FailedAttempts:        failed,
		SuccessCount:          success,
		RefreshErrors:         refreshErrors,
		ByUser:                byUser,
		ByAction:              byAction,
		RecentFailures:        recentFailures,
		RecentRefreshFailures: recentRefreshFailures,
	})
}

func filterSlowQueryInsights(r *http.Request, rows []*store.SlowQueryInsight, limit int) []*store.SlowQueryInsight {
	out := rows[:0]
	for _, row := range rows {
		schema := ""
		if row.SchemaName != nil {
			schema = *row.SchemaName
		}
		if !apimiddleware.IsSchemaAllowed(r, schema) {
			continue
		}
		out = append(out, row)
		if len(out) >= limit {
			return out
		}
	}
	return out
}

func filterGrowthInsights(r *http.Request, rows []*store.TableGrowthInsight, limit int) []*store.TableGrowthInsight {
	out := rows[:0]
	for _, row := range rows {
		if !apimiddleware.IsSchemaAllowed(r, row.SchemaName) {
			continue
		}
		out = append(out, row)
		if len(out) >= limit {
			return out
		}
	}
	return out
}

type bucketAgg struct {
	ts time.Time

	qpsSum, threadsConnectedSum, threadsRunningSum, slowQueriesSum float64
	qpsN, threadsConnectedN, threadsRunningN, slowQueriesN         int

	replicaLagMax *float64
	reachable     *bool

	bufferPoolHitRatioSum float64
	bufferPoolHitRatioN   int
	rowsReadMax           *float64
	rowsInsertedMax       *float64
	rowsUpdatedMax        *float64
	rowsDeletedMax        *float64
	deadlocksMax          *float64
	slowQueriesDelta      *float64
	rowsReadDelta         *float64
	rowsInsertedDelta     *float64
	rowsUpdatedDelta      *float64
	rowsDeletedDelta      *float64
	deadlocksDelta        *float64
}

func bucketFor(m map[int64]*bucketAgg, ts, since time.Time, bucketSec int) *bucketAgg {
	idx := int64(math.Floor(ts.Sub(since).Seconds() / float64(bucketSec)))
	if b := m[idx]; b != nil {
		return b
	}
	b := &bucketAgg{ts: since.Add(time.Duration(idx*int64(bucketSec)) * time.Second)}
	m[idx] = b
	return b
}

func (b *bucketAgg) addMetrics(s *store.MetricsSample) {
	if s.QPS != nil {
		b.qpsSum += *s.QPS
		b.qpsN++
	}
	if s.ThreadsConnected != nil {
		b.threadsConnectedSum += float64(*s.ThreadsConnected)
		b.threadsConnectedN++
	}
	if s.ThreadsRunning != nil {
		b.threadsRunningSum += float64(*s.ThreadsRunning)
		b.threadsRunningN++
	}
	if s.SlowQueries != nil {
		b.slowQueriesSum += float64(*s.SlowQueries)
		b.slowQueriesN++
	}
}

func (b *bucketAgg) addStatus(s *store.NodeStatusSample) {
	reachable := s.Reachable
	b.reachable = &reachable
	if s.SecondsBehind != nil && *s.SecondsBehind >= 0 {
		v := float64(*s.SecondsBehind)
		if b.replicaLagMax == nil || v > *b.replicaLagMax {
			b.replicaLagMax = &v
		}
	}
}

func (b *bucketAgg) addInnoDB(s *store.InnoDBSample) {
	if s.BufferPoolHitRatio != nil {
		b.bufferPoolHitRatioSum += *s.BufferPoolHitRatio
		b.bufferPoolHitRatioN++
	}
	b.rowsReadMax = maxInt64Ptr(b.rowsReadMax, s.RowsRead)
	b.rowsInsertedMax = maxInt64Ptr(b.rowsInsertedMax, s.RowsInserted)
	b.rowsUpdatedMax = maxInt64Ptr(b.rowsUpdatedMax, s.RowsUpdated)
	b.rowsDeletedMax = maxInt64Ptr(b.rowsDeletedMax, s.RowsDeleted)
	b.deadlocksMax = maxInt64Ptr(b.deadlocksMax, s.Deadlocks)
}

func (b *bucketAgg) point() metricTimelinePoint {
	return metricTimelinePoint{
		TS:                 b.ts,
		QPS:                avgPtr(b.qpsSum, b.qpsN),
		ThreadsConnected:   avgPtr(b.threadsConnectedSum, b.threadsConnectedN),
		ThreadsRunning:     avgPtr(b.threadsRunningSum, b.threadsRunningN),
		SlowQueries:        avgPtr(b.slowQueriesSum, b.slowQueriesN),
		SlowQueriesDelta:   b.slowQueriesDelta,
		ReplicaLag:         b.replicaLagMax,
		Reachable:          b.reachable,
		BufferPoolHitRatio: avgPtr(b.bufferPoolHitRatioSum, b.bufferPoolHitRatioN),
		RowsRead:           b.rowsReadMax,
		RowsInserted:       b.rowsInsertedMax,
		RowsUpdated:        b.rowsUpdatedMax,
		RowsDeleted:        b.rowsDeletedMax,
		Deadlocks:          b.deadlocksMax,
		RowsReadDelta:      b.rowsReadDelta,
		RowsInsertedDelta:  b.rowsInsertedDelta,
		RowsUpdatedDelta:   b.rowsUpdatedDelta,
		RowsDeletedDelta:   b.rowsDeletedDelta,
		DeadlocksDelta:     b.deadlocksDelta,
	}
}

func deriveCounterDeltas(byNode map[string]map[int64]*bucketAgg) {
	for _, buckets := range byNode {
		keys := make([]int64, 0, len(buckets))
		for k := range buckets {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

		var prevSlow, prevRead, prevInserted, prevUpdated, prevDeleted, prevDeadlocks *float64
		for _, k := range keys {
			b := buckets[k]
			b.slowQueriesDelta = deltaPtr(prevSlow, avgPtr(b.slowQueriesSum, b.slowQueriesN))
			b.rowsReadDelta = deltaPtr(prevRead, b.rowsReadMax)
			b.rowsInsertedDelta = deltaPtr(prevInserted, b.rowsInsertedMax)
			b.rowsUpdatedDelta = deltaPtr(prevUpdated, b.rowsUpdatedMax)
			b.rowsDeletedDelta = deltaPtr(prevDeleted, b.rowsDeletedMax)
			b.deadlocksDelta = deltaPtr(prevDeadlocks, b.deadlocksMax)

			prevSlow = avgPtr(b.slowQueriesSum, b.slowQueriesN)
			prevRead = b.rowsReadMax
			prevInserted = b.rowsInsertedMax
			prevUpdated = b.rowsUpdatedMax
			prevDeleted = b.rowsDeletedMax
			prevDeadlocks = b.deadlocksMax
		}
	}
}

func deltaPtr(prev, cur *float64) *float64 {
	if prev == nil || cur == nil {
		return nil
	}
	v := *cur - *prev
	if v < 0 {
		v = 0
	}
	return &v
}

func tableGrowthEmptyReason(rows []*store.TableGrowthInsight, coverage *store.TableGrowthInsightCoverage) string {
	if len(rows) > 0 {
		return ""
	}
	if coverage == nil || coverage.SampleCount == 0 {
		return "no table_stat snapshots in selected range; enable or run table_stat scheduler probe"
	}
	if coverage.SampleCount < 2 {
		return "only one table_stat snapshot in selected range; growth needs at least two samples"
	}
	return "table_stat snapshots exist, but no positive table-size growth in selected range"
}

func resolvePresetWindow(r *http.Request) (string, time.Time, time.Time) {
	rangeKey := r.URL.Query().Get("range")
	if rangeKey == "" {
		rangeKey = r.URL.Query().Get("time_range")
	}
	switch rangeKey {
	case "1h", "3h", "12h", "24h", "7d", "30d":
	default:
		rangeKey = "24h"
	}
	until := time.Now()
	return rangeKey, until.Add(-parseTimeRange(rangeKey)), until
}

func parseBucket(r *http.Request, since, until time.Time) int {
	if raw := r.URL.Query().Get("bucket"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 60 && n <= 86400 {
			return n
		}
	}
	return autoBucketSec(until.Sub(since))
}

func avgPtr(sum float64, n int) *float64 {
	if n == 0 {
		return nil
	}
	v := sum / float64(n)
	return &v
}

func maxInt64Ptr(cur *float64, next *int64) *float64 {
	if next == nil {
		return cur
	}
	v := float64(*next)
	if cur == nil || v > *cur {
		return &v
	}
	return cur
}

func percentage(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total) * 100
}
