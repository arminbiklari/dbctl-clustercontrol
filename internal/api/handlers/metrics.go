package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// MetricsHandler handles /api/v1/clusters/{cluster}/metrics endpoints.
type MetricsHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewMetricsHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *MetricsHandler {
	return &MetricsHandler{repo: repo, factory: factory, creds: creds, log: log}
}

type replicaLagEntry struct {
	Hostname string  `json:"hostname"`
	Lag      float64 `json:"lag_seconds"`
}

// nodeMetrics holds per-node live counters from SHOW GLOBAL STATUS.
// Every reachable node is queried individually so replicas report real numbers.
type nodeMetrics struct {
	Hostname        string  `json:"hostname"`
	Role            string  `json:"role"`             // master | replica | unknown
	Reachable       bool    `json:"reachable"`
	Uptime          int64   `json:"uptime"`           // seconds; -1 = unavailable
	ConnectionCount int     `json:"connection_count"` // Threads_connected; -1 = unavailable
	ThreadsRunning  int     `json:"threads_running"`
	QPS             float64 `json:"qps"`              // Questions/Uptime; -1 = unavailable
	SlowQueries     int64   `json:"slow_queries"`
	ReplicaLag      int64   `json:"replica_lag"`      // seconds behind source; -1 = master/unavailable
}

type metricsResponse struct {
	ClusterName      string            `json:"cluster_name"`
	MasterUptime     int64             `json:"master_uptime"`      // master node uptime; -1 = unavailable
	AvgReplicaLag    float64           `json:"avg_replica_lag"`    // seconds
	MaxReplicaLag    int64             `json:"max_replica_lag"`    // seconds
	ConnectionCount  int               `json:"connection_count"`   // cluster-wide total; -1 = unavailable
	ThreadsRunning   int               `json:"threads_running"`    // cluster-wide total
	QPS              float64           `json:"qps"`                // cluster-wide total; -1 = unavailable
	SlowQueries      int64             `json:"slow_queries"`       // cluster-wide total
	HealthPercentage float64           `json:"health_percentage"`  // % reachable nodes
	ReplicaLag       []replicaLagEntry `json:"replica_lag"`        // per-replica current lag
	Nodes            []nodeMetrics     `json:"nodes"`              // per-node breakdown
	Timestamp        time.Time         `json:"timestamp"`          // capture time of the underlying samples
	DataAgeSeconds   float64           `json:"data_age_seconds"`   // how stale the samples are
}

// GetMetrics returns cluster-wide metrics assembled from the latest per-node
// samples in PostgreSQL (produced by the cluster_poll scheduler probe), so the
// dashboard never queries MySQL live.
func (h *MetricsHandler) GetMetrics(w http.ResponseWriter, r *http.Request) {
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

	statusSamples, err := h.repo.LatestNodeStatusSamples(r.Context(), clusterName)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	metricSamples, err := h.repo.LatestMetricsSamples(r.Context(), clusterName)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	statusByHost := make(map[string]*store.NodeStatusSample, len(statusSamples))
	for _, s := range statusSamples {
		statusByHost[s.NodeHostname] = s
	}
	metricByHost := make(map[string]*store.MetricsSample, len(metricSamples))
	for _, s := range metricSamples {
		metricByHost[s.NodeHostname] = s
	}

	resp := metricsResponse{
		ClusterName:     clusterName,
		MasterUptime:    -1,
		ConnectionCount: -1,
		QPS:             -1,
		Nodes:           []nodeMetrics{},
		ReplicaLag:      []replicaLagEntry{},
	}

	// ── Build per-node metrics from stored samples ───────────────────────────
	var latest time.Time
	for _, node := range c.Nodes {
		nm := nodeMetrics{
			Hostname:        node.Hostname,
			Uptime:          -1,
			ConnectionCount: -1,
			QPS:             -1,
			ReplicaLag:      -1,
		}
		if st := statusByHost[node.Hostname]; st != nil {
			nm.Reachable = st.Reachable
			if st.Role != nil {
				nm.Role = *st.Role
			}
			if !st.IsMaster && st.SecondsBehind != nil {
				nm.ReplicaLag = *st.SecondsBehind
			}
			if st.CapturedAt.After(latest) {
				latest = st.CapturedAt
			}
		}
		if mt := metricByHost[node.Hostname]; mt != nil {
			if mt.Uptime != nil {
				nm.Uptime = *mt.Uptime
			}
			if mt.ThreadsConnected != nil {
				nm.ConnectionCount = int(*mt.ThreadsConnected)
			}
			if mt.ThreadsRunning != nil {
				nm.ThreadsRunning = int(*mt.ThreadsRunning)
			}
			if mt.SlowQueries != nil {
				nm.SlowQueries = *mt.SlowQueries
			}
			if mt.QPS != nil {
				nm.QPS = *mt.QPS
			}
			if mt.CapturedAt.After(latest) {
				latest = mt.CapturedAt
			}
		}
		resp.Nodes = append(resp.Nodes, nm)
	}

	// ── Aggregate cluster-wide totals ────────────────────────────────────────
	var healthyCount int
	var lagSum float64
	var maxLag int64
	var totalConns, totalThreadsRunning int
	var totalQPS float64
	var totalSlow int64
	connsSeen, qpsSeen := false, false

	for i, node := range c.Nodes {
		nm := resp.Nodes[i]
		if !nm.Reachable {
			continue
		}
		healthyCount++

		if nm.ConnectionCount >= 0 {
			totalConns += nm.ConnectionCount
			totalThreadsRunning += nm.ThreadsRunning
			connsSeen = true
		}
		if nm.QPS >= 0 {
			totalQPS += nm.QPS
			qpsSeen = true
		}
		if nm.SlowQueries >= 0 {
			totalSlow += nm.SlowQueries
		}

		st := statusByHost[node.Hostname]
		// Replica lag aggregation
		if st != nil && !st.IsMaster && st.SecondsBehind != nil && *st.SecondsBehind >= 0 {
			lag := *st.SecondsBehind
			lagSum += float64(lag)
			if lag > maxLag {
				maxLag = lag
			}
			resp.ReplicaLag = append(resp.ReplicaLag, replicaLagEntry{
				Hostname: node.Hostname,
				Lag:      float64(lag),
			})
		}
		// Master uptime
		if st != nil && st.IsMaster && nm.Uptime >= 0 {
			resp.MasterUptime = nm.Uptime
		}
	}

	if len(c.Nodes) > 0 {
		resp.HealthPercentage = float64(healthyCount) / float64(len(c.Nodes)) * 100
	}
	if len(resp.ReplicaLag) > 0 {
		resp.AvgReplicaLag = lagSum / float64(len(resp.ReplicaLag))
		resp.MaxReplicaLag = maxLag
	}
	if connsSeen {
		resp.ConnectionCount = totalConns
		resp.ThreadsRunning = totalThreadsRunning
	}
	if qpsSeen {
		resp.QPS = totalQPS
	}
	resp.SlowQueries = totalSlow

	// If no clear master uptime found but a standalone reachable node exists, use it.
	if resp.MasterUptime < 0 {
		for i := range c.Nodes {
			if resp.Nodes[i].Reachable && resp.Nodes[i].Uptime >= 0 {
				resp.MasterUptime = resp.Nodes[i].Uptime
				break
			}
		}
	}

	resp.Timestamp = latest
	if !latest.IsZero() {
		resp.DataAgeSeconds = time.Since(latest).Seconds()
	}
	respondOK(w, resp)
}

// GetInnoDBStatus returns the SHOW ENGINE INNODB STATUS output for a node.
func (h *MetricsHandler) GetInnoDBStatus(w http.ResponseWriter, r *http.Request) {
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

	// Query SHOW ENGINE INNODB STATUS
	var engine, status string
	err = client.QueryRowContext(ctx, queries.ShowEngineInnoDBStatus).Scan(&engine, &status)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}

	respondOK(w, map[string]string{
		"engine": engine,
		"status": status,
	})
}
