package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/wallex/dbctl/internal/cluster"
	"github.com/wallex/dbctl/internal/credentials"
	"github.com/wallex/dbctl/internal/inventory"
	"github.com/wallex/dbctl/internal/logger"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
)

// ClusterHandler handles /api/v1/clusters/* endpoints.
type ClusterHandler struct {
	clusters inventory.ClusterMap
	creds    credentials.Provider
	factory  *mysqlclient.NodeClientFactory
	log      *logger.Logger
}

func NewClusterHandler(
	clusters inventory.ClusterMap,
	creds credentials.Provider,
	factory *mysqlclient.NodeClientFactory,
	log *logger.Logger,
) *ClusterHandler {
	return &ClusterHandler{clusters: clusters, creds: creds, factory: factory, log: log}
}

type clusterSummary struct {
	Name            string `json:"name"`
	InstanceName    string `json:"instance_name"`
	NodeCount       int    `json:"node_count"`
	ReplicationUser string `json:"replication_user"`
	DatabaseCount   int    `json:"database_count"`
}

// List returns all clusters from inventory.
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

// Get returns inventory details for a single cluster.
func (h *ClusterHandler) Get(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	respondOK(w, c)
}

// Status returns live per-node replication status.
func (h *ClusterHandler) Status(w http.ResponseWriter, r *http.Request) {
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

// ListNodes returns the inventory node list for a cluster.
func (h *ClusterHandler) ListNodes(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, ok := h.clusters[name]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+name)
		return
	}
	respondOK(w, c.Nodes)
}
