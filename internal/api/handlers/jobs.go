package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/jobs"
)

// TaskController is the subset of the scheduler the API needs to list, edit, and
// trigger scheduled tasks. *scheduler.Scheduler satisfies it. It is nil when the
// collection scheduler is disabled.
type TaskController interface {
	ListTasks(ctx context.Context) ([]*store.ScheduledTaskDefinition, error)
	UpdateTask(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error
	TriggerNow(ctx context.Context, key string) error
}

// JobHandler handles /api/v1/jobs/* and /api/v1/reports/* endpoints.
type JobHandler struct {
	jobs  *jobs.Manager
	repo  store.ClusterRepo
	tasks TaskController // may be nil when the scheduler is disabled
}

func NewJobHandler(mgr *jobs.Manager, repo store.ClusterRepo, tasks TaskController) *JobHandler {
	return &JobHandler{jobs: mgr, repo: repo, tasks: tasks}
}

// List returns all async jobs newest-first.
func (h *JobHandler) List(w http.ResponseWriter, r *http.Request) {
	respondOK(w, h.jobs.List())
}

// Get returns a single async job by ID.
func (h *JobHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job := h.jobs.Get(id)
	if job == nil {
		respondError(w, http.StatusNotFound, "job not found: "+id)
		return
	}
	respondOK(w, job)
}

// ListScheduled returns recent executions of the recurring scheduler tasks.
// Supports ?limit=N.
func (h *JobHandler) ListScheduled(w http.ResponseWriter, r *http.Request) {
	runs, err := h.repo.ListScheduledRuns(r.Context(), queryLimit(r, 100, 1000))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []*store.ScheduledRun{}
	}
	respondOK(w, runs)
}

// ListTasks returns every scheduled task definition enriched with schedule, next
// run, last run, and status — the Scheduled Tasks table.
func (h *JobHandler) ListTasks(w http.ResponseWriter, r *http.Request) {
	if h.tasks == nil {
		respondError(w, http.StatusServiceUnavailable, "collection scheduler is disabled")
		return
	}
	defs, err := h.tasks.ListTasks(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if defs == nil {
		defs = []*store.ScheduledTaskDefinition{}
	}
	respondOK(w, defs)
}

// UpdateTask edits a task's schedule (enable/disable, interval). Body fields are
// optional; omitted fields are left unchanged.
func (h *JobHandler) UpdateTask(w http.ResponseWriter, r *http.Request) {
	if h.tasks == nil {
		respondError(w, http.StatusServiceUnavailable, "collection scheduler is disabled")
		return
	}
	key := chi.URLParam(r, "key")
	var req struct {
		Enabled         *bool `json:"enabled"`
		IntervalSeconds *int  `json:"interval_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.IntervalSeconds != nil && *req.IntervalSeconds < 0 {
		respondError(w, http.StatusBadRequest, "interval_seconds must be >= 0")
		return
	}
	if err := h.tasks.UpdateTask(r.Context(), key, req.Enabled, req.IntervalSeconds); err != nil {
		if errors.Is(err, scheduler.ErrUnknownTask) || errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "unknown task: "+key)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"status": "updated", "key": key})
}

// TriggerTask runs a task immediately, regardless of its schedule.
func (h *JobHandler) TriggerTask(w http.ResponseWriter, r *http.Request) {
	if h.tasks == nil {
		respondError(w, http.StatusServiceUnavailable, "collection scheduler is disabled")
		return
	}
	key := chi.URLParam(r, "key")
	switch err := h.tasks.TriggerNow(r.Context(), key); {
	case err == nil:
		respondAccepted(w, map[string]string{"status": "triggered", "key": key})
	case errors.Is(err, scheduler.ErrTaskRunning):
		respondError(w, http.StatusConflict, "task already running: "+key)
	case errors.Is(err, scheduler.ErrUnknownTask), errors.Is(err, store.ErrNotFound):
		respondError(w, http.StatusNotFound, "unknown task: "+key)
	default:
		respondError(w, http.StatusInternalServerError, err.Error())
	}
}

// ListReports returns generated reports, newest first. Supports ?cluster and ?limit.
func (h *JobHandler) ListReports(w http.ResponseWriter, r *http.Request) {
	reports, err := h.repo.ListReports(r.Context(), r.URL.Query().Get("cluster"), queryLimit(r, 100, 1000))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if reports == nil {
		reports = []*store.Report{}
	}
	respondOK(w, reports)
}

// GetReport returns a single report by ID.
func (h *JobHandler) GetReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid report id")
		return
	}
	rep, err := h.repo.GetReport(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "report not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, rep)
}

// DeleteJob permanently removes a single finished job (and its steps) by ID.
// Running or pending jobs are rejected with 409.
func (h *JobHandler) DeleteJob(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if ok := h.jobs.Delete(id); !ok {
		job := h.jobs.Get(id)
		if job == nil {
			respondError(w, http.StatusNotFound, "job not found: "+id)
			return
		}
		respondError(w, http.StatusConflict, "cannot delete a running or pending job: "+id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PurgeJobs bulk-deletes all non-running jobs. Accepts an optional ?status=
// comma-separated list (pending,done,failed,canceled). Defaults to all four.
func (h *JobHandler) PurgeJobs(w http.ResponseWriter, r *http.Request) {
	var statuses []jobs.Status
	if raw := r.URL.Query().Get("status"); raw != "" {
		for _, s := range strings.Split(raw, ",") {
			s = strings.TrimSpace(s)
			switch jobs.Status(s) {
			case jobs.StatusPending, jobs.StatusDone, jobs.StatusFailed, jobs.StatusCanceled:
				statuses = append(statuses, jobs.Status(s))
			default:
				respondError(w, http.StatusBadRequest, "invalid status value: "+s)
				return
			}
		}
	}
	count := h.jobs.DeleteAll(statuses...)
	respondOK(w, map[string]int{"deleted": count})
}

// ListTaskRuns returns the N most recent executions of a specific scheduled task.
// GET /api/v1/jobs/scheduled/tasks/{key}/runs?limit=50
func (h *JobHandler) ListTaskRuns(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	runs, err := h.repo.ListScheduledRunsByKey(r.Context(), key, queryLimit(r, 50, 500))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []*store.ScheduledRun{}
	}
	respondOK(w, runs)
}

// queryLimit parses ?limit clamped to (0, max], defaulting to def.
func queryLimit(r *http.Request, def, max int) int {
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= max {
			return n
		}
	}
	return def
}
