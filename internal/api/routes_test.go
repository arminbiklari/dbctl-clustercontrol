package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
)

// newTestServer builds a Server with an empty inventory. Handlers are
// registered but never reach MySQL because the test only asserts on routing
// (404 = route missing vs. any other status = route exists).
func newTestServer(t *testing.T) *Server {
	t.Helper()
	log, err := logger.New("disabled", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	deps := &Dependencies{
		Clusters: inventory.ClusterMap{},
		Jobs:     jobs.NewManager(),
		Log:      log,
		AuditLog: audit.NewLogger(100),
		Executor: query.NewExecutor(),
	}
	return New(DefaultServerConfig(), deps)
}

// TestRoutesRegistered guards against route-tree regressions: every endpoint
// the UI calls must resolve to a handler rather than chi's default 404. The
// "/{cluster}/nodes" Get+Route collision previously made sibling routes
// (metrics, binlog) silently 404.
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
		{http.MethodGet, "/api/v1/clusters/demo/binlog/status"},
		{http.MethodGet, "/api/v1/clusters/demo/binlog/events"},
		{http.MethodGet, "/api/v1/clusters/demo/nodes"},
		{http.MethodGet, "/api/v1/clusters/demo/nodes/host1"},
		{http.MethodPost, "/api/v1/clusters/demo/nodes/host1/query"},
		{http.MethodGet, "/api/v1/clusters/demo/replication/candidates"},
		{http.MethodGet, "/api/v1/query/whitelist"},
		{http.MethodPost, "/api/v1/query/validate"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(rec, req)

		// chi's default NotFoundHandler writes the plain-text sentinel
		// "404 page not found". A handler that runs (even one returning its
		// own JSON 404 like "cluster not found") proves the route exists.
		if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "404 page not found") {
			t.Errorf("%s %s: route not registered (chi default 404)", tc.method, tc.path)
		}
	}
}
