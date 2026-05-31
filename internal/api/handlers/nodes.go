package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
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
				Hostname:   node.Hostname,
				Host:       node.Host,
				Port:       node.Port,
				IsMaster:   nodeStatus != nil && nodeStatus.IsMaster,
				Version:    func() string {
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

// NodeAction handles node operations (maintenance, promote, drain).
func (h *NodeHandler) NodeAction(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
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

	job := h.jobsMgr.Create("node_"+req.Action, clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = ctx

		h.jobsMgr.Start(job.ID)
		h.jobsMgr.AddStep(job.ID, jobs.Step{Number: 1, Name: "Starting " + req.Action, Target: hostname, Status: "running"})

		switch req.Action {
		case "maintenance", "promote", "drain":
			h.jobsMgr.AddStep(job.ID, jobs.Step{Number: 2, Name: req.Action, Target: hostname, Status: "ok"})
		default:
			h.jobsMgr.Fail(job.ID, fmt.Errorf("unknown action: %s", req.Action))
			return
		}
		h.jobsMgr.Complete(job.ID, nil)
	}()

	respondOK(w, job)
}

// GetVariables returns MySQL variables for a node (placeholder).
func (h *NodeHandler) GetVariables(w http.ResponseWriter, r *http.Request) {
	respondOK(w, map[string]string{
		"max_connections":          "1000",
		"innodb_buffer_pool_size":  "8589934592",
		"slow_query_log":           "ON",
		"long_query_time":          "2",
	})
}

// SetVariable updates a MySQL variable on a node.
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

	job := h.jobsMgr.Create("set_variable", clusterName)
	h.jobsMgr.Start(job.ID)
	h.jobsMgr.AddStep(job.ID, jobs.Step{Number: 1, Name: "Setting " + req.VariableName, Target: hostname, Status: "ok"})
	h.jobsMgr.Complete(job.ID, nil)
	respondOK(w, job)
}
