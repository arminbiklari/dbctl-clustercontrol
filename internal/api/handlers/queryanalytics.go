package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cache"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// qanCacheTTL is how long a QAN read result is reused. The probe only refreshes
// every 5 minutes, so a 60s cache shields the bounded PostgreSQL pool from
// dashboard refresh storms at zero accuracy cost. Cached values are the PRE-ACL
// repo results; per-request schema filtering is always applied after the lookup.
const qanCacheTTL = 60 * time.Second

// QueryAnalyticsHandler serves aggregated QAN data from the query_digest_metrics
// and query_user_metrics tables written by the query_analytics probe.
type QueryAnalyticsHandler struct {
	repo  store.ClusterRepo
	log   *logger.Logger
	cache *cache.TTL[any]
}

func NewQueryAnalyticsHandler(repo store.ClusterRepo, log *logger.Logger) *QueryAnalyticsHandler {
	return &QueryAnalyticsHandler{repo: repo, log: log, cache: cache.NewTTL[any](qanCacheTTL)}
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

	ck := "agg|" + clusterName + "|" + hostname + "|" + groupBy + "|" + timeRange

	switch groupBy {
	case "db":
		var rows []*store.QueryDBSummary
		if v, ok := h.cache.Get(ck); ok {
			rows, _ = v.([]*store.QueryDBSummary)
		} else {
			var err error
			rows, err = h.repo.SumQueryDBMetrics(r.Context(), clusterName, hostname, since, until)
			if err != nil {
				h.log.Warn().Err(err).Msg("query analytics db summary failed")
				respondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if rows == nil {
				rows = []*store.QueryDBSummary{}
			}
			h.cache.Set(ck, rows)
		}
		rows = filterQueryDBSummary(r, rows)
		resp.Items = rows
		resp.TotalQueryTimeMs = sumDBTime(rows)
	case "user":
		var rows []*store.QueryUserSummary
		if v, ok := h.cache.Get(ck); ok {
			rows, _ = v.([]*store.QueryUserSummary)
		} else {
			var err error
			rows, err = h.repo.SumQueryUserMetrics(r.Context(), clusterName, hostname, since, until)
			if err != nil {
				h.log.Warn().Err(err).Msg("query analytics user summary failed")
				respondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if rows == nil {
				rows = []*store.QueryUserSummary{}
			}
			h.cache.Set(ck, rows)
		}
		resp.Items = rows
		resp.TotalQueryTimeMs = sumUserTime(rows)
	default: // "query"
		var rows []*store.QueryDigestSummary
		if v, ok := h.cache.Get(ck); ok {
			rows, _ = v.([]*store.QueryDigestSummary)
		} else {
			var err error
			rows, err = h.repo.SumQueryDigestMetrics(r.Context(), clusterName, hostname, since, until)
			if err != nil {
				h.log.Warn().Err(err).Msg("query analytics digest summary failed")
				respondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if rows == nil {
				rows = []*store.QueryDigestSummary{}
			}
			for _, row := range rows {
				row.StmtType = classifyStmtType(row.QuerySample)
			}
			h.cache.Set(ck, rows)
		}
		rows = filterQueryDigestSummary(r, rows)
		resp.Items = rows
		resp.TotalQueryTimeMs = sumDigestTime(rows)
	}

	respondOK(w, resp)
}

// timeseriesResponse is the JSON envelope returned by GetQueryAnalyticsTimeseries.
type timeseriesResponse struct {
	Dimension string                        `json:"dimension"`
	Key       string                        `json:"key"`
	Since     time.Time                     `json:"since"`
	Until     time.Time                     `json:"until"`
	BucketSec int                           `json:"bucket_sec"`
	Points    []*store.QueryTimeseriesPoint `json:"points"`
}

// GetQueryAnalyticsTimeseries returns the per-bucket load trend (a timeline) for a
// single query digest, schema, user, or the whole node — the drill-down behind a
// QAN table row. Unlike GetQueryAnalytics (one total over the range) this groups by
// time bucket so the UI can draw how load changed over time.
//
// Query params:
//
//	dimension: query | db | user   (default query)
//	key:       digest / schema / user_name to filter (empty = node-wide)
//	from,to:   RFC3339 bounds (arbitrary window). If absent, time_range preset.
//	time_range: 1h | 3h | 12h | 24h | 7d (default 24h) — used when from/to absent
//	bucket:    bucket width in seconds (optional; auto-sized from the span otherwise)
func (h *QueryAnalyticsHandler) GetQueryAnalyticsTimeseries(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	if _, err := h.repo.Get(r.Context(), clusterName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	dimension := r.URL.Query().Get("dimension")
	switch dimension {
	case "db", "user", "query":
	default:
		dimension = "query"
	}
	key := r.URL.Query().Get("key")

	// A schema-restricted principal may only drill into schemas they can see.
	if dimension == "db" && key != "" && apimiddleware.SchemaRestricted(r) && !apimiddleware.IsSchemaAllowed(r, key) {
		respondError(w, http.StatusForbidden, "schema not permitted")
		return
	}

	since, until := parseTimeWindow(r)
	bucketSec := 0
	if b := r.URL.Query().Get("bucket"); b != "" {
		if n, err := strconv.Atoi(b); err == nil && n > 0 {
			bucketSec = n
		}
	}
	if bucketSec == 0 {
		bucketSec = autoBucketSec(until.Sub(since))
	}

	// Cache preset windows (sliding now-relative ranges); arbitrary from/to windows
	// are unbounded in key space, so they bypass the cache.
	cacheable := r.URL.Query().Get("from") == "" || r.URL.Query().Get("to") == ""
	ck := "ts|" + clusterName + "|" + hostname + "|" + dimension + "|" + key + "|" +
		r.URL.Query().Get("time_range") + "|" + strconv.Itoa(bucketSec)

	var points []*store.QueryTimeseriesPoint
	if cacheable {
		if v, ok := h.cache.Get(ck); ok {
			points, _ = v.([]*store.QueryTimeseriesPoint)
		}
	}
	if points == nil {
		var err error
		points, err = h.repo.QueryTimeseries(r.Context(), clusterName, hostname, dimension, key, since, until, bucketSec)
		if err != nil {
			h.log.Warn().Err(err).Msg("query analytics timeseries failed")
			respondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if points == nil {
			points = []*store.QueryTimeseriesPoint{}
		}
		if cacheable {
			h.cache.Set(ck, points)
		}
	}
	respondOK(w, timeseriesResponse{
		Dimension: dimension, Key: key, Since: since, Until: until,
		BucketSec: bucketSec, Points: points,
	})
}

// parseTimeWindow resolves the [since, until) window. If both from and to are valid
// RFC3339 timestamps they define an arbitrary window; otherwise it falls back to the
// time_range preset ending at now.
func parseTimeWindow(r *http.Request) (since, until time.Time) {
	from, errF := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, errT := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if errF == nil && errT == nil && to.After(from) {
		return from, to
	}
	until = time.Now()
	tr := r.URL.Query().Get("time_range")
	if tr == "" {
		tr = "24h"
	}
	return until.Add(-parseTimeRange(tr)), until
}

// autoBucketSec picks a bucket width that keeps the series to a sane point count
// (~roughly 100–300 points) for the given span.
func autoBucketSec(span time.Duration) int {
	switch {
	case span <= 2*time.Hour:
		return 60
	case span <= 24*time.Hour:
		return 300
	case span <= 3*24*time.Hour:
		return 1800
	default:
		return 3600
	}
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
	case "30d":
		return 30 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// classifyStmtType maps a query sample to its statement class for the QAN Type
// column and the per-schema breakdown (e.g. "60 select / 30 insert / 10 update").
// Leading block comments (DBeaver/ORM markers) and whitespace are skipped first.
func classifyStmtType(sample string) string {
	s := strings.TrimSpace(sample)
	for strings.HasPrefix(s, "/*") {
		end := strings.Index(s, "*/")
		if end < 0 {
			break
		}
		s = strings.TrimSpace(s[end+2:])
	}
	kw := s
	if i := strings.IndexAny(kw, " \t\r\n("); i >= 0 {
		kw = kw[:i]
	}
	switch strings.ToUpper(kw) {
	case "SELECT", "WITH", "TABLE", "VALUES":
		return "select"
	case "INSERT":
		return "insert"
	case "UPDATE":
		return "update"
	case "DELETE":
		return "delete"
	case "REPLACE":
		return "replace"
	case "SHOW", "EXPLAIN", "DESCRIBE", "DESC":
		return "other"
	case "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME":
		return "ddl"
	default:
		return "other"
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
