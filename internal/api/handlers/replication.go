package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/wallex/dbctl/internal/cluster"
	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	"github.com/wallex/dbctl/internal/jobs"
	"github.com/wallex/dbctl/internal/logger"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
	"github.com/wallex/dbctl/internal/mysql/replication"
)

// ReplicationHandler handles /api/v1/clusters/{cluster}/replication/* endpoints.
type ReplicationHandler struct {
	clusters inventory.ClusterMap
	creds    credentials.Provider
	factory  *mysqlclient.NodeClientFactory
	jobs     *jobs.Manager
	log      *logger.Logger
}

func NewReplicationHandler(
	clusters inventory.ClusterMap,
	creds credentials.Provider,
	factory *mysqlclient.NodeClientFactory,
	jobMgr *jobs.Manager,
	log *logger.Logger,
) *ReplicationHandler {
	return &ReplicationHandler{clusters: clusters, creds: creds, factory: factory, jobs: jobMgr, log: log}
}

// Status returns replication status for all nodes.
func (h *ReplicationHandler) Status(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.creds, h.factory, h.log)
	result, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, result)
}

// Candidates ranks replica nodes for master promotion.
func (h *ReplicationHandler) Candidates(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.creds, h.factory, h.log)
	inspection, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	isBackup := map[string]bool{}
	isData := map[string]bool{}
	for _, n := range c.Nodes {
		isBackup[n.Hostname] = n.IsBackupNode
		isData[n.Hostname] = n.IsDataNode
	}
	var statuses []*replication.NodeStatus
	for _, ni := range inspection.Nodes {
		if ni.Status != nil {
			statuses = append(statuses, ni.Status)
		}
	}
	ranked := replication.RankCandidates(statuses, isBackup, isData, replication.DefaultAnalyzeOptions())
	respondOK(w, ranked)
}

type changeMasterRequest struct {
	NewMaster       string `json:"new_master"`
	SkipMasterCheck bool   `json:"skip_master_check"`
	AllowBackupNode bool   `json:"allow_backup_node"`
	AllowDataNode   bool   `json:"allow_data_node"`
	WaitTimeout     int    `json:"wait_timeout"`
}

// ChangeMaster executes a change-master operation asynchronously and returns a job ID.
func (h *ReplicationHandler) ChangeMaster(w http.ResponseWriter, r *http.Request) {
	h.changeMasterInternal(w, r, false)
}

// ChangeMasterDryRun runs the change-master workflow in dry-run mode.
func (h *ReplicationHandler) ChangeMasterDryRun(w http.ResponseWriter, r *http.Request) {
	h.changeMasterInternal(w, r, true)
}

func (h *ReplicationHandler) changeMasterInternal(w http.ResponseWriter, r *http.Request, dryRun bool) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}

	var req changeMasterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && r.ContentLength > 0 {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if req.WaitTimeout == 0 {
		req.WaitTimeout = 30
	}

	job := h.jobs.Create("change_master", name)

	// Run asynchronously so the HTTP response returns immediately with the job ID.
	go func() {
		h.jobs.Start(job.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		mgr := cluster.NewManager(c, h.creds, h.factory, h.log)
		opts := cluster.ChangeMasterOptions{
			PreferredMaster:           req.NewMaster,
			DryRun:                    dryRun,
			AllowBackupNode:           req.AllowBackupNode,
			AllowDataNode:             req.AllowDataNode,
			SkipMasterCheck:           req.SkipMasterCheck,
			WaitReplicaTimeoutSeconds: req.WaitTimeout,
		}
		result, err := mgr.ChangeMaster(ctx, opts)

		// Propagate job steps
		if result != nil {
			for _, s := range result.Steps {
				status := "ok"
				if !s.OK {
					status = "failed"
				}
				h.jobs.AddStep(job.ID, jobs.Step{
					Number: s.Number,
					Name:   s.Name,
					Target: s.Target,
					Status: status,
					Detail: s.Detail,
				})
			}
		}
		if err != nil {
			h.jobs.Fail(job.ID, err)
			return
		}
		h.jobs.Complete(job.ID, result)
	}()

	respondAccepted(w, map[string]string{"job_id": job.ID})
}
