package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// QueryHandler handles remote query execution on nodes.
type QueryHandler struct {
	repo     store.ClusterRepo
	factory  *mysqlclient.NodeClientFactory
	creds    credentials.Provider
	auditLog *audit.Logger
	executor *query.Executor
	log      *logger.Logger
}

func NewQueryHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	auditLog *audit.Logger,
	executor *query.Executor,
	log *logger.Logger,
) *QueryHandler {
	return &QueryHandler{
		repo:     repo,
		factory:  factory,
		creds:    creds,
		auditLog: auditLog,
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

	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		h.log.Error().Err(err).Str("cluster", clusterName).Msg("management credential lookup failed")
		respondError(w, http.StatusServiceUnavailable, "credentials unavailable for cluster")
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	if mgmtUser == "" {
		respondError(w, http.StatusServiceUnavailable, "query execution disabled: management user not configured")
		return
	}

	timeout := 30 * time.Second
	if req.Timeout > 0 && req.Timeout <= maxQueryTimeoutSeconds {
		timeout = time.Duration(req.Timeout) * time.Second
	}

	auditID := h.auditLog.LogQuery(clusterName, hostname, req.Query, false)

	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	clusterNode := findStoreNodeByHostname(c.Nodes, hostname)
	if clusterNode == nil {
		h.auditLog.LogQueryResult(auditID, "error", "node not found")
		respondError(w, http.StatusNotFound, "node not found: "+hostname)
		return
	}

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: clusterNode.Hostname,
		Host:     clusterNode.Host,
		Port:     clusterNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		h.auditLog.LogQueryResult(auditID, "error", err.Error())
		// 502 Bad Gateway: dbctld could not reach the MySQL node it is proxying to.
		// The internal hostname/error is logged, not returned to the client.
		h.log.Error().Err(err).Str("cluster", clusterName).Str("hostname", clusterNode.Hostname).Msg("node connection failed")
		respondError(w, http.StatusBadGateway, "unable to connect to cluster node")
		return
	}
	defer client.Close()

	start := time.Now()
	rows, cols, err := h.executor.Execute(ctx, client, req.Query)
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		h.auditLog.LogQueryResult(auditID, "error", err.Error())
		respondError(w, http.StatusBadRequest, "query error: "+err.Error())
		return
	}

	h.auditLog.LogQueryResult(auditID, "success", "")
	respondOK(w, queryResult{
		Rows:            rows,
		Columns:         cols,
		ExecutionTimeMs: elapsed,
		AuditID:         auditID,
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
