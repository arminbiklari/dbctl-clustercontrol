package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// stubRepo is a minimal in-memory ClusterRepo for route tests.
// It always returns ErrNotFound so handlers exercise their 404 JSON path
// (not chi's default "404 page not found"), proving the route is registered.
type stubRepo struct{}

func (stubRepo) List(ctx context.Context) ([]*store.ClusterSummary, error) {
	return []*store.ClusterSummary{}, nil
}
func (stubRepo) Get(ctx context.Context, name string) (*store.Cluster, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) Create(ctx context.Context, in *store.CreateClusterInput) (*store.Cluster, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) Update(ctx context.Context, name string, in *store.UpdateClusterInput) (*store.Cluster, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) Delete(ctx context.Context, name string) error { return store.ErrNotFound }
func (stubRepo) ListNodes(ctx context.Context, id uuid.UUID) ([]*store.Node, error) {
	return nil, nil
}
func (stubRepo) AddNode(ctx context.Context, id uuid.UUID, in *store.NodeInput) (*store.Node, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) UpdateNode(ctx context.Context, id uuid.UUID, hostname string, in *store.NodeInput) (*store.Node, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) DeleteNode(ctx context.Context, id uuid.UUID, hostname string) error {
	return store.ErrNotFound
}
func (stubRepo) SetEncryptedReplicationPassword(ctx context.Context, id uuid.UUID, enc []byte) error {
	return nil
}
func (stubRepo) SetEncryptedManagementPassword(ctx context.Context, id uuid.UUID, enc []byte) error {
	return nil
}
func (stubRepo) GetEncryptedPasswords(ctx context.Context, id uuid.UUID) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (stubRepo) SetEncryptedMonitorPassword(ctx context.Context, id uuid.UUID, enc []byte) error {
	return nil
}
func (stubRepo) GetEncryptedMonitorPassword(ctx context.Context, id uuid.UUID) ([]byte, error) {
	return nil, nil
}
func (stubRepo) InsertVariableChange(ctx context.Context, vc *store.VariableChange) error {
	return nil
}
func (stubRepo) ListVariableChanges(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*store.VariableChange, error) {
	return nil, nil
}
func (stubRepo) InsertSlowQuerySnapshot(ctx context.Context, s *store.SlowQuerySnapshot) error {
	return nil
}
func (stubRepo) ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.SlowQuerySnapshot, error) {
	return nil, nil
}
func (stubRepo) ListTopSlowQueryInsights(ctx context.Context, clusterName string, since time.Time, limit int, schemas []string) ([]*store.SlowQueryInsight, error) {
	return nil, nil
}
func (stubRepo) DeleteSlowQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertTableStatSnapshots(ctx context.Context, snaps []*store.TableStatSnapshot) error {
	return nil
}
func (stubRepo) ListTableStatSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*store.TableStatSnapshot, error) {
	return nil, nil
}
func (stubRepo) DeleteTableStatSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertIndexUsageSnapshots(ctx context.Context, snaps []*store.IndexUsageSnapshot) error {
	return nil
}
func (stubRepo) ListIndexUsageSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*store.IndexUsageSnapshot, error) {
	return nil, nil
}
func (stubRepo) DeleteIndexUsageSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) GetAppSettings(ctx context.Context) (*store.AppSettings, error) {
	return &store.AppSettings{}, nil
}
func (stubRepo) UpsertAppSettings(ctx context.Context, s *store.AppSettings) error {
	return nil
}
func (stubRepo) InsertNodeStatusSamples(ctx context.Context, samples []*store.NodeStatusSample) error {
	return nil
}
func (stubRepo) LatestNodeStatusSamples(ctx context.Context, clusterName string) ([]*store.NodeStatusSample, error) {
	return nil, nil
}
func (stubRepo) ListClusterNodeStatusSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*store.NodeStatusSample, error) {
	return nil, nil
}
func (stubRepo) InsertMetricsSamples(ctx context.Context, samples []*store.MetricsSample) error {
	return nil
}
func (stubRepo) LatestMetricsSamples(ctx context.Context, clusterName string) ([]*store.MetricsSample, error) {
	return nil, nil
}
func (stubRepo) ListClusterMetricsSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*store.MetricsSample, error) {
	return nil, nil
}
func (stubRepo) DeleteNodeStatusSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) DeleteMetricsSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) StartScheduledRun(ctx context.Context, probeKey string, startedAt time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) FinishScheduledRun(ctx context.Context, id int64, status string, finishedAt time.Time, clusters, nodes int, rows int64, errMsg, logOutput string) error {
	return nil
}
func (stubRepo) ListScheduledRuns(ctx context.Context, limit int) ([]*store.ScheduledRun, error) {
	return nil, nil
}
func (stubRepo) ListLatestScheduledRunsPerTask(ctx context.Context) ([]*store.ScheduledRun, error) {
	return nil, nil
}

// TaskRepo methods.
func (stubRepo) ListTaskDefinitions(ctx context.Context) ([]*store.ScheduledTaskDefinition, error) {
	return nil, nil
}
func (stubRepo) GetTaskDefinition(ctx context.Context, key string) (*store.ScheduledTaskDefinition, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) SeedTaskDefinition(ctx context.Context, def *store.ScheduledTaskDefinition) error {
	return nil
}
func (stubRepo) UpdateTaskDefinition(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error {
	return nil
}
func (stubRepo) InsertInnoDBSample(ctx context.Context, s *store.InnoDBSample) error { return nil }
func (stubRepo) LatestInnoDBSamples(ctx context.Context, clusterName string) ([]*store.InnoDBSample, error) {
	return nil, nil
}
func (stubRepo) DeleteInnoDBSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertLongRunningQuerySnapshots(ctx context.Context, snaps []*store.LongRunningQuerySnapshot) error {
	return nil
}
func (stubRepo) DeleteLongRunningQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertReport(ctx context.Context, r *store.Report) (int64, error) { return 0, nil }
func (stubRepo) ListReports(ctx context.Context, clusterName string, limit int) ([]*store.Report, error) {
	return nil, nil
}
func (stubRepo) GetReport(ctx context.Context, id int64) (*store.Report, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) DeleteReportsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) DeleteScheduledRunsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) DeleteJobsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) CountFailedScheduledRuns(ctx context.Context, probeKey string, since time.Time) (int, error) {
	return 0, nil
}
func (stubRepo) ListScheduledRunsByKey(ctx context.Context, probeKey string, limit int) ([]*store.ScheduledRun, error) {
	return nil, nil
}
func (stubRepo) InsertPMMSample(ctx context.Context, s *store.PMMSample) error { return nil }
func (stubRepo) LatestPMMSamples(ctx context.Context, clusterName string) ([]*store.PMMSample, error) {
	return nil, nil
}
func (stubRepo) DeletePMMSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertLockSnapshot(ctx context.Context, s *store.LockSnapshot) error { return nil }
func (stubRepo) LatestLockSnapshots(ctx context.Context, clusterName string) ([]*store.LockSnapshot, error) {
	return nil, nil
}
func (stubRepo) RecentLockSnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.LockSnapshot, error) {
	return nil, nil
}
func (stubRepo) DeleteLockSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) InsertQueryDigestMetrics(ctx context.Context, rows []*store.QueryDigestMetric) error {
	return nil
}
func (stubRepo) InsertQueryUserMetrics(ctx context.Context, rows []*store.QueryUserMetric) error {
	return nil
}
func (stubRepo) SumQueryDigestMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*store.QueryDigestSummary, error) {
	return nil, nil
}
func (stubRepo) SumQueryDBMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*store.QueryDBSummary, error) {
	return nil, nil
}
func (stubRepo) SumQueryUserMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*store.QueryUserSummary, error) {
	return nil, nil
}
func (stubRepo) QueryTimeseries(ctx context.Context, cluster, node, dimension, key string, since, until time.Time, bucketSec int) ([]*store.QueryTimeseriesPoint, error) {
	return nil, nil
}
func (stubRepo) DeleteQueryDigestMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) DeleteQueryUserMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) UpsertRecommendations(ctx context.Context, clusterName, nodeHostname string, recs []domain.Recommendation) error {
	return nil
}
func (stubRepo) ListRecommendations(ctx context.Context, clusterName, nodeHostname string) ([]domain.Recommendation, error) {
	return nil, nil
}
func (stubRepo) DeleteRecommendationsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) UpsertAdvisorMeta(ctx context.Context, clusterName, nodeHostname string, hostMetrics, pmmStatus []byte) error {
	return nil
}
func (stubRepo) GetAdvisorMeta(ctx context.Context, clusterName, nodeHostname string) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (stubRepo) UpsertServerConfig(ctx context.Context, clusterName, nodeHostname string, serverConfig []byte) error {
	return nil
}
func (stubRepo) GetServerConfig(ctx context.Context, clusterName, nodeHostname string) ([]byte, error) {
	return nil, nil
}
func (stubRepo) InsertAIScore(ctx context.Context, s *store.AIPerformanceScore) error { return nil }
func (stubRepo) GetLatestAIScore(ctx context.Context, clusterName, nodeHostname string) (*store.AIPerformanceScore, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) ListAIScores(ctx context.Context, clusterName, nodeHostname string, limit int) ([]*store.AIPerformanceScore, error) {
	return nil, nil
}
func (stubRepo) UpsertAnomalyEvent(ctx context.Context, e *store.AnomalyEvent) error { return nil }
func (stubRepo) ResolveAnomalyEventsExcept(ctx context.Context, clusterName, nodeHostname string, keep []string) error {
	return nil
}
func (stubRepo) ResolveClusterAnomalyEventsForMissingNodes(ctx context.Context, clusterName string, activeHostnames []string) (int64, error) {
	return 0, nil
}
func (stubRepo) SetAnomalyAssessmentForNode(ctx context.Context, clusterName, nodeHostname, assessment, model string, at time.Time) error {
	return nil
}
func (stubRepo) ListAnomalyEvents(ctx context.Context, clusterName, nodeHostname string, since time.Time, activeOnly bool) ([]*store.AnomalyEvent, error) {
	return nil, nil
}
func (stubRepo) ListClusterAnomalyEvents(ctx context.Context, clusterName string, since time.Time, activeOnly bool, severity string, limit int) ([]*store.AnomalyEvent, error) {
	return nil, nil
}
func (stubRepo) DeleteAnomalyEventsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) ListMetricsSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.MetricsSample, error) {
	return nil, nil
}
func (stubRepo) ListNodeStatusSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.NodeStatusSample, error) {
	return nil, nil
}
func (stubRepo) ListInnoDBSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.InnoDBSample, error) {
	return nil, nil
}
func (stubRepo) ListClusterMetricsBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*store.MetricsSample, error) {
	return nil, nil
}
func (stubRepo) ListClusterNodeStatusBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*store.NodeStatusSample, error) {
	return nil, nil
}
func (stubRepo) ListClusterInnoDBBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*store.InnoDBSample, error) {
	return nil, nil
}
func (stubRepo) ListMetricsHourly(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.MetricsHourlyBucket, error) {
	return nil, nil
}
func (stubRepo) DeleteAIScoresBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return 0, nil
}
func (stubRepo) RequestTaskTrigger(ctx context.Context, key string) error  { return nil }
func (stubRepo) ClaimTriggeredTasks(ctx context.Context) ([]string, error) { return nil, nil }
func (stubRepo) InsertBinlogCheckpoint(ctx context.Context, cp *store.BinlogCheckpoint) error {
	return nil
}
func (stubRepo) LatestBinlogCheckpoint(ctx context.Context, clusterName string) (*store.BinlogCheckpoint, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) ListBinlogCheckpoints(ctx context.Context, clusterName string, since time.Time) ([]*store.BinlogCheckpoint, error) {
	return nil, nil
}
func (stubRepo) PruneBinlogCheckpoints(ctx context.Context, before time.Time) error {
	return nil
}
func (stubRepo) ListAlertContactPoints(ctx context.Context) ([]*store.AlertContactPoint, error) {
	return []*store.AlertContactPoint{}, nil
}
func (stubRepo) GetAlertContactPoint(ctx context.Context, id uuid.UUID) (*store.AlertContactPoint, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) UpsertAlertContactPoint(ctx context.Context, cp *store.AlertContactPoint) error {
	return nil
}
func (stubRepo) DeleteAlertContactPoint(ctx context.Context, id uuid.UUID) error {
	return store.ErrNotFound
}
func (stubRepo) ListAlertRules(ctx context.Context, clusterName string, enabledOnly bool) ([]*store.AlertRule, error) {
	return []*store.AlertRule{}, nil
}
func (stubRepo) GetAlertRule(ctx context.Context, id uuid.UUID) (*store.AlertRule, error) {
	return nil, store.ErrNotFound
}
func (stubRepo) UpsertAlertRule(ctx context.Context, rule *store.AlertRule) error { return nil }
func (stubRepo) DeleteAlertRule(ctx context.Context, clusterName string, id uuid.UUID) error {
	return store.ErrNotFound
}
func (stubRepo) HasAlertNotification(ctx context.Context, eventID uuid.UUID) (bool, error) {
	return false, nil
}
func (stubRepo) AggregateSlowQueryAlertMetrics(ctx context.Context, clusterName string, since time.Time, schemas []string) (map[string]float64, error) {
	return map[string]float64{}, nil
}
func (stubRepo) UpsertAlertEvent(ctx context.Context, event *store.AlertEvent) (*store.AlertEvent, bool, error) {
	return event, true, nil
}
func (stubRepo) ResolveAlertEvent(ctx context.Context, ruleID uuid.UUID, dedupeKey string) error {
	return nil
}
func (stubRepo) ListAlertEvents(ctx context.Context, clusterName string, activeOnly bool, limit int) ([]*store.AlertEvent, error) {
	return []*store.AlertEvent{}, nil
}
func (stubRepo) InsertAlertNotification(ctx context.Context, n *store.AlertNotification) error {
	return nil
}
func (stubRepo) ListAlertNotifications(ctx context.Context, clusterName string, limit int) ([]*store.AlertNotification, error) {
	return []*store.AlertNotification{}, nil
}

type appSettingsRepo struct {
	stubRepo
	mu       sync.Mutex
	settings *store.AppSettings
}

func (r *appSettingsRepo) GetAppSettings(ctx context.Context) (*store.AppSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.settings == nil {
		return &store.AppSettings{}, nil
	}
	cp := *r.settings
	if r.settings.PMMPasswordEnc != nil {
		cp.PMMPasswordEnc = append([]byte(nil), r.settings.PMMPasswordEnc...)
	}
	if r.settings.ModuleSettings != nil {
		cp.ModuleSettings = append([]byte(nil), r.settings.ModuleSettings...)
	}
	if r.settings.AnalyzerDisabled != nil {
		cp.AnalyzerDisabled = append([]string(nil), r.settings.AnalyzerDisabled...)
	}
	return &cp, nil
}

func (r *appSettingsRepo) UpsertAppSettings(ctx context.Context, s *store.AppSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *s
	if s.PMMPasswordEnc != nil {
		cp.PMMPasswordEnc = append([]byte(nil), s.PMMPasswordEnc...)
	} else if r.settings != nil {
		cp.PMMPasswordEnc = append([]byte(nil), r.settings.PMMPasswordEnc...)
	}
	if s.ModuleSettings != nil {
		cp.ModuleSettings = append([]byte(nil), s.ModuleSettings...)
	}
	if s.AnalyzerDisabled != nil {
		cp.AnalyzerDisabled = append([]string(nil), s.AnalyzerDisabled...)
	}
	r.settings = &cp
	return nil
}

// stubCreds always returns ErrNotFound — ensures credential errors don't panic.
type stubCreds struct{}

func (stubCreds) GetReplicationPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, credentials.ErrNotSupported
}
func (stubCreds) GetManagementPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, credentials.ErrNotSupported
}
func (stubCreds) GetMonitorPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, credentials.ErrNotSupported
}
func (stubCreds) SetReplicationPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return credentials.ErrNotSupported
}
func (stubCreds) SetManagementPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return credentials.ErrNotSupported
}
func (stubCreds) SetMonitorPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return credentials.ErrNotSupported
}

// stubPool satisfies the Ping interface required by AdminStatusHandler.
type stubPool struct{}

func (stubPool) Ping(ctx context.Context) error { return nil }

func newTestServer(t *testing.T) *Server {
	return newTestServerWithRepo(t, stubRepo{})
}

func newTestServerWithRepo(t *testing.T, repo store.ClusterRepo) *Server {
	t.Helper()
	log, err := logger.New("disabled", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	deps := &Dependencies{
		Repo:     repo,
		Pool:     nil, // not needed for route tests; AdminStatusHandler uses Pool.Ping
		Creds:    stubCreds{},
		Jobs:     jobs.NewManager(),
		Log:      log,
		AuditLog: audit.NewLogger(100, nil, nil),
		Executor: query.NewExecutor(),
	}
	cfg := DefaultServerConfig()
	cfg.APIKey = "test-api-key"
	return New(cfg, deps)
}

// TestRoutesRegistered guards against route-tree regressions: every endpoint
// the UI calls must resolve to a handler rather than chi's default 404.
func TestRoutesRegistered(t *testing.T) {
	s := newTestServer(t)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/health"},
		{http.MethodGet, "/api/v1/clusters"},
		{http.MethodGet, "/api/v1/clusters/demo"},
		{http.MethodGet, "/api/v1/clusters/demo/status"},
		{http.MethodGet, "/api/v1/clusters/demo/metrics"},
		{http.MethodGet, "/api/v1/clusters/demo/metrics/timeseries"},
		{http.MethodGet, "/api/v1/clusters/demo/insights/overview"},
		{http.MethodGet, "/api/v1/clusters/demo/insights/slow-queries"},
		{http.MethodGet, "/api/v1/clusters/demo/insights/jobs"},
		{http.MethodGet, "/api/v1/clusters/demo/insights/growth"},
		{http.MethodGet, "/api/v1/clusters/demo/binlog/status"},
		{http.MethodGet, "/api/v1/clusters/demo/binlog/events"},
		{http.MethodGet, "/api/v1/clusters/demo/nodes"},
		{http.MethodGet, "/api/v1/clusters/demo/nodes/host1"},
		{http.MethodPost, "/api/v1/clusters/demo/nodes/host1/query"},
		{http.MethodGet, "/api/v1/clusters/demo/replication/candidates"},
		{http.MethodGet, "/api/v1/query/whitelist"},
		{http.MethodPost, "/api/v1/query/validate"},
		{http.MethodGet, "/api/v1/observability/catalog"},
		{http.MethodGet, "/api/v1/clusters/demo/reports"},
		{http.MethodPost, "/api/v1/clusters/demo/reports/run"},
		{http.MethodGet, "/api/v1/clusters/demo/reports/1"},
		{http.MethodGet, "/api/v1/clusters/demo/incidents"},
		{http.MethodGet, "/api/v1/admin/status"},
		{http.MethodGet, "/api/v1/admin/insights/auth"},
		{http.MethodGet, "/api/v1/admin/settings/modules"},
		// New CRUD routes
		{http.MethodPost, "/api/v1/clusters"},
		{http.MethodPut, "/api/v1/clusters/demo"},
		{http.MethodDelete, "/api/v1/clusters/demo"},
		{http.MethodPost, "/api/v1/clusters/demo/nodes"},
		{http.MethodPut, "/api/v1/clusters/demo/credentials"},
		{http.MethodGet, "/api/v1/clusters/demo/credentials/test"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rec, req)

		if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "404 page not found") {
			t.Errorf("%s %s: route not registered (chi default 404)", tc.method, tc.path)
		}
	}
}

func newTestServerWithAPIKeyScope(t *testing.T, role string, clusters []string) *Server {
	t.Helper()
	log, err := logger.New("disabled", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	cfg := DefaultServerConfig()
	cfg.APIKey = "test-api-key"
	cfg.APIKeyRole = role
	cfg.APIKeyClusters = clusters
	return New(cfg, &Dependencies{
		Repo:     stubRepo{},
		Creds:    stubCreds{},
		Jobs:     jobs.NewManager(),
		Log:      log,
		AuditLog: audit.NewLogger(100, nil, nil),
		Executor: query.NewExecutor(),
	})
}

func TestReportRoutesEnforceGlobalAdminAndClusterScope(t *testing.T) {
	viewer := newTestServerWithAPIKeyScope(t, "viewer", []string{"demo"})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec := httptest.NewRecorder()
	viewer.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("global reports for viewer status = %d, want 403", rec.Code)
	}

	admin := newTestServer(t)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/reports", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec = httptest.NewRecorder()
	admin.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("global reports for admin status = %d body=%s", rec.Code, rec.Body.String())
	}

	operator := newTestServerWithAPIKeyScope(t, "operator", []string{"demo"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/clusters/demo/reports/run", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec = httptest.NewRecorder()
	operator.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cluster report run should reach handler and return stub 404, got %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/clusters/other/reports/run", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec = httptest.NewRecorder()
	operator.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cluster report run outside scope status = %d, want 403", rec.Code)
	}
}

func TestInsightAuthMonitoringRequiresAdmin(t *testing.T) {
	viewer := newTestServerWithAPIKeyScope(t, "viewer", []string{"*"})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/insights/auth", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec := httptest.NewRecorder()
	viewer.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("auth insight for viewer status = %d, want 403", rec.Code)
	}

	admin := newTestServer(t)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/insights/auth", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec = httptest.NewRecorder()
	admin.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth insight for admin status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAlertingRoutesDisabledWhenFeatureOff(t *testing.T) {
	srv := newTestServer(t)
	paths := []string{
		"/api/v1/alerting/catalog",
		"/api/v1/alerting/contact-points",
		"/api/v1/admin/alerting/contact-points",
		"/api/v1/clusters/demo/alert-rules",
		"/api/v1/clusters/demo/alerts/events",
	}
	for _, path := range paths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-API-Key", "test-api-key")
		rec := httptest.NewRecorder()
		srv.http.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
	}
}

func TestReportsRouteFollowsObservabilityNotAlerting(t *testing.T) {
	repo := &appSettingsRepo{settings: &store.AppSettings{
		ModuleSettings: []byte(`{"observability":{"enabled":true},"alerting":{"enabled":false,"mode":"reports"},"incidents":{"enabled":false},"proxy":{"enabled":false,"kind":"proxysql"},"backups":{"enabled":false},"node_lifecycle":{"enabled":false},"agent":{"enabled":false},"governance":{"enabled":false}}`),
	}}
	srv := newTestServerWithRepo(t, repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec := httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reports with alerting disabled status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestObservabilityRoutesDisabledByModuleSettings(t *testing.T) {
	repo := &appSettingsRepo{settings: &store.AppSettings{
		ModuleSettings: []byte(`{"observability":{"enabled":false},"alerting":{"enabled":false,"mode":"reports"},"incidents":{"enabled":false},"proxy":{"enabled":false,"kind":"proxysql"},"backups":{"enabled":false},"node_lifecycle":{"enabled":false},"agent":{"enabled":false},"governance":{"enabled":false}}`),
	}}
	srv := newTestServerWithRepo(t, repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/observability/catalog", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec := httptest.NewRecorder()
	srv.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "module disabled") {
		t.Fatalf("observability disabled status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCapabilitiesHandlerIncludesFeatureRegistry(t *testing.T) {
	h := makeCapabilitiesHandler(false, FeatureFlags{
		Observability: true,
		Alerting:      true,
		Proxy:         false,
	}, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/server/capabilities", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		WriteMode bool            `json:"write_mode"`
		Features  map[string]bool `json:"features"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.WriteMode {
		t.Fatal("write_mode = true, want false")
	}
	if !body.Features["observability"] || !body.Features["alerting"] {
		t.Fatalf("enabled features missing: %#v", body.Features)
	}
	if body.Features["proxy"] {
		t.Fatalf("proxy feature should be false: %#v", body.Features)
	}
}

func TestCapabilitiesHandlerUsesPanelModuleSettings(t *testing.T) {
	repo := &appSettingsRepo{settings: &store.AppSettings{
		ModuleSettings: []byte(`{"observability":{"enabled":true},"alerting":{"enabled":true,"mode":"reports"},"incidents":{"enabled":false},"proxy":{"enabled":true,"kind":"proxysql"},"backups":{"enabled":false},"node_lifecycle":{"enabled":false},"agent":{"enabled":false},"governance":{"enabled":false}}`),
	}}
	h := makeCapabilitiesHandler(true, FeatureFlags{
		Observability: true,
		Alerting:      false,
		Proxy:         false,
	}, repo)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/server/capabilities", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Features map[string]bool `json:"features"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !body.Features["alerting"] || !body.Features["proxy"] {
		t.Fatalf("panel module settings did not override fallback: %#v", body.Features)
	}
}

func TestModuleSettingsRoutesPersistAndValidate(t *testing.T) {
	repo := &appSettingsRepo{settings: &store.AppSettings{PMMPasswordEnc: []byte("encrypted")}}
	s := newTestServerWithRepo(t, repo)

	putBody := `{"observability":{"enabled":true},"alerting":{"enabled":true,"mode":"reports"},"incidents":{"enabled":false},"proxy":{"enabled":true,"kind":"proxysql"},"backups":{"enabled":false},"node_lifecycle":{"enabled":false},"agent":{"enabled":false},"governance":{"enabled":false}}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings/modules", strings.NewReader(putBody))
	req.Header.Set("X-API-Key", "test-api-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d body=%s", rec.Code, rec.Body.String())
	}

	got, err := repo.GetAppSettings(context.Background())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if string(got.PMMPasswordEnc) != "encrypted" {
		t.Fatalf("PMM password was not preserved: %q", string(got.PMMPasswordEnc))
	}

	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings/modules", strings.NewReader(`{"proxy":{"kind":"bad"}}`))
	req.Header.Set("X-API-Key", "test-api-key")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid proxy kind status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestObservabilityCatalogRoute(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/observability/catalog", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body []struct {
		Name string `json:"name"`
		Unit string `json:"unit"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body) < 10 {
		t.Fatalf("catalog too small: %d", len(body))
	}
	if body[0].Name == "" || body[0].Unit == "" {
		t.Fatalf("catalog metadata incomplete: %#v", body[0])
	}
}
