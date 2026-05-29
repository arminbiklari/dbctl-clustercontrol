package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/inventory"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// BinlogHandler handles /api/v1/clusters/{cluster}/binlog/* endpoints
type BinlogHandler struct {
	clusters inventory.ClusterMap
	factory  *mysqlclient.NodeClientFactory
	replUser string
	replPwd  []byte
	log      *logger.Logger
}

func NewBinlogHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	replUser string,
	replPwd []byte,
	log *logger.Logger,
) *BinlogHandler {
	return &BinlogHandler{
		clusters: clusters,
		factory:  factory,
		replUser: replUser,
		replPwd:  replPwd,
		log:      log,
	}
}

type binlogStatusResponse struct {
	MasterBinlogFile  string             `json:"master_binlog_file"`
	MasterBinlogPos   int64              `json:"master_binlog_pos"`
	MasterGTID        string             `json:"master_gtid,omitempty"`
	ReplicaLagPerNode map[string]int64   `json:"replica_lag_per_node"`
	Timestamp         time.Time          `json:"timestamp"`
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
	Events    []binlogEvent `json:"events"`
	TotalCount int           `json:"total_count"`
}

// GetBinlogStatus returns master binlog status and replica lag info
func (h *BinlogHandler) GetBinlogStatus(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")

	c, ok := h.clusters[clusterName]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, h.replUser, h.replPwd, h.log)
	status, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find master and collect lag info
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

	resp := binlogStatusResponse{
		MasterBinlogFile:  masterBinlogFile,
		MasterBinlogPos:   masterBinlogPos,
		MasterGTID:        masterGTID,
		ReplicaLagPerNode: replicaLag,
		Timestamp:         time.Now(),
	}

	respondOK(w, resp)
}

// GetBinlogEvents returns recent binlog events
func (h *BinlogHandler) GetBinlogEvents(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")

	_ = clusterName

	// Parse query parameters
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	if o := r.URL.Query().Get("offset"); o != "" {
		// offset is parsed but not used in placeholder implementation
		if _, err := strconv.Atoi(o); err == nil {
			// Offset would be used in real implementation
		}
	}

	// Placeholder: In a real implementation, fetch from binlog
	var events []binlogEvent
	if limit > 0 {
		events = []binlogEvent{
			{
				Timestamp: time.Now().Add(-time.Minute).Format(time.RFC3339),
				LogFile:   "mysql-bin.000001",
				LogPos:    1234,
				EventType: "QUERY",
				User:      "root",
				Database:  "mydb",
				Query:     "INSERT INTO table VALUES (...)",
			},
			{
				Timestamp: time.Now().Add(-2*time.Minute).Format(time.RFC3339),
				LogFile:   "mysql-bin.000001",
				LogPos:    5678,
				EventType: "QUERY",
				User:      "app_user",
				Database:  "mydb",
				Query:     "UPDATE table SET ...",
			},
		}
	}

	resp := binlogEventsResponse{
		Events:    events,
		TotalCount: len(events),
	}

	respondOK(w, resp)
}
