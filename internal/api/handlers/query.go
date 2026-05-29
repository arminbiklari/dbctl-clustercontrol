package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/audit"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/query"
)

// QueryHandler handles remote query execution on nodes
type QueryHandler struct {
	clusters  inventory.ClusterMap
	factory   *mysqlclient.NodeClientFactory
	mgmtUser  string
	mgmtPwd   []byte
	auditLog  *audit.Logger
	executor  *query.Executor
	log       *logger.Logger
}

func NewQueryHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	mgmtUser string,
	mgmtPwd []byte,
	auditLog *audit.Logger,
	executor *query.Executor,
	log *logger.Logger,
) *QueryHandler {
	return &QueryHandler{
		clusters: clusters,
		factory:  factory,
		mgmtUser: mgmtUser,
		mgmtPwd:  mgmtPwd,
		auditLog: auditLog,
		executor: executor,
		log:      log,
	}
}

type queryExecuteRequest struct {
	Query       string `json:"query"`
	Timeout     int    `json:"timeout,omitempty"`
	IsWhitelist bool   `json:"is_whitelist,omitempty"`
}

type queryResult struct {
	Rows            []map[string]interface{} `json:"rows"`
	Columns         []string                 `json:"columns"`
	ExecutionTimeMs int64                    `json:"execution_time_ms"`
	RowsAffected    int64                    `json:"rows_affected,omitempty"`
	AuditID         string                   `json:"audit_id"`
}

// ExecuteQuery executes a query on a specific node
func (h *QueryHandler) ExecuteQuery(w http.ResponseWriter, r *http.Request) {
	if h.mgmtUser == "" {
		respondError(w, http.StatusServiceUnavailable, "query execution disabled: management user not configured")
		return
	}

	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	var req queryExecuteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	// Validate cluster exists
	c, ok := h.clusters[clusterName]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
		return
	}

	_ = c // Use cluster if needed for validation

	// Set timeout
	timeout := 30 * time.Second
	if req.Timeout > 0 && req.Timeout <= 300 {
		timeout = time.Duration(req.Timeout) * time.Second
	}

	// Create audit entry
	auditID := h.auditLog.LogQuery(clusterName, hostname, req.Query, req.IsWhitelist)

	// Execute query with safety checks
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	// Find the node in the cluster
	clusterNode := findNodeByHostname(c.Nodes, hostname)
	if clusterNode == nil {
		h.auditLog.LogQueryResult(auditID, "error", "node not found")
		respondError(w, http.StatusNotFound, "node not found: "+hostname)
		return
	}

	// Create MySQL client for the node
	client, err := h.factory.Connect(ctx, clusterNode, h.mgmtUser, h.mgmtPwd)
	if err != nil {
		h.auditLog.LogQueryResult(auditID, "error", err.Error())
		respondError(w, http.StatusInternalServerError, "failed to connect to node: "+err.Error())
		return
	}
	defer client.Close()

	// Execute with query executor (which applies safety rules)
	start := time.Now()
	rows, cols, err := h.executor.Execute(ctx, client, req.Query, req.IsWhitelist)
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		h.auditLog.LogQueryResult(auditID, "error", err.Error())
		respondError(w, http.StatusBadRequest, "query error: "+err.Error())
		return
	}

	h.auditLog.LogQueryResult(auditID, "success", "")

	result := queryResult{
		Rows:            rows,
		Columns:         cols,
		ExecutionTimeMs: elapsed,
		AuditID:         auditID,
	}

	respondOK(w, result)
}

// ValidateQuery checks if a query is safe to execute
func (h *QueryHandler) ValidateQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query string `json:"query"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}

	valid, msg := h.executor.Validate(req.Query)

	resp := map[string]interface{}{
		"valid": valid,
	}
	if !valid {
		resp["error"] = msg
	}

	respondOK(w, resp)
}

// GetWhitelist returns predefined safe queries
func (h *QueryHandler) GetWhitelist(w http.ResponseWriter, r *http.Request) {
	whitelist := h.executor.GetWhitelist()
	respondOK(w, whitelist)
}

// findNodeByHostname finds a node in the cluster by hostname
func findNodeByHostname(nodes []*inventory.Node, hostname string) *inventory.Node {
	for _, n := range nodes {
		if n.Hostname == hostname {
			return n
		}
	}
	return nil
}
