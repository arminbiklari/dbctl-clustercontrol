package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/jobs"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ProcessListHandler handles process list and kill operations.
type ProcessListHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	jobsMgr *jobs.Manager
	creds   credentials.Provider
	log     *logger.Logger
}

func NewProcessListHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	jobsMgr *jobs.Manager,
	creds credentials.Provider,
	log *logger.Logger,
) *ProcessListHandler {
	return &ProcessListHandler{repo: repo, factory: factory, jobsMgr: jobsMgr, creds: creds, log: log}
}

type ProcessEntry struct {
	ID            int64  `json:"id"`
	User          string `json:"user"`
	Host          string `json:"host"`
	DB            string `json:"db"`
	Command       string `json:"command"`
	TimeSec       int    `json:"time_sec"`
	State         string `json:"state"`
	Info          string `json:"info"`
	TimeMs        int64  `json:"time_ms"`
	RowsSent      int64  `json:"rows_sent"`
	RowsExamined  int64  `json:"rows_examined"`
}

type processEntryRaw struct {
	ID            int64
	User          string
	Host          string
	DB            sql.NullString
	Command       string
	TimeSec       int
	State         string
	Info          sql.NullString
	TimeMs        int64
	RowsSent      int64
	RowsExamined  int64
}

// GetProcessList returns current process list for a node.
func (h *ProcessListHandler) GetProcessList(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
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

	// Get credentials
	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Connect to node
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "connection error: "+err.Error())
		return
	}
	defer client.Close()

	// Query process list
	rows, err := client.QueryContext(ctx, queries.ShowFullProcessList)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	var processes []ProcessEntry
	for rows.Next() {
		var raw processEntryRaw
		if err := rows.Scan(&raw.ID, &raw.User, &raw.Host, &raw.DB, &raw.Command, &raw.TimeSec, &raw.State, &raw.Info, &raw.TimeMs, &raw.RowsSent, &raw.RowsExamined); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}

		p := ProcessEntry{
			ID:            raw.ID,
			User:          raw.User,
			Host:          raw.Host,
			DB:            rawNullString(raw.DB),
			Command:       raw.Command,
			TimeSec:       raw.TimeSec,
			State:         raw.State,
			Info:          rawNullString(raw.Info),
			TimeMs:        raw.TimeMs,
			RowsSent:      raw.RowsSent,
			RowsExamined:  raw.RowsExamined,
		}
		processes = append(processes, p)
	}

	respondOK(w, map[string]interface{}{
		"processes": processes,
		"count":     len(processes),
	})
}

// KillProcess kills a connection or query on a node.
func (h *ProcessListHandler) KillProcess(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	idStr := chi.URLParam(r, "id")

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid process id: "+err.Error())
		return
	}

	type killRequest struct {
		KillType string `json:"kill_type"` // "connection" or "query"
	}
	var req killRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	if req.KillType != "connection" && req.KillType != "query" {
		respondError(w, http.StatusBadRequest, "kill_type must be 'connection' or 'query'")
		return
	}
	enrichAuditCtx(r, "process_id", id)
	enrichAuditCtx(r, "kill_type", req.KillType)

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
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

	job := h.jobsMgr.Create("kill_"+req.KillType, clusterName)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		h.jobsMgr.Start(job.ID)

		// Get credentials
		mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(ctx, c)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Credential error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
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
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Connection error", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}
		defer client.Close()

		// Execute KILL
		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 1, Name: fmt.Sprintf("Killing %s %d", req.KillType, id), Target: hostname, Status: "running",
		})

		var killSQL string
		if req.KillType == "connection" {
			killSQL = queries.BuildKillConnection(id)
		} else {
			killSQL = queries.BuildKillQuery(id)
		}

		_, err = client.ExecContext(ctx, killSQL)
		if err != nil {
			h.jobsMgr.AddStep(job.ID, jobs.Step{
				Number: 1, Name: "Kill failed", Target: hostname, Status: "failed", Detail: err.Error(),
			})
			h.jobsMgr.Fail(job.ID, err)
			return
		}

		h.jobsMgr.AddStep(job.ID, jobs.Step{
			Number: 1, Name: fmt.Sprintf("%s %d killed", req.KillType, id), Target: hostname, Status: "ok",
		})

		h.jobsMgr.Complete(job.ID, map[string]interface{}{
			"kill_type": req.KillType,
			"id":        id,
		})
	}()

	respondOK(w, job)
}

func rawNullString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}
