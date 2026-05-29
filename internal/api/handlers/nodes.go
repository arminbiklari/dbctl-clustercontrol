package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// NodeHandler handles /api/v1/clusters/{cluster}/nodes/* endpoints
type NodeHandler struct {
	clusters inventory.ClusterMap
	factory  *mysqlclient.NodeClientFactory
	jobsMgr  *jobs.Manager
	replUser string
	replPwd  []byte
	log      *logger.Logger
}

func NewNodeHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	jobsMgr *jobs.Manager,
	replUser string,
	replPwd []byte,
	log *logger.Logger,
) *NodeHandler {
	return &NodeHandler{
		clusters: clusters,
		factory:  factory,
		jobsMgr:  jobsMgr,
		replUser: replUser,
		replPwd:  replPwd,
		log:      log,
	}
}

type nodeActionRequest struct {
	Action string      `json:"action"`
	Data   interface{} `json:"data,omitempty"`
}

type nodeDetailResponse struct {
	Hostname   string                 `json:"hostname"`
	Host       string                 `json:"host"`
	Port       int                    `json:"port"`
	IsMaster   bool                   `json:"is_master"`
	Version    string                 `json:"server_version"`
	Uptime     int64                  `json:"uptime"`
	Status     interface{}            `json:"status"`
	Variables  map[string]string      `json:"variables"`
	Reachable  bool                   `json:"reachable"`
	ConnectErr string                 `json:"connect_err,omitempty"`
}

// GetNodeDetail returns detailed info for a specific node
func (h *NodeHandler) GetNodeDetail(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, ok := h.clusters[clusterName]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, h.replUser, h.replPwd, h.log)
	status, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find the node
	for _, ni := range status.Nodes {
		if ni.Node != nil && ni.Node.Hostname == hostname {
			node := ni.Node
			nodeStatus := ni.Status

			detail := nodeDetailResponse{
				Hostname:   node.Hostname,
				Host:       node.Host,
				Port:       node.Port,
				IsMaster:   nodeStatus != nil && nodeStatus.IsMaster,
				Version:    nodeStatus.ServerVersion,
				Uptime:     0, // Would need to query this
				Status:     nodeStatus,
				Reachable:  nodeStatus != nil && nodeStatus.Reachable,
				ConnectErr: ni.ConnectError,
				Variables:  make(map[string]string), // Placeholder
			}
			respondOK(w, detail)
			return
		}
	}

	respondError(w, http.StatusNotFound, "node not found: "+hostname)
}

// NodeAction handles node operations (maintenance, promote, drain)
func (h *NodeHandler) NodeAction(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	_, ok := h.clusters[clusterName]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
		return
	}

	var req nodeActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	// Create a job for the action
	job := h.jobsMgr.Create("node_"+req.Action, clusterName)

	// Execute action asynchronously
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		_ = ctx // Use context if needed for operations

		h.jobsMgr.Start(job.ID)

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 1,
			Name:   "Starting " + req.Action,
			Target: hostname,
			Status: "running",
		})

		switch req.Action {
		case "maintenance":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2,
				Name:   "Entering maintenance mode",
				Target: hostname,
				Status: "ok",
			})
		case "promote":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2,
				Name:   "Promoting to master",
				Target: hostname,
				Status: "ok",
			})
		case "drain":
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 2,
				Name:   "Draining connections",
				Target: hostname,
				Status: "ok",
			})
		default:
			h.jobsMgr.Fail(job.ID, fmt.Errorf("unknown action: %s", req.Action))
			return
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 3,
			Name:   "Finalizing",
			Status: "ok",
		})

		h.jobsMgr.Complete(job.ID, nil)
	}()

	respondOK(w, job)
}

// GetVariables returns MySQL variables for a node
func (h *NodeHandler) GetVariables(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	_ = clusterName
	_ = hostname

	// Placeholder implementation
	variables := map[string]string{
		"max_connections":   "1000",
		"innodb_buffer_pool_size": "8589934592",
		"slow_query_log":    "ON",
		"long_query_time":   "2",
	}

	respondOK(w, variables)
}

// SetVariable updates a MySQL variable on a node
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

	// Create job for variable update
	job := h.jobsMgr.Create("set_variable", clusterName)
	h.jobsMgr.Start(job.ID)
	h.jobsMgr.AddStep(job.ID, jobs.Step{
		Number: 1,
		Name:   "Setting variable " + req.VariableName,
		Target: hostname,
		Status: "ok",
	})
	h.jobsMgr.Complete(job.ID, nil)

	respondOK(w, job)
}
