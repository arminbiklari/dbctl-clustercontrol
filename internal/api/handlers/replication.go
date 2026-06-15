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
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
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
	NewMaster           string `json:"new_master"`
	Mode                string `json:"mode"`              // "planned" | "emergency" (default: "emergency")
	SkipMasterCheck     bool   `json:"skip_master_check"` // deprecated: prefer mode="planned"
	AllowBackupNode     bool   `json:"allow_backup_node"`
	AllowDataNode       bool   `json:"allow_data_node"`
	WaitTimeout         int    `json:"wait_timeout"`
	ReadOnlyTimeoutSecs int    `json:"read_only_timeout_secs"` // planned mode: replica catch-up budget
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
	enrichAuditCtx(r, "new_master", req.NewMaster)
	enrichAuditCtx(r, "dry_run", dryRun)

	// Resolve both credential sets before spawning goroutine for clean error responses.
	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	mgmtUser, mgmtPwd, mgmtErr := h.creds.GetManagementPassword(r.Context(), c)
	if mgmtErr != nil {
		// Non-fatal: fall back to replication credentials with a warning in job steps.
		mgmtUser = ""
		mgmtPwd = nil
	}

	job := h.jobs.Create("change_master", name)

	go func() {
		defer credentials.ZeroBytes(replPwd)
		defer credentials.ZeroBytes(mgmtPwd)
		h.jobs.Start(job.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log).
			WithManagement(mgmtUser, mgmtPwd).
			WithCheckpointStore(h.repo)
		opts := cluster.ChangeMasterOptions{
			PreferredMaster:           req.NewMaster,
			DryRun:                    dryRun,
			Mode:                      req.Mode,
			AllowBackupNode:           req.AllowBackupNode,
			AllowDataNode:             req.AllowDataNode,
			SkipMasterCheck:           req.SkipMasterCheck,
			ReadOnlyTimeoutSecs:       req.ReadOnlyTimeoutSecs,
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

// SetReplicationDelay sets the replication delay on a replica node.
func (h *ReplicationHandler) SetReplicationDelay(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	type delayRequest struct {
		DelaySec int `json:"delay_seconds"`
	}
	var req delayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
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

	job := h.jobs.Create("set_replication_delay", clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobs.Start(job.ID)
		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Setting replication delay", Target: hostname, Status: "running",
		})

		// Get management credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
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
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
			return
		}
		defer client.Close()

		// Detect MySQL version
		var version string
		err = client.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version)
		if err != nil {
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Version detection failed", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
			return
		}

		// Build appropriate SQL for version
		var delaySql string
		if version[0] == '8' {
			delaySql = fmt.Sprintf("CHANGE REPLICATION SOURCE TO SOURCE_DELAY = %d", req.DelaySec)
		} else {
			delaySql = fmt.Sprintf("CHANGE MASTER TO MASTER_DELAY = %d", req.DelaySec)
		}

		_, err = client.ExecContext(ctx, delaySql)
		if err != nil {
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Delay config failed", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
			return
		}

		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Replication delay configured", Target: hostname, Status: "ok",
		})

		h.jobs.Complete(job.ID, map[string]interface{}{
			"delay_seconds": req.DelaySec,
		})
	}()

	respondOK(w, job)
}

// StopReplica stops replication on a node.
func (h *ReplicationHandler) StopReplica(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	type replicaRequest struct {
		Channel string `json:"channel,omitempty"`
	}
	var req replicaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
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

	job := h.jobs.Create("stop_replica", clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobs.Start(job.ID)
		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Stopping replication", Target: hostname, Status: "running",
		})

		// Get management credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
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
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
			return
		}
		defer client.Close()

		// Execute STOP REPLICA (try 8.0 first, then fallback to 5.7)
		stopSql := `STOP REPLICA`
		if req.Channel != "" {
			stopSql += ` FOR CHANNEL '` + req.Channel + `'`
		}

		_, err = client.ExecContext(ctx, stopSql)
		if err != nil {
			// Try 5.7 syntax
			stopSql = `STOP SLAVE`
			if req.Channel != "" {
				stopSql += ` FOR CHANNEL '` + req.Channel + `'`
			}
			_, err = client.ExecContext(ctx, stopSql)
			if err != nil {
				h.jobs.AddStep(job.ID, jobs.Step{
					Number: 1, Name: "Stop replica failed", Target: hostname, Status: "failed", Detail: err.Error(),
				})
				h.jobs.Fail(job.ID, err)
				return
			}
		}

		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Replication stopped", Target: hostname, Status: "ok",
		})

		h.jobs.Complete(job.ID, nil)
	}()

	respondOK(w, job)
}

// StartReplica starts replication on a node.
func (h *ReplicationHandler) StartReplica(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	type replicaRequest struct {
		Channel string `json:"channel,omitempty"`
	}
	var req replicaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	c, err := h.clusterOrError(w, r, clusterName)
	if err != nil {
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

	job := h.jobs.Create("start_replica", clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobs.Start(job.ID)
		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Starting replication", Target: hostname, Status: "running",
		})

		// Get management credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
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
			h.jobs.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobs.Fail(job.ID, err)
			return
		}
		defer client.Close()

		// Execute START REPLICA (try 8.0 first, then fallback to 5.7)
		startSql := `START REPLICA`
		if req.Channel != "" {
			startSql += ` FOR CHANNEL '` + req.Channel + `'`
		}

		_, err = client.ExecContext(ctx, startSql)
		if err != nil {
			// Try 5.7 syntax
			startSql = `START SLAVE`
			if req.Channel != "" {
				startSql += ` FOR CHANNEL '` + req.Channel + `'`
			}
			_, err = client.ExecContext(ctx, startSql)
			if err != nil {
				h.jobs.AddStep(job.ID, jobs.Step{
					Number: 1, Name: "Start replica failed", Target: hostname, Status: "failed", Detail: err.Error(),
				})
				h.jobs.Fail(job.ID, err)
				return
			}
		}

		h.jobs.AddStep(job.ID, jobs.Step{
			Number: 1, Name: "Replication started", Target: hostname, Status: "ok",
		})

		h.jobs.Complete(job.ID, nil)
	}()

	respondOK(w, job)
}
