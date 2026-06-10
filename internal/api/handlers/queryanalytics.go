package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// QueryAnalyticsHandler serves aggregated QAN data from the query_digest_metrics
// and query_user_metrics tables written by the query_analytics probe.
type QueryAnalyticsHandler struct {
	repo store.ClusterRepo
	log  *logger.Logger
}

func NewQueryAnalyticsHandler(repo store.ClusterRepo, log *logger.Logger) *QueryAnalyticsHandler {
	return &QueryAnalyticsHandler{repo: repo, log: log}
}

// queryAnalyticsResponse is the JSON envelope returned by GetQueryAnalytics.
type queryAnalyticsResponse struct {
	GroupBy          string      `json:"group_by"`
	TimeRange        string      `json:"time_range"`
	Since            time.Time   `json:"since"`
	Until            time.Time   `json:"until"`
	TotalQueryTimeMs float64     `json:"total_query_time_ms"`
	Items            interface{} `json:"items"`
}

// GetQueryAnalytics returns aggregated query metrics for a node over a time window.
//
// Query params:
//
//	time_range: 1h | 3h | 12h | 24h | 7d (default 24h)
//	group_by:   query | db | user         (default query)
func (h *QueryAnalyticsHandler) GetQueryAnalytics(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	// Verify cluster exists.
	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	timeRange := r.URL.Query().Get("time_range")
	groupBy := r.URL.Query().Get("group_by")

	if timeRange == "" {
		timeRange = "24h"
	}
	if groupBy == "" {
		groupBy = "query"
	}

	until := time.Now()
	since := until.Add(-parseTimeRange(timeRange))

	resp := queryAnalyticsResponse{
		GroupBy:   groupBy,
		TimeRange: timeRange,
		Since:     since,
		Until:     until,
	}

	switch groupBy {
	case "db":
		rows, err := h.repo.SumQueryDBMetrics(r.Context(), clusterName, hostname, since, until)
		if err != nil {
			h.log.Warn().Err(err).Msg("query analytics db summary failed")
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rows == nil {
			rows = []*store.QueryDBSummary{}
		}
		rows = filterQueryDBSummary(r, rows)
		resp.Items = rows
		resp.TotalQueryTimeMs = sumDBTime(rows)
	case "user":
		rows, err := h.repo.SumQueryUserMetrics(r.Context(), clusterName, hostname, since, until)
		if err != nil {
			h.log.Warn().Err(err).Msg("query analytics user summary failed")
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rows == nil {
			rows = []*store.QueryUserSummary{}
		}
		resp.Items = rows
		resp.TotalQueryTimeMs = sumUserTime(rows)
	default: // "query"
		rows, err := h.repo.SumQueryDigestMetrics(r.Context(), clusterName, hostname, since, until)
		if err != nil {
			h.log.Warn().Err(err).Msg("query analytics digest summary failed")
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rows == nil {
			rows = []*store.QueryDigestSummary{}
		}
		rows = filterQueryDigestSummary(r, rows)
		resp.Items = rows
		resp.TotalQueryTimeMs = sumDigestTime(rows)
	}

	respondOK(w, resp)
}

func parseTimeRange(s string) time.Duration {
	switch s {
	case "1h":
		return time.Hour
	case "3h":
		return 3 * time.Hour
	case "12h":
		return 12 * time.Hour
	case "7d":
		return 7 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

func sumDigestTime(rows []*store.QueryDigestSummary) float64 {
	var t float64
	for _, r := range rows {
		t += r.QueryTimeMs
	}
	return t
}

func sumDBTime(rows []*store.QueryDBSummary) float64 {
	var t float64
	for _, r := range rows {
		t += r.QueryTimeMs
	}
	return t
}

func sumUserTime(rows []*store.QueryUserSummary) float64 {
	var t float64
	for _, r := range rows {
		t += r.QueryTimeMs
	}
	return t
}

func filterQueryDBSummary(r *http.Request, rows []*store.QueryDBSummary) []*store.QueryDBSummary {
	if !apimiddleware.SchemaRestricted(r) {
		return rows
	}
	out := rows[:0]
	for _, row := range rows {
		if apimiddleware.IsSchemaAllowed(r, row.SchemaName) {
			out = append(out, row)
		}
	}
	return out
}

func filterQueryDigestSummary(r *http.Request, rows []*store.QueryDigestSummary) []*store.QueryDigestSummary {
	if !apimiddleware.SchemaRestricted(r) {
		return rows
	}
	out := rows[:0]
	for _, row := range rows {
		if apimiddleware.IsSchemaAllowed(r, row.SchemaName) {
			out = append(out, row)
		}
	}
	return out
}
