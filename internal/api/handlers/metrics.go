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

// MetricsHandler handles /api/v1/clusters/{cluster}/metrics endpoints
type MetricsHandler struct {
	clusters inventory.ClusterMap
	factory  *mysqlclient.NodeClientFactory
	replUser string
	replPwd  []byte
	log      *logger.Logger
}

func NewMetricsHandler(
	clusters inventory.ClusterMap,
	factory *mysqlclient.NodeClientFactory,
	replUser string,
	replPwd []byte,
	log *logger.Logger,
) *MetricsHandler {
	return &MetricsHandler{
		clusters: clusters,
		factory:  factory,
		replUser: replUser,
		replPwd:  replPwd,
		log:      log,
	}
}

type metricsResponse struct {
	ClusterName       string    `json:"cluster_name"`
	MasterUptime      int64     `json:"master_uptime"`
	AvgReplicaLag     float64   `json:"avg_replica_lag"`
	MaxReplicaLag     int64     `json:"max_replica_lag"`
	ConnectionCount   int       `json:"connection_count"`
	QPS               float64   `json:"qps"`
	HealthPercentage  float64   `json:"health_percentage"`
	Timestamp         time.Time `json:"timestamp"`
}

// GetMetrics returns cluster-wide metrics
func (h *MetricsHandler) GetMetrics(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	c, ok := h.clusters[clusterName]
	if !ok {
		respondError(w, http.StatusNotFound, "cluster not found: "+clusterName)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Get cluster status
	mgr := cluster.NewManager(c, h.factory, h.replUser, h.replPwd, h.log)
	status, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Calculate metrics
	var avgLag float64
	var maxLag int64
	var healthyCount int
	var totalConnections int

	for _, ni := range status.Nodes {
		nodeStatus := ni.Status
		if nodeStatus == nil || !nodeStatus.Reachable {
			continue
		}
		healthyCount++

		if nodeStatus.ReplicaStatus != nil {
			lag := nodeStatus.ReplicaStatus.SecondsBehindSource
			if lag > 0 {
				avgLag += float64(lag)
				if lag > maxLag {
					maxLag = lag
				}
			}
		}

		// In a real implementation, fetch actual connection count from MySQL
		// For now, use a placeholder
		totalConnections += 100 // Placeholder
	}

	if len(status.Nodes) > 0 {
		avgLag = avgLag / float64(len(status.Nodes))
	}

	healthPercent := 0.0
	if len(status.Nodes) > 0 {
		healthPercent = float64(healthyCount) / float64(len(status.Nodes)) * 100
	}

	metrics := metricsResponse{
		ClusterName:      clusterName,
		MasterUptime:     86400 * 5, // Placeholder: 5 days
		AvgReplicaLag:    avgLag,
		MaxReplicaLag:    maxLag,
		ConnectionCount:  totalConnections,
		QPS:              150.5, // Placeholder
		HealthPercentage: healthPercent,
		Timestamp:        time.Now(),
	}

	respondOK(w, metrics)
}
