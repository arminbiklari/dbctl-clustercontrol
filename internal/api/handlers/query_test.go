package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// ── stubs ─────────────────────────────────────────────────────────────────────

type stubQueryRepo struct {
	store.ClusterRepo
	cluster *store.Cluster
	err     error
}

func (s *stubQueryRepo) Get(_ context.Context, _ string) (*store.Cluster, error) {
	return s.cluster, s.err
}

type stubQueryCreds struct {
	credentials.Provider
	monUser string
	monPwd  []byte
	monErr  error
}

func (s *stubQueryCreds) GetMonitorPassword(_ context.Context, _ *store.Cluster) (string, []byte, error) {
	return s.monUser, s.monPwd, s.monErr
}

type stubQueryExecutor struct {
	whitelisted bool
}

func (s *stubQueryExecutor) IsWhitelisted(_ string) bool { return s.whitelisted }
func (s *stubQueryExecutor) Execute(_ context.Context, _ *mysqlclient.NodeClient, _ string) ([]map[string]interface{}, []string, error) {
	return nil, nil, nil
}
func (s *stubQueryExecutor) Validate(_ string) (bool, string)        { return true, "" }
func (s *stubQueryExecutor) GetWhitelist() []query.WhitelistQuery    { return nil }

func queryTestLogger(t *testing.T) *logger.Logger {
	t.Helper()
	log, err := logger.New("error", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return log
}

func testQueryCluster() *store.Cluster {
	return &store.Cluster{
		Name: "test-cluster",
		Nodes: []*store.Node{
			{Hostname: "db-01", Host: "10.0.0.1", Port: 3306},
		},
	}
}

// ── tests ──────────────────────────────────────────────────────────────────────

func TestExecuteQuery_InvalidBody(t *testing.T) {
	h := NewQueryHandler(nil, nil, nil, &stubQueryExecutor{}, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("not-json"))
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExecuteQuery_ClusterNotFound(t *testing.T) {
	repo := &stubQueryRepo{err: store.ErrNotFound}
	h := NewQueryHandler(repo, nil, nil, &stubQueryExecutor{}, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"SHOW STATUS"}`))
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExecuteQuery_ClusterRepoError(t *testing.T) {
	repo := &stubQueryRepo{err: errors.New("db timeout")}
	h := NewQueryHandler(repo, nil, nil, &stubQueryExecutor{}, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"SHOW STATUS"}`))
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExecuteQuery_FreeformNoSuperuserHeaders(t *testing.T) {
	repo := &stubQueryRepo{cluster: testQueryCluster()}
	exec := &stubQueryExecutor{whitelisted: false}
	h := NewQueryHandler(repo, nil, nil, exec, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"SELECT 1"}`))
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403 (no superuser headers), got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExecuteQuery_WhitelistMonitorCredError(t *testing.T) {
	repo := &stubQueryRepo{cluster: testQueryCluster()}
	creds := &stubQueryCreds{monErr: errors.New("no monitor password")}
	exec := &stubQueryExecutor{whitelisted: true}
	h := NewQueryHandler(repo, nil, creds, exec, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"SHOW STATUS"}`))
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestExecuteQuery_FreeformWithSuperuserHeaders_NodeNotFound(t *testing.T) {
	repo := &stubQueryRepo{cluster: testQueryCluster()}
	exec := &stubQueryExecutor{whitelisted: false}
	h := NewQueryHandler(repo, nil, nil, exec, queryTestLogger(t))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"SELECT 1"}`))
	req.Header.Set("X-DB-Username", "root")
	req.Header.Set("X-DB-Password", "secret")
	rec := httptest.NewRecorder()
	h.ExecuteQuery(rec, req)
	// chi.URLParam returns "" → findStoreNodeByHostname returns nil → 404
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404 (no hostname), got %d: %s", rec.Code, rec.Body.String())
	}
}
