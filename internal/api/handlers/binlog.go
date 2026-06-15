package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// BinlogHandler handles /api/v1/clusters/{cluster}/binlog/* endpoints.
type BinlogHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewBinlogHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *BinlogHandler {
	return &BinlogHandler{repo: repo, factory: factory, creds: creds, log: log}
}

type binlogStatusResponse struct {
	MasterBinlogFile  string           `json:"master_binlog_file"`
	MasterBinlogPos   int64            `json:"master_binlog_pos"`
	MasterGTID        string           `json:"master_gtid,omitempty"`
	ReplicaLagPerNode map[string]int64 `json:"replica_lag_per_node"`
	Timestamp         time.Time        `json:"timestamp"`
}

type binlogEvent struct {
	Timestamp string `json:"timestamp"`
	LogFile   string `json:"log_file"`
	LogPos    int64  `json:"log_pos"`
	EventType string `json:"event_type"`
	User      string `json:"user,omitempty"`
	Database  string `json:"database,omitempty"`
	Query     string `json:"query,omitempty"`
}

type binlogEventsResponse struct {
	Events     []binlogEvent `json:"events"`
	TotalCount int           `json:"total_count"`
}

// GetBinlogStatus returns master binlog status and replica lag info.
func (h *BinlogHandler) GetBinlogStatus(w http.ResponseWriter, r *http.Request) {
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

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log)
	status, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var masterBinlogFile string
	var masterBinlogPos int64
	var masterGTID string
	replicaLag := make(map[string]int64)

	for _, ni := range status.Nodes {
		node := ni.Node
		nodeStatus := ni.Status
		if nodeStatus == nil || node == nil {
			continue
		}
		if nodeStatus.IsMaster && nodeStatus.Reachable {
			if nodeStatus.MasterStatus != nil {
				masterBinlogFile = nodeStatus.MasterStatus.File
				masterBinlogPos = nodeStatus.MasterStatus.Position
				masterGTID = nodeStatus.MasterStatus.GTIDSet
			}
		} else if !nodeStatus.IsMaster && nodeStatus.Reachable && nodeStatus.ReplicaStatus != nil {
			replicaLag[node.Hostname] = nodeStatus.ReplicaStatus.SecondsBehindSource
		}
	}

	respondOK(w, binlogStatusResponse{
		MasterBinlogFile:  masterBinlogFile,
		MasterBinlogPos:   masterBinlogPos,
		MasterGTID:        masterGTID,
		ReplicaLagPerNode: replicaLag,
		Timestamp:         time.Now(),
	})
}

// GetBinlogEvents fetches recent binary log events from the cluster master.
// Uses SHOW BINARY LOGS to get file list, then SHOW BINLOG EVENTS on the latest file.
func (h *BinlogHandler) GetBinlogEvents(w http.ResponseWriter, r *http.Request) {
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

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}

	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondOK(w, binlogEventsResponse{Events: []binlogEvent{}, TotalCount: 0})
		return
	}
	defer credentials.ZeroBytes(replPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log)
	inspection, _ := mgr.Inspect(ctx)

	// Find master node
	var masterNode *store.Node
	for _, ni := range inspection.Nodes {
		if ni.Status != nil && ni.Status.IsMaster && ni.Status.Reachable {
			masterNode = ni.Node
			break
		}
	}
	// Fallback to first reachable
	if masterNode == nil {
		for _, ni := range inspection.Nodes {
			if ni.Status != nil && ni.Status.Reachable {
				masterNode = ni.Node
				break
			}
		}
	}

	if masterNode == nil {
		respondOK(w, binlogEventsResponse{Events: []binlogEvent{}, TotalCount: 0})
		return
	}

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: masterNode.Hostname,
		Host:     masterNode.Host,
		Port:     masterNode.Port,
	}, replUser, replPwd)
	if err != nil {
		respondOK(w, binlogEventsResponse{Events: []binlogEvent{}, TotalCount: 0})
		return
	}
	defer client.Close()

	// Get current binlog file from master status
	var currentFile string
	msRow := client.QueryRowContext(ctx, "SHOW MASTER STATUS")
	var pos int64
	var dummy1, dummy2, dummy3 string
	if err := msRow.Scan(&currentFile, &pos, &dummy1, &dummy2, &dummy3); err != nil {
		// Try with fewer columns (MariaDB)
		msRow2 := client.QueryRowContext(ctx, "SHOW MASTER STATUS")
		var f string
		var p int64
		if err2 := msRow2.Scan(&f, &p); err2 == nil {
			currentFile = f
		}
	}

	if currentFile == "" {
		respondOK(w, binlogEventsResponse{Events: []binlogEvent{}, TotalCount: 0})
		return
	}

	// Fetch recent events from current binlog file
	eventsSQL := fmt.Sprintf("SHOW BINLOG EVENTS IN '%s' LIMIT %d", currentFile, limit)
	rows, err := client.QueryContext(ctx, eventsSQL)
	if err != nil {
		// Permission denied or binlog not enabled — return empty gracefully
		respondOK(w, binlogEventsResponse{Events: []binlogEvent{}, TotalCount: 0})
		return
	}
	defer rows.Close()

	var events []binlogEvent
	for rows.Next() {
		// SHOW BINLOG EVENTS columns: Log_name, Pos, Event_type, Server_id, End_log_pos, Info
		var logName, eventType, info string
		var logPos, serverID, endLogPos int64
		if err := rows.Scan(&logName, &logPos, &eventType, &serverID, &endLogPos, &info); err != nil {
			continue
		}
		events = append(events, binlogEvent{
			Timestamp: "", // SHOW BINLOG EVENTS doesn't include wall-clock timestamp
			LogFile:   logName,
			LogPos:    logPos,
			EventType: eventType,
			Query:     info,
		})
	}
	if events == nil {
		events = []binlogEvent{}
	}

	respondOK(w, binlogEventsResponse{Events: events, TotalCount: len(events)})
}

// GetCheckpoints returns the last N hours of master GTID checkpoints for the cluster.
// Query param: hours (default 2, max 2).
func (h *BinlogHandler) GetCheckpoints(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	hours := 2
	if h2, err := strconv.Atoi(r.URL.Query().Get("hours")); err == nil && h2 > 0 && h2 <= 2 {
		hours = h2
	}
	since := time.Now().Add(-time.Duration(hours) * time.Hour)

	checkpoints, err := h.repo.ListBinlogCheckpoints(r.Context(), clusterName, since)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if checkpoints == nil {
		checkpoints = []*store.BinlogCheckpoint{}
	}
	respondOK(w, checkpoints)
}

type gtidGapResponse struct {
	Candidate         string    `json:"candidate"`
	MasterCheckpointAt *time.Time `json:"master_checkpoint_at,omitempty"`
	MasterGTID        string    `json:"master_gtid"`
	CandidateGTID     string    `json:"candidate_gtid"`
	GapGTIDs          string    `json:"gap_gtids"`
	HasGap            bool      `json:"has_gap"`
}

// GetGTIDGap computes the GTID gap between the latest stored master checkpoint
// and a candidate replica's current executed GTID set. The gap represents
// transactions committed on the master but not yet applied by the candidate.
// Query param: candidate (hostname, required).
func (h *BinlogHandler) GetGTIDGap(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	candidate := r.URL.Query().Get("candidate")
	if candidate == "" {
		respondError(w, http.StatusBadRequest, "candidate query param required")
		return
	}

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find candidate node.
	var candidateNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == candidate {
			candidateNode = n
			break
		}
	}
	if candidateNode == nil {
		respondError(w, http.StatusNotFound, "candidate node not found: "+candidate)
		return
	}

	// Fetch latest master GTID from checkpoint store.
	checkpoint, err := h.repo.LatestBinlogCheckpoint(r.Context(), clusterName)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "no binlog checkpoint available — binlog_checkpoint probe may not be running")
		return
	}

	// Connect to candidate to get its current executed GTID set.
	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(replPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: candidateNode.Hostname,
		Host:     candidateNode.Host,
		Port:     candidateNode.Port,
	}, replUser, replPwd)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "could not connect to candidate: "+err.Error())
		return
	}
	defer client.Close()

	// Read candidate's executed GTID set.
	var candidateGTID string
	if err := client.QueryRowContext(ctx, "SELECT @@gtid_executed").Scan(&candidateGTID); err != nil {
		respondError(w, http.StatusInternalServerError, "could not read candidate GTID: "+err.Error())
		return
	}

	// Compute gap via GTID_SUBTRACT.
	var gap string
	if checkpoint.GTIDExecuted != "" {
		if err := client.QueryRowContext(ctx, "SELECT GTID_SUBTRACT(?, ?)",
			checkpoint.GTIDExecuted, candidateGTID).Scan(&gap); err != nil {
			h.log.Warn().Err(err).Msg("GTID_SUBTRACT failed")
		}
	}

	at := checkpoint.CheckpointAt
	respondOK(w, gtidGapResponse{
		Candidate:          candidate,
		MasterCheckpointAt: &at,
		MasterGTID:         checkpoint.GTIDExecuted,
		CandidateGTID:      candidateGTID,
		GapGTIDs:           gap,
		HasGap:             gap != "",
	})
}
