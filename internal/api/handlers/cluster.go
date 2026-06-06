package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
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

// List returns the clusters the caller may access (summaries only, no
// credentials). Results are filtered by the user's per-cluster ACL so a scoped
// user only ever sees their own clusters; a "*" ACL (admin / wildcard) sees all.
func (h *ClusterHandler) List(w http.ResponseWriter, r *http.Request) {
	summaries, err := h.repo.List(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	user := apimiddleware.GetUser(r)
	filtered := make([]*store.ClusterSummary, 0, len(summaries))
	for _, s := range summaries {
		if user == nil || user.CanAccessCluster(s.Name) {
			filtered = append(filtered, s)
		}
	}
	respondOK(w, filtered)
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

// statusResponse is the cluster status enriched with a freshness indicator. The
// embedded InspectResult keeps the JSON shape backward-compatible with the live
// endpoint it replaced; CapturedAt/DataAgeSeconds report how old the data is.
type statusResponse struct {
	*cluster.InspectResult
	CapturedAt     *time.Time `json:"captured_at,omitempty"`
	DataAgeSeconds float64    `json:"data_age_seconds"`
}

// Status returns per-node replication status read from PostgreSQL. The data is
// produced by the cluster_poll scheduler probe rather than queried live, so the
// dashboard never connects to MySQL on a page view.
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

	samples, err := h.repo.LatestNodeStatusSamples(r.Context(), name)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	byHost := make(map[string]*store.NodeStatusSample, len(samples))
	var latest time.Time
	for _, s := range samples {
		byHost[s.NodeHostname] = s
		if s.CapturedAt.After(latest) {
			latest = s.CapturedAt
		}
	}

	result := &cluster.InspectResult{
		ClusterName:  c.Name,
		InstanceName: c.InstanceName,
		Nodes:        make([]*cluster.NodeInspection, 0, len(c.Nodes)),
	}
	for _, node := range c.Nodes {
		result.Nodes = append(result.Nodes, nodeInspectionFromSample(node, byHost[node.Hostname]))
	}

	resp := statusResponse{InspectResult: result}
	if !latest.IsZero() {
		resp.CapturedAt = &latest
		resp.DataAgeSeconds = time.Since(latest).Seconds()
	}
	respondOK(w, resp)
}

// nodeInspectionFromSample maps a stored status sample back to the live-shaped
// NodeInspection the frontend expects. A nil sample means the scheduler has not
// polled this node yet.
func nodeInspectionFromSample(node *store.Node, s *store.NodeStatusSample) *cluster.NodeInspection {
	ni := &cluster.NodeInspection{Node: node}
	if s == nil {
		ni.ConnectError = "awaiting first poll"
		return ni
	}
	if s.ConnectError != nil && !s.Reachable {
		ni.ConnectError = *s.ConnectError
	}
	ns := &replication.NodeStatus{
		Hostname:  node.Hostname,
		Host:      node.Host,
		Reachable: s.Reachable,
		IsMaster:  s.IsMaster,
	}
	if s.Role != nil {
		ns.Role = *s.Role
	}
	if s.ServerVersion != nil {
		ns.ServerVersion = *s.ServerVersion
	}
	if !s.IsMaster && s.SecondsBehind != nil {
		rs := &replication.Status{SecondsBehindSource: *s.SecondsBehind}
		if s.IORunning != nil {
			rs.IORunning = *s.IORunning
		}
		if s.SQLRunning != nil {
			rs.SQLRunning = *s.SQLRunning
		}
		if s.GTIDExecuted != nil {
			rs.ExecutedGTIDSet = *s.GTIDExecuted
		}
		ns.ReplicaStatus = rs
	}
	ni.Status = ns
	return ni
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
