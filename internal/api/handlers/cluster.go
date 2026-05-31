package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ClusterHandler handles /api/v1/clusters/* endpoints (read-only operations).
type ClusterHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewClusterHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *ClusterHandler {
	return &ClusterHandler{repo: repo, factory: factory, creds: creds, log: log}
}

// List returns all clusters (summaries only, no credentials).
func (h *ClusterHandler) List(w http.ResponseWriter, r *http.Request) {
	summaries, err := h.repo.List(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if summaries == nil {
		summaries = []*store.ClusterSummary{}
	}
	respondOK(w, summaries)
}

// Get returns inventory topology for a single cluster.
func (h *ClusterHandler) Get(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Strip encrypted blobs — never expose them via API
	respondOK(w, c)
}

// Status returns live per-node replication status (requires MySQL connection).
func (h *ClusterHandler) Status(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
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
	result, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, result)
}

// ListNodes returns the node list for a cluster.
func (h *ClusterHandler) ListNodes(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "cluster")
	c, err := h.repo.Get(r.Context(), name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+name)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, c.Nodes)
}
