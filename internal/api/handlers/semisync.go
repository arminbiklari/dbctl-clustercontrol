package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// SemiSyncHandler handles /api/v1/clusters/{cluster}/semi-sync/* endpoints.
type SemiSyncHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewSemiSyncHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *SemiSyncHandler {
	return &SemiSyncHandler{repo: repo, factory: factory, creds: creds, log: log}
}

type semiSyncNodeStatus struct {
	Hostname string                      `json:"hostname"`
	Status   *replication.SemiSyncStatus `json:"status,omitempty"`
	Error    string                      `json:"error,omitempty"`
}

// GetStatus returns semi-sync plugin state for every node in the cluster.
func (h *SemiSyncHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	results := make([]semiSyncNodeStatus, 0, len(c.Nodes))
	for _, node := range c.Nodes {
		ns := semiSyncNodeStatus{Hostname: node.Hostname}
		client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
			Hostname: node.Hostname,
			Host:     node.Host,
			Port:     node.Port,
		}, replUser, replPwd)
		if err != nil {
			ns.Error = err.Error()
			results = append(results, ns)
			continue
		}
		status, err := replication.GetSemiSyncStatus(ctx, client)
		client.Close()
		if err != nil {
			ns.Error = err.Error()
		} else {
			ns.Status = status
		}
		results = append(results, ns)
	}
	respondOK(w, results)
}

type semiSyncConfigureRequest struct {
	MasterHost  string `json:"master_host"`
	ReplicaHost string `json:"replica_host"`
	Enabled     bool   `json:"enabled"`
}

// Configure enables or disables semi-sync replication between two nodes.
// Enabling: installs plugin (idempotent) and turns on semi-sync master + slave.
// Disabling: turns off semi-sync on both nodes.
func (h *SemiSyncHandler) Configure(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req semiSyncConfigureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.MasterHost == "" || req.ReplicaHost == "" {
		respondError(w, http.StatusBadRequest, "master_host and replica_host are required")
		return
	}

	var masterNode, replicaNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == req.MasterHost {
			masterNode = n
		}
		if n.Hostname == req.ReplicaHost {
			replicaNode = n
		}
	}
	if masterNode == nil {
		respondError(w, http.StatusNotFound, "master_host not found in cluster")
		return
	}
	if replicaNode == nil {
		respondError(w, http.StatusNotFound, "replica_host not found in cluster")
		return
	}

	// Require live DB superuser credentials; no fallback to the stored management
	// password for write operations.
	mgmtUser, mgmtPwd, ok := requireSuperuser(w, r)
	if !ok {
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	type nodeResult struct {
		Hostname string `json:"hostname"`
		Action   string `json:"action"`
		OK       bool   `json:"ok"`
		Error    string `json:"error,omitempty"`
	}
	results := make([]nodeResult, 0, 2)

	connectMgmt := func(node *store.Node) (*mysqlclient.NodeClient, error) {
		return h.factory.Connect(ctx, mysqlclient.NodeAddr{
			Hostname: node.Hostname,
			Host:     node.Host,
			Port:     node.Port,
		}, mgmtUser, mgmtPwd)
	}

	// Configure master node.
	masterClient, err := connectMgmt(masterNode)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connect to master: "+err.Error())
		return
	}
	if req.Enabled {
		err = replication.EnableSemiSyncMaster(ctx, masterClient, false)
	} else {
		replication.DisableSemiSync(ctx, masterClient)
	}
	masterClient.Close()
	mr := nodeResult{Hostname: req.MasterHost, Action: "master", OK: err == nil}
	if err != nil {
		mr.Error = err.Error()
	}
	results = append(results, mr)

	// Record variable change for audit trail.
	if err == nil {
		val := "OFF"
		if req.Enabled {
			val = "ON"
		}
		h.repo.InsertVariableChange(ctx, &store.VariableChange{ //nolint:errcheck
			ClusterName:  clusterName,
			NodeHostname: req.MasterHost,
			VariableName: "rpl_semi_sync_master_enabled",
			NewValue:     val,
			ChangedBy:    "api",
		})
	}

	// Configure replica node.
	replicaClient, err := connectMgmt(replicaNode)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connect to replica: "+err.Error())
		return
	}
	if req.Enabled {
		err = replication.EnableSemiSyncSlave(ctx, replicaClient)
	} else {
		replication.DisableSemiSync(ctx, replicaClient)
	}
	replicaClient.Close()
	rr := nodeResult{Hostname: req.ReplicaHost, Action: "slave", OK: err == nil}
	if err != nil {
		rr.Error = err.Error()
	}
	results = append(results, rr)

	respondOK(w, map[string]interface{}{"configured": results, "enabled": req.Enabled})
}
