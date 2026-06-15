package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// NodeHandler handles /api/v1/clusters/{cluster}/nodes/* endpoints.
type NodeHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	jobsMgr *jobs.Manager
	creds   credentials.Provider
	log     *logger.Logger
}

func NewNodeHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	jobsMgr *jobs.Manager,
	creds credentials.Provider,
	log *logger.Logger,
) *NodeHandler {
	return &NodeHandler{repo: repo, factory: factory, jobsMgr: jobsMgr, creds: creds, log: log}
}

type nodeActionRequest struct {
	Action string      `json:"action"`
	Data   interface{} `json:"data,omitempty"`
}

type nodeDetailResponse struct {
	Hostname   string            `json:"hostname"`
	Host       string            `json:"host"`
	Port       int               `json:"port"`
	IsMaster   bool              `json:"is_master"`
	Version    string            `json:"server_version"`
	Uptime     int64             `json:"uptime"`
	Status     interface{}       `json:"status"`
	Variables  map[string]string `json:"variables"`
	Reachable  bool              `json:"reachable"`
	ConnectErr string            `json:"connect_err,omitempty"`
}

// GetNodeDetail returns detailed info for a specific node.
func (h *NodeHandler) GetNodeDetail(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(replPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log)
	status, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	for _, ni := range status.Nodes {
		if ni.Node != nil && ni.Node.Hostname == hostname {
			node := ni.Node
			nodeStatus := ni.Status
			detail := nodeDetailResponse{
				Hostname: node.Hostname,
				Host:     node.Host,
				Port:     node.Port,
				IsMaster: nodeStatus != nil && nodeStatus.IsMaster,
				Version: func() string {
					if nodeStatus != nil {
						return nodeStatus.ServerVersion
					}
					return ""
				}(),
				Status:     nodeStatus,
				Reachable:  nodeStatus != nil && nodeStatus.Reachable,
				ConnectErr: ni.ConnectError,
				Variables:  make(map[string]string),
			}
			respondOK(w, detail)
			return
		}
	}
	respondError(w, http.StatusNotFound, "node not found: "+hostname)
}

// NodeAction handles node operations (maintenance, unmaintenance, promote, drain).
func (h *NodeHandler) NodeAction(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req nodeActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	enrichAuditCtx(r, "node_action", req.Action)

	// Find target node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	job := h.jobsMgr.Create("node_"+req.Action, clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobsMgr.Start(job.ID)

		// Get management credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}
		defer credentials.ZeroBytes(mgmtPwd)

		// Connect to node
		client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
			Hostname: targetNode.Hostname,
			Host:     targetNode.Host,
			Port:     targetNode.Port,
		}, mgmtUser, mgmtPwd)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}
		defer client.Close()

		switch req.Action {
		case "maintenance":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Entering maintenance mode", Target: hostname, Status: "running",
			})
			// SET GLOBAL super_read_only = ON
			_, err := client.ExecContext(ctx, "SET GLOBAL super_read_only = ON")
			if err != nil {
				h.jobsMgr.AddStep(job.ID, jobs.Step{
					Number: 1, Name: "Failed to set super_read_only", Target: hostname, Status: "failed", Detail: err.Error(),
				})
				h.jobsMgr.Fail(job.ID, err)
				return
			}
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "super_read_only enabled", Target: hostname, Status: "ok",
			})
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2, Name: "Node in maintenance mode", Target: hostname, Status: "ok",
			})

		case "unmaintenance":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Exiting maintenance mode", Target: hostname, Status: "running",
			})
			// SET GLOBAL super_read_only = OFF
			_, err := client.ExecContext(ctx, "SET GLOBAL super_read_only = OFF")
			if err != nil {
				h.jobsMgr.AddStep(job.ID, jobs.Step{
					Number: 1, Name: "Failed to disable super_read_only", Target: hostname, Status: "failed", Detail: err.Error(),
				})
				h.jobsMgr.Fail(job.ID, err)
				return
			}
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "super_read_only disabled", Target: hostname, Status: "ok",
			})
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2, Name: "Node out of maintenance mode", Target: hostname, Status: "ok",
			})

		case "drain":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Draining connections", Target: hostname, Status: "running",
			})

			// Protect our own connection so we don't kill the session running the drain.
			var selfID int64
			_ = client.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&selfID)

			rows, err := client.QueryContext(ctx, queries.ShowFullProcessList)
			if err != nil {
				h.jobsMgr.AddStep(job.ID, jobs.Step{
					Number: 1, Name: "Query error", Target: hostname, Status: "failed", Detail: err.Error(),
				})
				h.jobsMgr.Fail(job.ID, err)
				return
			}

			// Collect IDs first — executing KILL while rows is still open on the
			// same connection causes silent failures because the cursor holds the
			// connection busy.
			//
			// Protection logic:
			//   • selfID — never kill our own management session
			//   • system user / Daemon — MySQL internal threads
			//   • replication user + Binlog Dump — actual replica connections from slaves
			//     (distinguished from other Binlog Dump users such as proxysql-mysqlbinlog-user
			//      which are NOT replicas and may safely be killed)
			replUser := c.ReplicationUser
			var toKill []int64
			for rows.Next() {
				var id int64
				var user, host, db, command, state, info string
				var timeSec int
				var timeMs int64
				var rowsSent, rowsExamined int64

				if err := rows.Scan(&id, &user, &host, &db, &command, &timeSec, &state, &info, &timeMs, &rowsSent, &rowsExamined); err != nil {
					continue
				}
				_ = host
				_ = db
				_ = state
				_ = info
				_ = timeSec
				_ = timeMs
				_ = rowsSent
				_ = rowsExamined

				if id == selfID {
					continue
				}
				if user == "system user" || command == "Daemon" {
					continue
				}
				// Only skip Binlog Dump when it belongs to the configured replication user,
				// not for auxiliary users like proxysql-mysqlbinlog-user.
				if replUser != "" && user == replUser &&
					(command == "Binlog Dump" || command == "Binlog Dump GTID") {
					continue
				}

				toKill = append(toKill, id)
			}
			rows.Close() // close before issuing any KILL

			killCount, killErrs := 0, 0
			for _, connID := range toKill {
				if _, err := client.ExecContext(ctx, queries.BuildKillConnection(connID)); err != nil {
					killErrs++
				} else {
					killCount++
				}
			}

			detail := fmt.Sprintf("Killed %d of %d connections", killCount, len(toKill))
			if killErrs > 0 {
				detail += fmt.Sprintf(", %d failed (already gone or no privilege)", killErrs)
			}
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: fmt.Sprintf("Killed %d connections", killCount), Target: hostname, Status: "ok",
				Detail: detail,
			})

		default:
			h.jobsMgr.Fail(job.ID, fmt.Errorf("unknown action: %s", req.Action))
			return
		}

		h.jobsMgr.Complete(job.ID, map[string]interface{}{
			"action":   req.Action,
			"hostname": hostname,
		})
	}()

	respondOK(w, job)
}

// GetVariables returns MySQL GLOBAL variables for a node.
func (h *NodeHandler) GetVariables(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	// Query SHOW GLOBAL VARIABLES
	rows, err := client.QueryContext(ctx, queries.ShowAllGlobalVariables)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	variables := make(map[string]string)
	for rows.Next() {
		var varName, varValue string
		if err := rows.Scan(&varName, &varValue); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}
		variables[varName] = varValue
	}

	respondOK(w, map[string]interface{}{
		"variables": variables,
		"hostname":  hostname,
	})
}

// SetVariable updates a MySQL GLOBAL variable on a node.
func (h *NodeHandler) SetVariable(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	type setVarRequest struct {
		VariableName string `json:"variable_name"`
		NewValue     string `json:"new_value"`
	}
	var req setVarRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	job := h.jobsMgr.Create("set_variable", clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobsMgr.Start(job.ID)
		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Retrieving current value", Target: hostname, Status: "running",
		})

		// Get credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}
		defer credentials.ZeroBytes(mgmtPwd)

		// Connect to node
		client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
			Hostname: targetNode.Hostname,
			Host:     targetNode.Host,
			Port:     targetNode.Port,
		}, mgmtUser, mgmtPwd)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}
		defer client.Close()

		// Get old value
		var varName sql.NullString
		var oldValue sql.NullString
		err = client.QueryRowContext(ctx, fmt.Sprintf("SHOW GLOBAL VARIABLES LIKE '%s'", req.VariableName)).Scan(&varName, &oldValue)
		if err != nil && err != sql.ErrNoRows {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Query error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Retrieved current value", Target: hostname, Status: "ok",
			Detail: fmt.Sprintf("Current: %v", oldValue),
		})

		// Execute SET GLOBAL
		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 2, Name: "Executing SET GLOBAL", Target: hostname, Status: "running",
		})

		setSql := queries.BuildSetGlobalVariable(req.VariableName, req.NewValue)
		_, err = client.ExecContext(ctx, setSql)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2, Name: "SET GLOBAL failed", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 2, Name: "SET GLOBAL successful", Target: hostname, Status: "ok",
		})

		// Verify new value
		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 3, Name: "Verifying new value", Target: hostname, Status: "running",
		})

		var newVarName sql.NullString
		var newValueCheck sql.NullString
		err = client.QueryRowContext(ctx, fmt.Sprintf("SHOW GLOBAL VARIABLES LIKE '%s'", req.VariableName)).Scan(&newVarName, &newValueCheck)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 3, Name: "Verification query error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 3, Name: "Verified new value", Target: hostname, Status: "ok",
			Detail: fmt.Sprintf("New: %v", newValueCheck),
		})

		// Log to PostgreSQL variable_changes table
		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 4, Name: "Recording change in audit log", Target: hostname, Status: "running",
		})

		varChange := &store.VariableChange{
			ClusterName:  clusterName,
			NodeHostname: hostname,
			VariableName: req.VariableName,
			OldValue:     getOptionalString(oldValue),
			NewValue:     req.NewValue,
			ChangedBy:    "system",
			ChangedAt:    time.Now(),
		}

		err = h.repo.InsertVariableChange(ctx, varChange)
		if err != nil {
			h.log.Warn().Err(err).Msg("failed to audit variable change")
			// Don't fail the job, this is non-critical
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 4, Name: "Change recorded", Target: hostname, Status: "ok",
		})

		h.jobsMgr.Complete(job.ID, map[string]interface{}{
			"variable":  req.VariableName,
			"old_value": oldValue.String,
			"new_value": req.NewValue,
		})
	}()

	respondOK(w, job)
}

// GetVariableHistory returns the audit trail of variable changes for a node.
func (h *NodeHandler) GetVariableHistory(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	// Validate cluster exists
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Get limit from query param
	limit := 100
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if _, err := fmt.Sscanf(limitStr, "%d", &limit); err != nil || limit < 1 {
			limit = 100
		}
	}

	changes, err := h.repo.ListVariableChanges(r.Context(), clusterName, hostname, limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondOK(w, changes)
}

// PingNode checks TCP+MySQL reachability of a node using management credentials.
func (h *NodeHandler) PingNode(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == hostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		respondError(w, http.StatusNotFound, "node not found")
		return
	}

	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	start := time.Now()
	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondOK(w, map[string]interface{}{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	defer client.Close()

	if err := client.Ping(ctx); err != nil {
		respondOK(w, map[string]interface{}{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}

	respondOK(w, map[string]interface{}{
		"ok":         true,
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

// Helper: convert sql.NullString to *string
func getOptionalString(ns sql.NullString) *string {
	if ns.Valid {
		return &ns.String
	}
	return nil
}
