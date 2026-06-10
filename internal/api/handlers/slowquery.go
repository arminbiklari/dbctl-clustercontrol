package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// SlowQueryHandler handles slow query analysis endpoints.
type SlowQueryHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
}

func NewSlowQueryHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	log *logger.Logger,
) *SlowQueryHandler {
	return &SlowQueryHandler{repo: repo, factory: factory, creds: creds, log: log}
}

type SlowQueryDigest struct {
	Digest          string  `json:"digest"`
	SchemaName      string  `json:"schema_name"`
	QuerySample     string  `json:"query_sample"`
	ExecCount       int64   `json:"exec_count"`
	TotalLatencyMs  float64 `json:"total_latency_ms"`
	AvgLatencyMs    float64 `json:"avg_latency_ms"`
	MaxLatencyMs    float64 `json:"max_latency_ms"`
	AvgRowsExamined float64 `json:"avg_rows_examined"`
	AvgRowsSent     float64 `json:"avg_rows_sent"`
	NoIndexUsed     int64   `json:"no_index_used"`
	NoGoodIndexUsed int64   `json:"no_good_index_used"`
}

// GetSlowQueries returns slow query digests from performance_schema.
func (h *SlowQueryHandler) GetSlowQueries(w http.ResponseWriter, r *http.Request) {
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

	// Query slow query digests
	rows, err := client.QueryContext(ctx, queries.SelectSlowQueryDigests)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	var digests []SlowQueryDigest
	for rows.Next() {
		var d SlowQueryDigest
		var digest, schemaName, querySample sql.NullString
		var execCount, noIndexUsed, noGoodIndexUsed sql.NullInt64
		var totalLatency, avgLatency, maxLatency, avgRowsExamined, avgRowsSent sql.NullFloat64

		if err := rows.Scan(&digest, &schemaName, &querySample, &execCount, &totalLatency, &avgLatency, &maxLatency, &avgRowsExamined, &avgRowsSent, &noIndexUsed, &noGoodIndexUsed); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}

		if digest.Valid {
			d.Digest = digest.String
		}
		if schemaName.Valid {
			d.SchemaName = schemaName.String
		}
		if querySample.Valid {
			d.QuerySample = querySample.String
		}
		if execCount.Valid {
			d.ExecCount = execCount.Int64
		}
		if totalLatency.Valid {
			d.TotalLatencyMs = totalLatency.Float64
		}
		if avgLatency.Valid {
			d.AvgLatencyMs = avgLatency.Float64
		}
		if maxLatency.Valid {
			d.MaxLatencyMs = maxLatency.Float64
		}
		if avgRowsExamined.Valid {
			d.AvgRowsExamined = avgRowsExamined.Float64
		}
		if avgRowsSent.Valid {
			d.AvgRowsSent = avgRowsSent.Float64
		}
		if noIndexUsed.Valid {
			d.NoIndexUsed = noIndexUsed.Int64
		}
		if noGoodIndexUsed.Valid {
			d.NoGoodIndexUsed = noGoodIndexUsed.Int64
		}

		if apimiddleware.IsSchemaAllowed(r, d.SchemaName) {
			digests = append(digests, d)
		}
	}

	respondOK(w, digests)
}

// TakeSnapshot captures a snapshot of slow queries to PostgreSQL for trend analysis.
func (h *SlowQueryHandler) TakeSnapshot(w http.ResponseWriter, r *http.Request) {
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

	// Query slow query digests
	rows, err := client.QueryContext(ctx, queries.SelectSlowQueryDigests)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "query error: "+err.Error())
		return
	}
	defer rows.Close()

	snapshotCount := 0
	for rows.Next() {
		var digest, schemaName, querySample sql.NullString
		var execCount, noIndexUsed, noGoodIndexUsed sql.NullInt64
		var totalLatency, avgLatency, maxLatency, avgRowsExamined, avgRowsSent sql.NullFloat64

		if err := rows.Scan(&digest, &schemaName, &querySample, &execCount, &totalLatency, &avgLatency, &maxLatency, &avgRowsExamined, &avgRowsSent, &noIndexUsed, &noGoodIndexUsed); err != nil {
			h.log.Error().Err(err).Msg("scan error")
			continue
		}

		snapshot := &store.SlowQuerySnapshot{
			ClusterName:        clusterName,
			NodeHostname:       hostname,
			SnapshotAt:         time.Now(),
			Digest:             digest.String,
			SchemaName:         getOptionalStringValue(schemaName),
			QuerySample:        getOptionalStringValue(querySample),
			ExecCount:          getOptionalInt64Value(execCount),
			TotalLatencyMs:     getOptionalFloat64Value(totalLatency),
			AvgLatencyMs:       getOptionalFloat64Value(avgLatency),
			MaxLatencyMs:       getOptionalFloat64Value(maxLatency),
			AvgRowsExamined:    getOptionalFloat64Value(avgRowsExamined),
			AvgRowsSent:        getOptionalFloat64Value(avgRowsSent),
			SumNoIndexUsed:     getOptionalInt64Value(noIndexUsed),
			SumNoGoodIndexUsed: getOptionalInt64Value(noGoodIndexUsed),
		}

		if err := h.repo.InsertSlowQuerySnapshot(ctx, snapshot); err != nil {
			h.log.Warn().Err(err).Msg("failed to insert slow query snapshot")
			continue
		}
		snapshotCount++
	}

	respondOK(w, map[string]interface{}{
		"snapshots_recorded": snapshotCount,
		"timestamp":          time.Now(),
	})
}

// GetHistory returns historical slow query snapshots for trend analysis.
func (h *SlowQueryHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	// Validate cluster exists
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Parse hours from query param (default 24)
	hours := 24
	if hoursStr := r.URL.Query().Get("hours"); hoursStr != "" {
		if h, err := strconv.Atoi(hoursStr); err == nil && h > 0 {
			hours = h
		}
	}

	since := time.Now().Add(-time.Duration(hours) * time.Hour)

	snapshots, err := h.repo.ListSlowQuerySnapshots(r.Context(), clusterName, hostname, since)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Filter by schema restriction if set.
	if apimiddleware.SchemaRestricted(r) {
		filtered := snapshots[:0]
		for _, s := range snapshots {
			schema := ""
			if s.SchemaName != nil {
				schema = *s.SchemaName
			}
			if apimiddleware.IsSchemaAllowed(r, schema) {
				filtered = append(filtered, s)
			}
		}
		snapshots = filtered
	}

	respondOK(w, snapshots)
}

// Helper functions
func getOptionalStringValue(ns sql.NullString) *string {
	if ns.Valid {
		return &ns.String
	}
	return nil
}

func getOptionalInt64Value(ni sql.NullInt64) *int64 {
	if ni.Valid {
		return &ni.Int64
	}
	return nil
}

func getOptionalFloat64Value(nf sql.NullFloat64) *float64 {
	if nf.Valid {
		return &nf.Float64
	}
	return nil
}
