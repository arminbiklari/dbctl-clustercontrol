package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ReplicationHandler handles /api/v1/clusters/{cluster}/replication/* endpoints.
type ReplicationHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	jobs    *jobs.Manager
	log     *logger.Logger
}

func NewReplicationHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	jobMgr *jobs.Manager,
	log *logger.Logger,
) *ReplicationHandler {
	return &ReplicationHandler{repo: repo, factory: factory, creds: creds, jobs: jobMgr, log: log}
}

// Status returns live replication status for all nodes.
func (h *ReplicationHandler) Status(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, err := h.clusterOrError(w, r, name)
	if err != nil {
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
	c, err := h.clusterOrError(w, r, name)
	if err != nil {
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

// ChangeMaster executes a change-master operation asynchronously.
func (h *ReplicationHandler) ChangeMaster(w http.ResponseWriter, r *http.Request) {
	h.changeMasterInternal(w, r, false)
}

// ChangeMasterDryRun runs the workflow in dry-run mode.
func (h *ReplicationHandler) ChangeMasterDryRun(w http.ResponseWriter, r *http.Request) {
	h.changeMasterInternal(w, r, true)
}

func (h *ReplicationHandler) changeMasterInternal(w http.ResponseWriter, r *http.Request, dryRun bool) {
	name := chi.URLParam(r, "cluster")
	c, err := h.clusterOrError(w, r, name)
	if err != nil {
		return
	}

	var req changeMasterRequest
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
			return
		}
	}
	if req.WaitTimeout == 0 {
		req.WaitTimeout = 30
	}

	// Resolve credentials before spawning goroutine so we get a clean error response
	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}

	job := h.jobs.Create("change_master", name)

	go func() {
		defer credentials.ZeroBytes(replPwd)
		h.jobs.Start(job.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log)
		opts := cluster.ChangeMasterOptions{
			PreferredMaster:           req.NewMaster,
			DryRun:                    dryRun,
			AllowBackupNode:           req.AllowBackupNode,
			AllowDataNode:             req.AllowDataNode,
			SkipMasterCheck:           req.SkipMasterCheck,
			WaitReplicaTimeoutSeconds: req.WaitTimeout,
		}
		result, err := mgr.ChangeMaster(ctx, opts)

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

func (h *ReplicationHandler) clusterOrError(w http.ResponseWriter, r *http.Request, name string) (*store.Cluster, error) {
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
		} else {
			respondError(w, http.StatusInternalServerError, err.Error())
		}
		return nil, err
	}
	return c, nil
}
