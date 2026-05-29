package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// ClusterHandler handles /api/v1/clusters/* endpoints.
type ClusterHandler struct {
	clusters inventory.ClusterMap
	factory  *mysqlclient.NodeClientFactory
	replUser string
	replPwd  []byte
	log      *logger.Logger
}

func NewClusterHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	replUser string,
	replPwd []byte,
	log *logger.Logger,
) *ClusterHandler {
	return &ClusterHandler{clusters: clusters, factory: factory, replUser: replUser, replPwd: replPwd, log: log}
}

type clusterSummary struct {
	Name            string `json:"name"`
	InstanceName    string `json:"instance_name"`
	NodeCount       int    `json:"node_count"`
	ReplicationUser string `json:"replication_user"`
	DatabaseCount   int    `json:"database_count"`
}

// List returns all clusters from the inventory (no MySQL connection needed).
func (h *ClusterHandler) List(w http.ResponseWriter, r *http.Request) {
	summaries := make([]clusterSummary, 0, len(h.clusters))
	for name, c := range h.clusters {
		summaries = append(summaries, clusterSummary{
			Name:            name,
			InstanceName:    c.InstanceName,
			NodeCount:       len(c.Nodes),
			ReplicationUser: c.ReplicationUser,
			DatabaseCount:   len(c.Databases),
		})
	}
	respondOK(w, summaries)
}

// Get returns inventory topology for a single cluster (no MySQL connection needed).
func (h *ClusterHandler) Get(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	respondOK(w, c)
}

// Status returns live per-node replication status (requires MySQL connection).
func (h *ClusterHandler) Status(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, h.replUser, h.replPwd, h.log)
	result, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, result)
}

// ListNodes returns the inventory node list (no MySQL connection needed).
func (h *ClusterHandler) ListNodes(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	respondOK(w, c.Nodes)
}
