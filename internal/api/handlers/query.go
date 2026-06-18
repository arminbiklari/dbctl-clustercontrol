package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// queryExecutorIface is the subset of *query.Executor used by QueryHandler,
// extracted to allow test doubles without a real MySQL connection.
type queryExecutorIface interface {
	IsWhitelisted(string) bool
	Execute(context.Context, *mysqlclient.NodeClient, string) ([]map[string]interface{}, []string, error)
	Validate(string) (bool, string)
	GetWhitelist() []query.WhitelistQuery
}

// QueryHandler handles remote query execution on nodes.
type QueryHandler struct {
	repo     store.ClusterRepo
	factory  *mysqlclient.NodeClientFactory
	creds    credentials.Provider
	executor queryExecutorIface
	log      *logger.Logger
}

func NewQueryHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	executor queryExecutorIface,
	log *logger.Logger,
) *QueryHandler {
	return &QueryHandler{
		repo:     repo,
		factory:  factory,
		creds:    creds,
		executor: executor,
		log:      log,
	}
}

type queryExecuteRequest struct {
	Query   string `json:"query"`
	Timeout int    `json:"timeout,omitempty"`
}

// maxQueryRequestBody bounds the JSON request body for query execution.
const maxQueryRequestBody = 1 << 20 // 1 MiB

// maxQueryTimeoutSeconds caps the client-supplied query timeout. A long timeout
// holds a MySQL connection open and can be abused to exhaust the pool (CWE-770).
const maxQueryTimeoutSeconds = 60

type queryResult struct {
	Rows            []map[string]interface{} `json:"rows"`
	Columns         []string                 `json:"columns"`
	ExecutionTimeMs int64                    `json:"execution_time_ms"`
	RowsAffected    int64                    `json:"rows_affected,omitempty"`
	AuditID         string                   `json:"audit_id"`
}

// resolveQueryCredentials returns the DB user/password for a query execution.
// Whitelisted queries use the stored monitor credential; freeform queries require
// live superuser credentials from X-DB-Username/X-DB-Password headers.
// Returns ok=false when credentials cannot be resolved (response already written).
func (h *QueryHandler) resolveQueryCredentials(w http.ResponseWriter, r *http.Request, c *store.Cluster, q string) (user string, pwd []byte, ok bool) {
	if h.executor.IsWhitelisted(q) {
		var err error
		user, pwd, err = h.creds.GetMonitorPassword(r.Context(), c)
		if err != nil {
			h.log.Error().Err(err).Str("cluster", c.Name).Msg("monitor credential lookup failed")
			respondError(w, http.StatusServiceUnavailable, "credentials unavailable for cluster")
			return "", nil, false
		}
		return user, pwd, true
	}
	user, pwd, ok = requireSuperuser(w, r)
	return
}

// ExecuteQuery executes a query on a specific node.
func (h *QueryHandler) ExecuteQuery(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	var req queryExecuteRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxQueryRequestBody)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	dbUser, dbPwd, ok := h.resolveQueryCredentials(w, r, c, req.Query)
	if !ok {
		return
	}
	defer credentials.ZeroBytes(dbPwd)

	timeout := 30 * time.Second
	if req.Timeout > 0 && req.Timeout <= maxQueryTimeoutSeconds {
		timeout = time.Duration(req.Timeout) * time.Second
	}

	// Schema restriction enforcement: freeform SQL cannot be reliably scoped to a
	// set of allowed schemas, so a schema-restricted principal is limited to the
	// admin-curated whitelist (which targets server/replication state, not team
	// data). Unrestricted principals keep full freeform access.
	if apimiddleware.SchemaRestricted(r) && !h.executor.IsWhitelisted(req.Query) {
		respondError(w, http.StatusForbidden,
			"schema-restricted access: only whitelisted queries may be executed on this cluster")
		return
	}

	// Enrich the middleware audit context with query details.
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("query", req.Query)
	}

	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	clusterNode := findStoreNodeByHostname(c.Nodes, hostname)
	if clusterNode == nil {
		respondError(w, http.StatusNotFound, "node not found: "+hostname)
		return
	}

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: clusterNode.Hostname,
		Host:     clusterNode.Host,
		Port:     clusterNode.Port,
	}, dbUser, dbPwd)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Str("hostname", clusterNode.Hostname).Msg("node connection failed")
		respondError(w, http.StatusBadGateway, "unable to connect to cluster node")
		return
	}
	defer client.Close()

	start := time.Now()
	rows, cols, err := h.executor.Execute(ctx, client, req.Query)
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		respondError(w, http.StatusBadRequest, "query error: "+err.Error())
		return
	}

	respondOK(w, queryResult{
		Rows:            rows,
		Columns:         cols,
		ExecutionTimeMs: elapsed,
		AuditID:         "",
	})
}

// ValidateQuery checks if a query is safe to execute.
func (h *QueryHandler) ValidateQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query string `json:"query"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxQueryRequestBody)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	valid, msg := h.executor.Validate(req.Query)
	resp := map[string]interface{}{"valid": valid}
	if !valid {
		resp["error"] = msg
	}
	respondOK(w, resp)
}

// GetWhitelist returns predefined safe queries.
func (h *QueryHandler) GetWhitelist(w http.ResponseWriter, r *http.Request) {
	respondOK(w, h.executor.GetWhitelist())
}

func findStoreNodeByHostname(nodes []*store.Node, hostname string) *store.Node {
	for _, n := range nodes {
		if n.Hostname == hostname {
			return n
		}
	}
	return nil
}
