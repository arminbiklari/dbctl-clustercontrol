package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// JobHandler handles /api/v1/jobs/* endpoints.
type JobHandler struct {
	jobs *jobs.Manager
	repo store.ClusterRepo
}

func NewJobHandler(mgr *jobs.Manager, repo store.ClusterRepo) *JobHandler {
	return &JobHandler{jobs: mgr, repo: repo}
}

// List returns all jobs newest-first.
func (h *JobHandler) List(w http.ResponseWriter, r *http.Request) {
	respondOK(w, h.jobs.List())
}

// Get returns a single job by ID.
func (h *JobHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job := h.jobs.Get(id)
	if job == nil {
		respondError(w, http.StatusNotFound, "job not found: "+id)
		return
	}
	respondOK(w, job)
}

// ListScheduled returns recent executions of the recurring scheduler probes
// (cluster_poll, slow_query, table_stat, index_usage). Supports ?limit=N.
func (h *JobHandler) ListScheduled(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	runs, err := h.repo.ListScheduledRuns(r.Context(), limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []*store.ScheduledRun{}
	}
	respondOK(w, runs)
}
