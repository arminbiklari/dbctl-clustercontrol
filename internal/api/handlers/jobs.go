package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
)

// JobHandler handles /api/v1/jobs/* endpoints.
type JobHandler struct {
	jobs *jobs.Manager
}

func NewJobHandler(mgr *jobs.Manager) *JobHandler {
	return &JobHandler{jobs: mgr}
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
