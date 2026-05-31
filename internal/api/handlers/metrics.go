package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cluster"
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
	Timestamp        time.Time         `json:"timestamp"`
}

// GetMetrics returns cluster-wide metrics derived from live MySQL queries on every node.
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

	replUser, replPwd, err := h.creds.GetReplicationPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(replPwd)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mgr := cluster.NewManager(c, h.factory, replUser, replPwd, h.log)
	inspection, err := mgr.Inspect(ctx)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := metricsResponse{
		ClusterName:     clusterName,
		MasterUptime:    -1,
		ConnectionCount: -1,
		QPS:             -1,
		Timestamp:       time.Now(),
		Nodes:           []nodeMetrics{},
		ReplicaLag:      []replicaLagEntry{},
	}

	// ── Fetch SHOW GLOBAL STATUS from every reachable node concurrently ──────
	type nodeResult struct {
		idx   int
		nm    nodeMetrics
	}
	results := make([]nodeMetrics, len(inspection.Nodes))
	var wg sync.WaitGroup
	resultCh := make(chan nodeResult, len(inspection.Nodes))

	for i, ni := range inspection.Nodes {
		nm := nodeMetrics{
			Hostname:        ni.Node.Hostname,
			Reachable:       ni.Status != nil && ni.Status.Reachable,
			Uptime:          -1,
			ConnectionCount: -1,
			QPS:             -1,
			ReplicaLag:      -1,
		}
		if ni.Status != nil {
			nm.Role = ni.Status.Role
			if ni.Status.ReplicaStatus != nil && !ni.Status.IsMaster {
				nm.ReplicaLag = ni.Status.ReplicaStatus.SecondsBehindSource
			}
		}

		if !nm.Reachable {
			results[i] = nm
			continue
		}

		wg.Add(1)
		go func(idx int, node *store.Node, base nodeMetrics) {
			defer wg.Done()
			if stats, ferr := h.fetchGlobalStatus(ctx, node, replUser, replPwd); ferr == nil {
				base.Uptime = stats["Uptime"]
				base.ConnectionCount = int(stats["Threads_connected"])
				base.ThreadsRunning = int(stats["Threads_running"])
				base.SlowQueries = stats["Slow_queries"]
				if stats["Uptime"] > 0 && stats["Questions"] >= 0 {
					base.QPS = float64(stats["Questions"]) / float64(stats["Uptime"])
				}
			} else {
				h.log.Warn().Err(ferr).Str("node", node.Hostname).Msg("could not fetch global status")
			}
			resultCh <- nodeResult{idx: idx, nm: base}
		}(i, ni.Node, nm)
	}

	// Place non-reachable results already; gather goroutine results.
	go func() { wg.Wait(); close(resultCh) }()
	for res := range resultCh {
		results[res.idx] = res.nm
	}
	// Fill any reachable-but-not-overwritten slots (shouldn't happen, defensive).
	for i, ni := range inspection.Nodes {
		if results[i].Hostname == "" {
			results[i] = nodeMetrics{
				Hostname:  ni.Node.Hostname,
				Reachable: false,
				Uptime:    -1, ConnectionCount: -1, QPS: -1, ReplicaLag: -1,
			}
		}
	}
	resp.Nodes = results

	// ── Aggregate cluster-wide totals ────────────────────────────────────────
	var healthyCount int
	var lagSum float64
	var maxLag int64
	var totalConns, totalThreadsRunning int
	var totalQPS float64
	var totalSlow int64
	connsSeen, qpsSeen := false, false

	for i, ni := range inspection.Nodes {
		nm := results[i]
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

		// Replica lag aggregation
		if ni.Status != nil && ni.Status.ReplicaStatus != nil && !ni.Status.IsMaster {
			lag := ni.Status.ReplicaStatus.SecondsBehindSource
			if lag >= 0 {
				lagSum += float64(lag)
				if lag > maxLag {
					maxLag = lag
				}
				resp.ReplicaLag = append(resp.ReplicaLag, replicaLagEntry{
					Hostname: ni.Node.Hostname,
					Lag:      float64(lag),
				})
			}
		}

		// Master uptime
		if ni.Status != nil && ni.Status.IsMaster && nm.Uptime >= 0 {
			resp.MasterUptime = nm.Uptime
		}
	}

	if len(inspection.Nodes) > 0 {
		resp.HealthPercentage = float64(healthyCount) / float64(len(inspection.Nodes)) * 100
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
		for i := range inspection.Nodes {
			if results[i].Reachable && results[i].Uptime >= 0 {
				resp.MasterUptime = results[i].Uptime
				break
			}
		}
	}

	respondOK(w, resp)
}

// fetchGlobalStatus runs SHOW GLOBAL STATUS on a node and returns a name→value map.
func (h *MetricsHandler) fetchGlobalStatus(ctx context.Context, node *store.Node, user string, pwd []byte) (map[string]int64, error) {
	client, err := h.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, user, pwd)
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", node.Hostname, err)
	}
	defer client.Close()

	rows, err := client.QueryContext(ctx, queries.ShowGlobalStatusMetrics)
	if err != nil {
		return nil, fmt.Errorf("SHOW GLOBAL STATUS: %w", err)
	}
	defer rows.Close()

	result := make(map[string]int64)
	for rows.Next() {
		var name string
		var raw []byte
		if err := rows.Scan(&name, &raw); err != nil {
			continue
		}
		var val int64
		fmt.Sscanf(string(raw), "%d", &val)
		result[name] = val
	}
	for _, key := range []string{"Uptime", "Threads_connected", "Threads_running", "Questions", "Slow_queries"} {
		if _, ok := result[key]; !ok {
			result[key] = -1
		}
	}
	return result, rows.Err()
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
