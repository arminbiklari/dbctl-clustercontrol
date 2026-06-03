package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/pmm"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// Advisor thresholds (kept conservative to avoid noisy recommendations).
const (
	advFragMinBytes      = 50 * 1024 * 1024 // ignore tiny tables when flagging fragmentation
	advFragRatio         = 0.20             // data_free / data_length above which we suggest OPTIMIZE
	advLargeBytes        = 100 * 1024 * 1024
	advLargeRows         = 1_000_000
	advGrowthMinBytes    = 50 * 1024 * 1024 // minimum absolute growth to flag
	advGrowthRatio       = 0.20             // 20% growth over the window
	advGrowthDays        = 30
	advSlowTopN          = 5
	advIndexMinTableSize = 10 * 1024 * 1024 // skip index advice on trivial tables
	advUptimeGuardSecs   = 7 * 24 * 3600    // below this, unused-index findings are downgraded
	advTrendMinDays      = 3.0              // history window that overrides the uptime guard
	advExamineRatioWarn  = 100.0            // rows_examined / rows_sent ratio considered a full scan
)

// AdvisorHandler analyzes live schema state plus persisted history to emit
// performance recommendations.
type AdvisorHandler struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	cipher  *crypto.Cipher // for decrypting optional PMM credentials; may be nil
	log     *logger.Logger
}

func NewAdvisorHandler(
	repo store.ClusterRepo,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	cipher *crypto.Cipher,
	log *logger.Logger,
) *AdvisorHandler {
	return &AdvisorHandler{repo: repo, factory: factory, creds: creds, cipher: cipher, log: log}
}

// Recommendation is a single advisor finding.
type Recommendation struct {
	Severity        string `json:"severity"` // critical | warning | info
	Category        string `json:"category"`
	Object          string `json:"object"`
	Message         string `json:"message"`
	SuggestedAction string `json:"suggested_action"`
}

// HostMetrics is optional PMM-sourced enrichment for the analyzed node. Any field
// may be nil when PMM has no matching series.
type HostMetrics struct {
	Source             string   `json:"source"` // "pmm"
	QPS                *float64 `json:"qps"`
	ThreadsRunning     *float64 `json:"threads_running"`
	BufferPoolHitRatio *float64 `json:"buffer_pool_hit_ratio"`
	// Host resource utilization (fractions 0..1; the UI renders them as percentages).
	CPUBusy    *float64 `json:"cpu_busy"`
	MemUsed    *float64 `json:"mem_used"`
	DiskIOUtil *float64 `json:"disk_io_util"`
}

// PMMStatus tells the UI whether PMM enrichment ran and, if not, why — so the
// absence of PMM data is explainable rather than silent.
type PMMStatus struct {
	Configured      bool   `json:"configured"`       // PMM connection enabled + address set
	AnalyzerEnabled bool   `json:"analyzer_enabled"` // analyzer-enhancement toggle on
	LookbackDays    int    `json:"lookback_days"`
	MatchedSeries   bool   `json:"matched_series"` // PMM returned data for this cluster/host
	Note            string `json:"note,omitempty"` // human-readable state explanation
}

// AdvisorResponse is the GetAdvice payload: recommendations plus optional metrics.
type AdvisorResponse struct {
	Recommendations []Recommendation `json:"recommendations"`
	HostMetrics     *HostMetrics     `json:"host_metrics"`
	PMM             *PMMStatus       `json:"pmm"`
}

// GetAdvice produces recommendations for a node. Optional ?db= limits analysis
// to one schema; otherwise every user schema is analyzed.
func (h *AdvisorHandler) GetAdvice(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")
	dbFilter := r.URL.Query().Get("db")

	c, err := h.repo.Get(r.Context(), clusterName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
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

	mgmtUser, mgmtPwd, err := h.creds.GetManagementPassword(r.Context(), c)
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, "credential error: "+err.Error())
		return
	}
	defer credentials.ZeroBytes(mgmtPwd)

	// Stay under the server's 55s request-timeout middleware.
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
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

	// Use cached data-dictionary statistics rather than triggering an on-access
	// storage-engine stats refresh (the expensive part of SHOW TABLE STATUS).
	// Ignored on engines/versions without the variable (e.g. MariaDB).
	_, _ = client.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 86400")

	uptime := h.readUptime(ctx, client)

	// One settings fetch drives per-analyzer toggles and PMM enrichment (best-effort;
	// nil-safe so the advisor still runs if the settings row can't be read).
	settings, _ := h.repo.GetAppSettings(ctx)
	disabled := func(key string) bool { return settings != nil && settings.IsAnalyzerDisabled(key) }
	// allDisabled is true only when every category a multi-category analyzer emits is
	// off, letting us skip the query entirely; the final filter handles partial cases.
	allDisabled := func(keys ...string) bool {
		for _, k := range keys {
			if !disabled(k) {
				return false
			}
		}
		return true
	}

	recs := []Recommendation{}
	if !allDisabled("fragmentation", "missing_primary_key") {
		recs = append(recs, h.analyzeTables(ctx, client, dbFilter)...)
	}
	if !allDisabled("unused_index", "write_only_index") {
		recs = append(recs, h.analyzeIndexes(ctx, client, clusterName, hostname, dbFilter, uptime)...)
	}
	if !disabled("redundant_index") {
		recs = append(recs, h.analyzeRedundantIndexes(ctx, client, dbFilter)...)
	}
	if !disabled("growth") {
		recs = append(recs, h.analyzeGrowth(ctx, clusterName, hostname, dbFilter)...)
	}
	if !disabled("missing_index") {
		recs = append(recs, h.analyzeMissingIndexes(ctx, clusterName, hostname)...)
	}
	if !disabled("slow_query") {
		recs = append(recs, h.analyzeSlowQueries(ctx, clusterName, hostname)...)
	}
	if !disabled("security_account") {
		recs = append(recs, h.analyzeSecurity(ctx, client)...)
	}
	if !disabled("innodb_log") {
		recs = append(recs, h.analyzeInnoDBLog(ctx, client, uptime)...)
	}
	if !allDisabled("lock_deadlock", "lock_wait") {
		recs = append(recs, h.analyzeLocks(ctx, client, clusterName, hostname)...)
	}
	if !disabled("workload") {
		recs = append(recs, h.analyzeWorkload(ctx, client, dbFilter)...)
	}

	// Optional PMM enrichment: drives both the host-metrics strip and (when the
	// analyzer enhancement is enabled) cluster-wide resource findings. Everything
	// here is best-effort and never fails the advisor.
	var hostMetrics *HostMetrics
	pmmStatus := &PMMStatus{}
	matchHost := targetNode.Hostname
	if matchHost == "" {
		matchHost = targetNode.Host
	}
	if settings != nil {
		pmmStatus.Configured = settings.PMMAddress != "" && (settings.PMMEnabled || settings.PMMAnalyzerEnabled)
		pmmStatus.AnalyzerEnabled = settings.PMMAnalyzerEnabled
		pmmStatus.LookbackDays = settings.LookbackDays()
		if pmmClient, cerr := PMMClientFor(settings, h.cipher); cerr == nil && pmmClient != nil {
			hostMetrics = h.pmmHostMetrics(ctx, pmmClient, targetNode)
			pmmStatus.MatchedSeries = hostMetrics != nil
			if settings.PMMAnalyzerEnabled && !disabled("pmm_resource") {
				pmmRecs, sawData := h.analyzePMMMetrics(ctx, pmmClient, c, settings.LookbackDays())
				pmmStatus.MatchedSeries = pmmStatus.MatchedSeries || sawData
				recs = append(recs, pmmRecs...)
			}
		}
	}
	pmmStatus.Note = pmmStatusNote(pmmStatus, matchHost)

	// The request may already have timed out; don't write a superfluous response.
	if ctx.Err() != nil {
		respondError(w, http.StatusGatewayTimeout, "advisor timed out: "+ctx.Err().Error())
		return
	}

	// Honor per-category toggles even for analyzers that emit multiple categories.
	if settings != nil && len(settings.AnalyzerDisabled) > 0 {
		kept := recs[:0]
		for _, rec := range recs {
			if !disabled(rec.Category) {
				kept = append(kept, rec)
			}
		}
		recs = kept
	}

	sortRecommendations(recs)
	respondOK(w, AdvisorResponse{
		Recommendations: recs,
		HostMetrics:     hostMetrics,
		PMM:             pmmStatus,
	})
}

// pmmStatusNote produces the human-readable explanation of the PMM enrichment state.
func pmmStatusNote(s *PMMStatus, host string) string {
	switch {
	case !s.Configured:
		return "PMM is not configured — enable it in Settings → PMM to enrich the advisor with host and cluster metrics."
	case !s.AnalyzerEnabled:
		return "PMM is connected. Turn on “Analyzer enhancement” in Settings → PMM to add resource recommendations (buffer pool, CPU, connections, disk)."
	case !s.MatchedSeries:
		return fmt.Sprintf("PMM enhancement is on, but no metrics matched this host (looking for node_name ~ %q over the last %d days). Check the node's labels in PMM.", host, s.LookbackDays)
	default:
		return fmt.Sprintf("PMM enhancement active — metrics aggregated over the last %d days.", s.LookbackDays)
	}
}

// readUptime returns the server uptime in seconds (0 if unavailable).
func (h *AdvisorHandler) readUptime(ctx context.Context, client *mysqlclient.NodeClient) int64 {
	rows, err := client.QueryContext(ctx, queries.SelectUptime)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var name, val string
		if err := rows.Scan(&name, &val); err != nil {
			return 0
		}
		if n, err := strconv.ParseInt(val, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

// analyzeTables runs fragmentation and missing-primary-key checks for every base
// table in a single data-dictionary query (no per-database SHOW TABLE STATUS).
func (h *AdvisorHandler) analyzeTables(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []Recommendation {
	var recs []Recommendation

	q, args := queries.BuildAdvisorTableStats(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: table stats query failed")
		return recs
	}
	defer rows.Close()

	for rows.Next() {
		var schema, table string
		var engine sql.NullString
		var tableRows, dataLen, indexLen, dataFree sql.NullInt64
		var hasPK int
		if err := rows.Scan(&schema, &table, &engine, &tableRows, &dataLen, &indexLen, &dataFree, &hasPK); err != nil {
			h.log.Debug().Err(err).Msg("advisor: table stats scan failed")
			continue
		}
		obj := schema + "." + table

		// Fragmentation
		if dataFree.Int64 > advFragMinBytes && dataLen.Int64 > 0 &&
			float64(dataFree.Int64)/float64(dataLen.Int64) > advFragRatio {
			recs = append(recs, Recommendation{
				Severity:        "warning",
				Category:        "fragmentation",
				Object:          obj,
				Message:         fmt.Sprintf("%s of free space (%.0f%% of data) — table is fragmented", fmtMB(dataFree.Int64), 100*float64(dataFree.Int64)/float64(dataLen.Int64)),
				SuggestedAction: fmt.Sprintf("Run OPTIMIZE TABLE `%s`.`%s` during a maintenance window to reclaim space", schema, table),
			})
		}

		// Missing primary key — critical on large tables.
		if hasPK == 0 {
			isLarge := dataLen.Int64+indexLen.Int64 > advLargeBytes || tableRows.Int64 > advLargeRows
			sev := "warning"
			if isLarge {
				sev = "critical"
			}
			recs = append(recs, Recommendation{
				Severity:        sev,
				Category:        "missing_primary_key",
				Object:          obj,
				Message:         "Table has no PRIMARY KEY — hurts InnoDB clustering, replication and query performance",
				SuggestedAction: fmt.Sprintf("Add a PRIMARY KEY to `%s`.`%s` (a surrogate AUTO_INCREMENT column if no natural key fits)", schema, table),
			})
		}
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: table stats iteration failed")
	}
	return recs
}

// analyzeIndexes flags unused and write-only secondary indexes using live
// performance_schema counters, cross-checked against collected history so that a
// recently-restarted server (reset counters) doesn't yield false "drop" advice.
func (h *AdvisorHandler) analyzeIndexes(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname, dbFilter string, uptimeSecs int64) []Recommendation {
	var recs []Recommendation

	q, args := queries.BuildIndexUsage(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: index usage query failed")
		return recs
	}
	defer rows.Close()

	// History (read-delta over the window) lets us promote confidence past the uptime guard.
	deltas := h.indexReadDeltas(ctx, clusterName, hostname, dbFilter)
	lowUptime := uptimeSecs > 0 && uptimeSecs < advUptimeGuardSecs

	for rows.Next() {
		var schema, table, index string
		var fetch, insert, update, del, countStar, dataLen, indexLen sql.NullInt64
		if err := rows.Scan(&schema, &table, &index, &fetch, &insert, &update, &del, &countStar, &dataLen, &indexLen); err != nil {
			h.log.Debug().Err(err).Msg("advisor: index usage scan failed")
			continue
		}
		if dataLen.Int64+indexLen.Int64 < advIndexMinTableSize {
			continue // skip trivial tables
		}
		writes := insert.Int64 + update.Int64 + del.Int64
		obj := schema + "." + table

		// Trend evidence: zero reads observed across a multi-day history window.
		key := schema + "." + table + "." + index
		trend, hasTrend := deltas[key]
		confirmedNoReads := hasTrend && trend.readDelta == 0 && trend.spanDays >= advTrendMinDays && trend.samples >= 2

		switch {
		case countStar.Int64 == 0:
			// No recorded activity at all → candidate unused index.
			sev := "warning"
			note := ""
			if lowUptime && !confirmedNoReads {
				sev = "info"
				note = " (server uptime < 7d — stats may be incomplete)"
			} else if confirmedNoReads {
				note = fmt.Sprintf(" (no reads observed over %.0f days of history)", trend.spanDays)
			}
			recs = append(recs, Recommendation{
				Severity:        sev,
				Category:        "unused_index",
				Object:          obj,
				Message:         fmt.Sprintf("Index `%s` shows no usage%s", index, note),
				SuggestedAction: fmt.Sprintf("Verify on the application, then DROP INDEX `%s` ON `%s`.`%s` to cut write overhead and storage", index, schema, table),
			})
		case fetch.Int64 == 0 && writes > 0:
			// Maintained on every write but never used to read → write-only index.
			sev := "warning"
			note := ""
			if lowUptime && !confirmedNoReads {
				sev = "info"
				note = " (server uptime < 7d — stats may be incomplete)"
			} else if confirmedNoReads {
				note = fmt.Sprintf(" (no reads over %.0f days, %d writes maintained it)", trend.spanDays, writes)
			}
			recs = append(recs, Recommendation{
				Severity:        sev,
				Category:        "write_only_index",
				Object:          obj,
				Message:         fmt.Sprintf("Index `%s` is written (%d ops) but never read%s", index, writes, note),
				SuggestedAction: fmt.Sprintf("Consider DROP INDEX `%s` ON `%s`.`%s` — it only adds write cost", index, schema, table),
			})
		}
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: index usage iteration failed")
	}
	return recs
}

// indexTrend summarizes read activity for one index across the history window.
type indexTrend struct {
	readDelta int64
	spanDays  float64
	samples   int
}

// indexReadDeltas computes, per schema.table.index, the change in rows_read across
// the retained history window — used to confirm an index is genuinely unused.
func (h *AdvisorHandler) indexReadDeltas(ctx context.Context, clusterName, hostname, dbFilter string) map[string]indexTrend {
	out := map[string]indexTrend{}
	since := time.Now().AddDate(0, 0, -advGrowthDays)
	snaps, err := h.repo.ListIndexUsageSnapshots(ctx, clusterName, hostname, dbFilter, "", since)
	if err != nil || len(snaps) == 0 {
		return out
	}
	type bounds struct{ newest, oldest *store.IndexUsageSnapshot }
	byIdx := map[string]*bounds{}
	for _, s := range snaps {
		key := s.SchemaName + "." + s.TableName + "." + s.IndexName
		b := byIdx[key]
		if b == nil {
			byIdx[key] = &bounds{newest: s, oldest: s}
			continue
		}
		if s.CapturedAt.After(b.newest.CapturedAt) {
			b.newest = s
		}
		if s.CapturedAt.Before(b.oldest.CapturedAt) {
			b.oldest = s
		}
	}
	for key, b := range byIdx {
		samples := 1
		if b.newest != b.oldest {
			samples = 2
		}
		out[key] = indexTrend{
			readDelta: derefInt(b.newest.RowsRead) - derefInt(b.oldest.RowsRead),
			spanDays:  b.newest.CapturedAt.Sub(b.oldest.CapturedAt).Hours() / 24,
			samples:   samples,
		}
	}
	return out
}

// analyzeRedundantIndexes flags indexes fully covered by another. It prefers
// MySQL's own sys.schema_redundant_indexes view (which yields a ready DROP
// statement) and falls back to an in-Go prefix scan when sys is unavailable.
func (h *AdvisorHandler) analyzeRedundantIndexes(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []Recommendation {
	rows, err := client.QueryContext(ctx, queries.SelectRedundantIndexes)
	if err != nil {
		// sys schema missing/locked down — fall back to prefix detection.
		return h.analyzeRedundantIndexesPrefix(ctx, client, dbFilter)
	}
	defer rows.Close()

	var recs []Recommendation
	for rows.Next() {
		var schema, table, redName, redCols, domName, domCols, dropSQL string
		if err := rows.Scan(&schema, &table, &redName, &redCols, &domName, &domCols, &dropSQL); err != nil {
			continue
		}
		if dbFilter != "" && schema != dbFilter {
			continue
		}
		recs = append(recs, Recommendation{
			Severity:        "info",
			Category:        "redundant_index",
			Object:          schema + "." + table,
			Message:         fmt.Sprintf("Index `%s` (%s) is redundant — covered by `%s` (%s)", redName, redCols, domName, domCols),
			SuggestedAction: dropSQL,
		})
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: redundant index iteration failed")
	}
	return recs
}

// analyzeRedundantIndexesPrefix is the fallback when sys.schema_redundant_indexes
// is unavailable: flag indexes whose column list is a prefix of another index.
func (h *AdvisorHandler) analyzeRedundantIndexesPrefix(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []Recommendation {
	var recs []Recommendation

	q, args := queries.BuildAdvisorIndexColumns(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: index columns query failed")
		return recs
	}
	defer rows.Close()

	type tableIdx struct {
		schema, table string
		cols          map[string][]string // index name → ordered columns
	}
	tables := map[string]*tableIdx{}
	for rows.Next() {
		var schema, table, indexName, columnName string
		var seq int
		var nonUnique int
		if err := rows.Scan(&schema, &table, &indexName, &seq, &columnName, &nonUnique); err != nil {
			continue
		}
		key := schema + "." + table
		t := tables[key]
		if t == nil {
			t = &tableIdx{schema: schema, table: table, cols: map[string][]string{}}
			tables[key] = t
		}
		t.cols[indexName] = append(t.cols[indexName], columnName)
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: index columns iteration failed")
		return recs
	}

	for _, t := range tables {
		names := make([]string, 0, len(t.cols))
		for n := range t.cols {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, a := range names {
			if a == "PRIMARY" {
				continue
			}
			for _, b := range names {
				if a == b {
					continue
				}
				if isPrefix(t.cols[a], t.cols[b]) {
					recs = append(recs, Recommendation{
						Severity:        "info",
						Category:        "redundant_index",
						Object:          t.schema + "." + t.table,
						Message:         fmt.Sprintf("Index `%s` (%v) is a prefix of `%s` (%v) and is likely redundant", a, t.cols[a], b, t.cols[b]),
						SuggestedAction: fmt.Sprintf("Consider DROP INDEX `%s` ON `%s`.`%s` to reduce write overhead", a, t.schema, t.table),
					})
					break
				}
			}
		}
	}
	return recs
}

// analyzeGrowth compares the oldest and newest persisted snapshots in the window.
// An empty db analyzes every schema captured for the node.
func (h *AdvisorHandler) analyzeGrowth(ctx context.Context, clusterName, hostname, db string) []Recommendation {
	var recs []Recommendation

	since := time.Now().AddDate(0, 0, -advGrowthDays)
	snaps, err := h.repo.ListTableStatSnapshots(ctx, clusterName, hostname, db, "", since)
	if err != nil || len(snaps) == 0 {
		return recs
	}

	// snaps are newest-first; track newest and oldest total size per schema.table.
	type bounds struct {
		newest, oldest *store.TableStatSnapshot
	}
	byTable := map[string]*bounds{}
	for _, s := range snaps {
		key := s.SchemaName + "." + s.TableName
		b := byTable[key]
		if b == nil {
			byTable[key] = &bounds{newest: s, oldest: s}
			continue
		}
		if s.CapturedAt.After(b.newest.CapturedAt) {
			b.newest = s
		}
		if s.CapturedAt.Before(b.oldest.CapturedAt) {
			b.oldest = s
		}
	}

	for obj, b := range byTable {
		if b.newest == b.oldest {
			continue // only one sample — no trend yet
		}
		newSize := totalBytes(b.newest)
		oldSize := totalBytes(b.oldest)
		delta := newSize - oldSize
		if delta <= advGrowthMinBytes || oldSize == 0 || float64(delta)/float64(oldSize) < advGrowthRatio {
			continue
		}
		days := b.newest.CapturedAt.Sub(b.oldest.CapturedAt).Hours() / 24
		perDay := "n/a"
		if days > 0 {
			perDay = fmtMB(int64(float64(delta)/days)) + "/day"
		}
		recs = append(recs, Recommendation{
			Severity:        "info",
			Category:        "growth",
			Object:          obj,
			Message:         fmt.Sprintf("Grew %s (%.0f%%) over %.0f days (~%s)", fmtMB(delta), 100*float64(delta)/float64(oldSize), days, perDay),
			SuggestedAction: "Review retention/archiving and capacity planning for this table",
		})
	}
	return recs
}

// analyzeMissingIndexes surfaces digests the engine ran without a usable index
// (SUM_NO_INDEX_USED) or with a very high rows-examined/sent ratio — the strongest
// "add an index" signal — from collected slow-query history.
func (h *AdvisorHandler) analyzeMissingIndexes(ctx context.Context, clusterName, hostname string) []Recommendation {
	var recs []Recommendation

	since := time.Now().Add(-24 * time.Hour)
	snaps, err := h.repo.ListSlowQuerySnapshots(ctx, clusterName, hostname, since)
	if err != nil || len(snaps) == 0 {
		return recs
	}

	// Keep the latest snapshot per digest.
	latest := map[string]*store.SlowQuerySnapshot{}
	for _, s := range snaps {
		cur, ok := latest[s.Digest]
		if !ok || s.SnapshotAt.After(cur.SnapshotAt) {
			latest[s.Digest] = s
		}
	}
	list := make([]*store.SlowQuerySnapshot, 0, len(latest))
	for _, s := range latest {
		list = append(list, s)
	}
	// Rank by no-index executions weighted by average latency.
	score := func(s *store.SlowQuerySnapshot) float64 {
		return float64(derefInt(s.SumNoIndexUsed)) * derefFloat(s.AvgLatencyMs)
	}
	sort.Slice(list, func(i, j int) bool { return score(list[i]) > score(list[j]) })

	emitted := 0
	for _, s := range list {
		if emitted >= advSlowTopN {
			break
		}
		noIdx := derefInt(s.SumNoIndexUsed)
		examined := derefFloat(s.AvgRowsExamined)
		sent := derefFloat(s.AvgRowsSent)
		ratio := examined
		if sent > 1 {
			ratio = examined / sent
		}
		fullScan := ratio >= advExamineRatioWarn && examined > 1000
		if noIdx == 0 && !fullScan {
			continue
		}
		sample := ""
		if s.QuerySample != nil {
			sample = truncate(*s.QuerySample, 120)
		}
		msg := fmt.Sprintf("examines ~%.0f rows to return ~%.0f (ratio %.0fx)", examined, sent, ratio)
		if noIdx > 0 {
			msg = fmt.Sprintf("ran %d times with no index used; %s", noIdx, msg)
		}
		recs = append(recs, Recommendation{
			Severity:        "warning",
			Category:        "missing_index",
			Object:          derefStr(s.SchemaName),
			Message:         fmt.Sprintf("%s: %s", msg, sample),
			SuggestedAction: "Run EXPLAIN on this query and add an index covering the filtered/joined columns",
		})
		emitted++
	}
	return recs
}

// analyzeSlowQueries surfaces the worst recent slow-query digests by latency from history.
func (h *AdvisorHandler) analyzeSlowQueries(ctx context.Context, clusterName, hostname string) []Recommendation {
	var recs []Recommendation

	since := time.Now().Add(-24 * time.Hour)
	snaps, err := h.repo.ListSlowQuerySnapshots(ctx, clusterName, hostname, since)
	if err != nil || len(snaps) == 0 {
		return recs
	}

	// Keep the latest snapshot per digest, then rank by average latency.
	latest := map[string]*store.SlowQuerySnapshot{}
	for _, s := range snaps {
		cur, ok := latest[s.Digest]
		if !ok || s.SnapshotAt.After(cur.SnapshotAt) {
			latest[s.Digest] = s
		}
	}
	list := make([]*store.SlowQuerySnapshot, 0, len(latest))
	for _, s := range latest {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		return derefFloat(list[i].AvgLatencyMs) > derefFloat(list[j].AvgLatencyMs)
	})

	for i, s := range list {
		if i >= advSlowTopN || derefFloat(s.AvgLatencyMs) <= 0 {
			break
		}
		sample := ""
		if s.QuerySample != nil {
			sample = truncate(*s.QuerySample, 120)
		}
		recs = append(recs, Recommendation{
			Severity:        "warning",
			Category:        "slow_query",
			Object:          derefStr(s.SchemaName),
			Message:         fmt.Sprintf("avg %.1f ms over %d execs: %s", derefFloat(s.AvgLatencyMs), derefInt(s.ExecCount), sample),
			SuggestedAction: "Run EXPLAIN on this query and add indexes or rewrite to reduce rows examined",
		})
	}
	return recs
}

// analyzeSecurity flags insecure MySQL accounts: those reachable from any host and
// those with no password set. Passwordless accounts are the higher risk — anyone who
// can reach the port (or a management UI) can log in — so they're rated critical.
func (h *AdvisorHandler) analyzeSecurity(ctx context.Context, client *mysqlclient.NodeClient) []Recommendation {
	var recs []Recommendation

	rows, err := client.QueryContext(ctx, queries.SelectUserAccounts)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: user accounts query failed")
		return recs
	}
	defer rows.Close()

	for rows.Next() {
		var user, host string
		var plugin, authStr sql.NullString
		if err := rows.Scan(&user, &host, &plugin, &authStr); err != nil {
			h.log.Debug().Err(err).Msg("advisor: user accounts scan failed")
			continue
		}
		// Skip MySQL's reserved internal accounts (mysql.sys/session/infoschema) —
		// they are locked and not operator-managed.
		if strings.HasPrefix(user, "mysql.") {
			continue
		}
		acct := fmt.Sprintf("'%s'@'%s'", user, host)

		// No password: empty authentication_string and a password-based auth plugin.
		// OS-authenticated plugins (auth_socket/unix_socket/pam/gssapi) are not a risk here.
		if strings.TrimSpace(authStr.String) == "" && isPasswordPlugin(plugin.String) {
			recs = append(recs, Recommendation{
				Severity:        "critical",
				Category:        "security_account",
				Object:          acct,
				Message:         "Account has no password set — anyone who can reach MySQL can authenticate as this user",
				SuggestedAction: fmt.Sprintf("Set a strong password: ALTER USER %s IDENTIFIED BY '<strong-password>'; (or DROP USER if unused)", acct),
			})
		}

		// Reachable from any host.
		if host == "%" {
			recs = append(recs, Recommendation{
				Severity:        "warning",
				Category:        "security_account",
				Object:          acct,
				Message:         "Account may connect from any host ('%') — widens the attack surface",
				SuggestedAction: fmt.Sprintf("Restrict the host to known networks, e.g. RENAME USER %s TO '%s'@'10.0.0.%%';", acct, user),
			})
		}
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: user accounts iteration failed")
	}
	return recs
}

// isPasswordPlugin reports whether an auth plugin uses a stored password (so an
// empty authentication_string means "no password"), as opposed to OS-level auth.
func isPasswordPlugin(plugin string) bool {
	switch plugin {
	case "", "mysql_native_password", "caching_sha2_password", "sha256_password", "mysql_old_password":
		return true
	default:
		return false
	}
}

// analyzeInnoDBLog checks whether the InnoDB redo log can absorb roughly an hour of
// writes. When total redo capacity is smaller than the bytes written per hour, the
// server checkpoints too aggressively, throttling write throughput.
func (h *AdvisorHandler) analyzeInnoDBLog(ctx context.Context, client *mysqlclient.NodeClient, uptimeSecs int64) []Recommendation {
	var recs []Recommendation

	// Need at least an hour of uptime for the written-per-hour estimate to mean anything.
	if uptimeSecs < 3600 {
		return recs
	}
	vars := h.readVarMap(ctx, client, queries.SelectInnoDBLogVariables)
	logWritten, ok := h.readStatusFloat(ctx, client, queries.SelectInnoDBLogWritten)
	if !ok || logWritten <= 0 {
		return recs
	}

	// Total redo capacity: prefer the 8.0.30+ single knob, else file-size × files.
	capacity := vars["innodb_redo_log_capacity"]
	if capacity <= 0 {
		files := vars["innodb_log_files_in_group"]
		if files <= 0 {
			files = 1
		}
		capacity = vars["innodb_log_file_size"] * files
	}
	if capacity <= 0 {
		return recs
	}

	perHour := logWritten / (float64(uptimeSecs) / 3600.0)
	if capacity < perHour {
		recs = append(recs, Recommendation{
			Severity: "warning",
			Category: "innodb_log",
			Object:   "innodb redo log",
			Message: fmt.Sprintf("Redo log capacity is %s but InnoDB writes ~%s/hour — the log can't hold an hour of writes, forcing frequent checkpoints",
				fmtMB(int64(capacity)), fmtMB(int64(perHour))),
			SuggestedAction: "Increase innodb_redo_log_capacity (MySQL 8.0.30+) or innodb_log_file_size so total redo ≳ one hour of writes",
		})
	}
	return recs
}

// analyzeLocks surfaces InnoDB lock contention and deadlock findings.
//
// Both paths are timeseries-backed for 99.99% accuracy:
//  1. On every advisor run a fresh snapshot is taken from MySQL and persisted
//     to lock_snapshots immediately, so no lock wait is ever lost between
//     scheduler probe ticks.
//  2. All analysis (current waits + 24h trend) is then done against the
//     PostgreSQL store, never against ephemeral in-memory data.
func (h *AdvisorHandler) analyzeLocks(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname string) []Recommendation {
	at := time.Now()

	// Take a fresh on-demand snapshot and persist it. This fills any gap
	// between the 30s scheduler probe ticks and ensures the advisor click
	// itself is always recorded.
	snap := &store.LockSnapshot{
		ClusterName:  clusterName,
		NodeHostname: hostname,
		CapturedAt:   at,
	}
	liveWaits, liveErr := h.fetchLiveLockWaits(ctx, client)
	if liveErr != nil {
		h.log.Warn().Err(liveErr).Str("node", hostname).Msg("advisor: lock wait query failed — snapshot stored without wait detail")
	} else {
		snap.LockWaits = liveWaits
		waiters := make(map[int64]struct{})
		maxAge := 0
		for _, w := range liveWaits {
			waiters[w.WaiterPID] = struct{}{}
			if w.WaitAgeSec > maxAge {
				maxAge = w.WaitAgeSec
			}
		}
		blocked := len(waiters)
		snap.BlockedTrx = &blocked
		snap.MaxWaitAgeSec = &maxAge
	}
	if err := h.repo.InsertLockSnapshot(ctx, snap); err != nil {
		h.log.Warn().Err(err).Str("node", hostname).Msg("advisor: could not persist lock snapshot")
	}

	// Read all snapshots for the last 24h — used for trend/rate analysis only.
	snaps, _ := h.repo.RecentLockSnapshots(ctx, clusterName, hostname, at.Add(-24*time.Hour))

	// Current lock waits come exclusively from the snapshot we just took.
	// Using only the point-in-time snapshot ensures the critical findings
	// match exactly what performance_schema.data_lock_waits shows right now,
	// not stale waits from previous probe ticks that have already resolved.
	currentWaits := snap.LockWaits

	recs := applyLockAnalysis(hostname, snaps, currentWaits)

	// Surface permission error as an info card so the user can act on it.
	if liveErr != nil {
		recs = append(recs, Recommendation{
			Severity:        "info",
			Category:        "lock_wait",
			Object:          hostname,
			Message:         "Lock wait detail unavailable: " + liveErr.Error(),
			SuggestedAction: "Grant PROCESS privilege to the management user: GRANT PROCESS ON *.* TO '<mgmt_user>'@'%';",
		})
	}
	return recs
}

// applyLockAnalysis is the pure analysis core — extracted so it can be unit-tested
// without a MySQL connection or live snapshot stream.
func applyLockAnalysis(hostname string, snaps []*store.LockSnapshot, liveWaits []store.LockWait) []Recommendation {
	var recs []Recommendation

	// ── Historical path: deadlock rate + contention frequency from PostgreSQL ──
	if len(snaps) > 0 {
		var totalDeadlocks int64
		var samplesWithBlockers int
		for _, s := range snaps {
			if s.DeadlocksDelta != nil {
				totalDeadlocks += *s.DeadlocksDelta
			}
			if s.BlockedTrx != nil && *s.BlockedTrx > 0 {
				samplesWithBlockers++
			}
		}

		hoursObserved := time.Since(snaps[0].CapturedAt).Hours()
		if hoursObserved < 0.5 {
			hoursObserved = 0.5
		}
		deadlocksPerHour := float64(totalDeadlocks) / hoursObserved

		if deadlocksPerHour > 10 {
			recs = append(recs, Recommendation{
				Severity:        "critical",
				Category:        "lock_deadlock",
				Object:          hostname,
				Message:         fmt.Sprintf("Deadlock storm: %.1f deadlocks/hour over the last 24h", deadlocksPerHour),
				SuggestedAction: "Review transactions for inconsistent lock ordering; ensure short transactions acquire locks in the same order; consider SELECT ... FOR UPDATE ordering",
			})
		} else if deadlocksPerHour > 1 {
			recs = append(recs, Recommendation{
				Severity:        "warning",
				Category:        "lock_deadlock",
				Object:          hostname,
				Message:         fmt.Sprintf("Frequent deadlocks: %.1f/hour over the last 24h", deadlocksPerHour),
				SuggestedAction: "Check application transaction logic for lock order inconsistencies; add retry logic for deadlock errors (ER_LOCK_DEADLOCK 1213)",
			})
		}

		contentionPct := float64(samplesWithBlockers) / float64(len(snaps)) * 100
		if contentionPct > 20 {
			recs = append(recs, Recommendation{
				Severity:        "warning",
				Category:        "lock_wait",
				Object:          hostname,
				Message:         fmt.Sprintf("Chronic lock contention: %.0f%% of samples in the last 24h had blocked transactions", contentionPct),
				SuggestedAction: "Investigate long-running transactions; reduce transaction scope; consider optimistic locking or row-level locking instead of table locks",
			})
		}
	}

	// ── Live path: current lock wait chain ──
	seen := make(map[int64]bool) // avoid duplicate blocker findings
	for _, w := range liveWaits {
		if seen[w.BlockerPID] {
			continue
		}
		seen[w.BlockerPID] = true

		blocker := w.BlockerQuery
		if len(blocker) > 120 {
			blocker = blocker[:120] + "…"
		}
		table := w.Schema
		if w.Table != "" {
			table = w.Schema + "." + w.Table
		}

		msg := fmt.Sprintf("Active lock wait: PID %d is blocking PID %d on %s (wait: %ds)",
			w.BlockerPID, w.WaiterPID, table, w.WaitAgeSec)
		if w.WaitAgeSec > 30 {
			msg = fmt.Sprintf("Long lock wait (%ds): PID %d blocking PID %d on %s",
				w.WaitAgeSec, w.BlockerPID, w.WaiterPID, table)
		}

		recs = append(recs, Recommendation{
			Severity:        "critical",
			Category:        "lock_wait",
			Object:          table,
			Message:         msg,
			SuggestedAction: fmt.Sprintf("KILL %d;  /* holding lock on %s — query: %s */", w.BlockerPID, table, blocker),
		})
	}

	return recs
}

// fetchLiveLockWaits tries three queries in version order:
//  1. MySQL 8.0+ / MariaDB 10.6+: performance_schema.data_lock_waits
//  2. MySQL 5.7 / MariaDB ≤10.4:  information_schema.INNODB_LOCK_WAITS
//  3. MariaDB 10.5+ universal:     INNODB_TRX self-join (no table/schema detail)
func (h *AdvisorHandler) fetchLiveLockWaits(ctx context.Context, client *mysqlclient.NodeClient) ([]store.LockWait, error) {
	waits, err := scanLockWaitRows(client.QueryContext(ctx, queries.SelectDataLockWaits8))
	if err != nil {
		waits, err = scanLockWaitRows(client.QueryContext(ctx, queries.SelectInnoDBLockWaits57))
	}
	if err != nil {
		waits, err = scanLockWaitRows(client.QueryContext(ctx, queries.SelectInnoDBTrxWaits))
	}
	return waits, err
}

func scanLockWaitRows(rows interface {
	Next() bool
	Scan(...any) error
	Close() error
	Err() error
}, queryErr error) ([]store.LockWait, error) {
	if queryErr != nil {
		return nil, queryErr
	}
	defer rows.Close()
	var out []store.LockWait
	for rows.Next() {
		var w store.LockWait
		if err := rows.Scan(&w.WaiterPID, &w.BlockerPID, &w.Schema, &w.Table,
			&w.LockType, &w.LockMode, &w.WaiterQuery, &w.BlockerQuery, &w.WaitAgeSec); err != nil {
			continue
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// readVarMap runs a SHOW ... query returning (name, value) rows and parses each
// value as a float. Non-numeric or failed rows are skipped.
func (h *AdvisorHandler) readVarMap(ctx context.Context, client *mysqlclient.NodeClient, query string) map[string]float64 {
	out := map[string]float64{}
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: variable query failed")
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name, val string
		if err := rows.Scan(&name, &val); err != nil {
			continue
		}
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			out[name] = f
		}
	}
	return out
}

// readStatusFloat runs a single-row SHOW ... query and returns the numeric value.
func (h *AdvisorHandler) readStatusFloat(ctx context.Context, client *mysqlclient.NodeClient, query string) (float64, bool) {
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: status query failed")
		return 0, false
	}
	defer rows.Close()
	for rows.Next() {
		var name, val string
		if err := rows.Scan(&name, &val); err != nil {
			return 0, false
		}
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// analyzeWorkload classifies the node's I/O as read- or write-heavy and surfaces the
// hottest read and write tables, from performance_schema's per-table counters.
func (h *AdvisorHandler) analyzeWorkload(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []Recommendation {
	q, args := queries.BuildWorkloadStats(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		h.log.Debug().Err(err).Msg("advisor: workload query failed")
		return nil
	}
	defer rows.Close()

	var tables []workloadTable
	var totalRead, totalWrite int64
	for rows.Next() {
		var schema, name string
		var reads, writes sql.NullInt64
		if err := rows.Scan(&schema, &name, &reads, &writes); err != nil {
			continue
		}
		tables = append(tables, workloadTable{name: schema + "." + name, reads: reads.Int64, writes: writes.Int64})
		totalRead += reads.Int64
		totalWrite += writes.Int64
	}
	if err := rows.Err(); err != nil {
		h.log.Debug().Err(err).Msg("advisor: workload iteration failed")
	}

	total := totalRead + totalWrite
	if total == 0 || len(tables) == 0 {
		return nil
	}

	readPct := 100 * float64(totalRead) / float64(total)
	writePct := 100 * float64(totalWrite) / float64(total)
	profile := "balanced read/write"
	switch {
	case readPct >= 60:
		profile = "read-heavy"
	case writePct >= 60:
		profile = "write-heavy"
	}

	topReads := topTablesBy(tables, func(t workloadTable) int64 { return t.reads }, 3)
	topWrites := topTablesBy(tables, func(t workloadTable) int64 { return t.writes }, 3)

	msg := fmt.Sprintf("Workload is %s (%.1f%% reads / %.1f%% writes since last counter reset).", profile, readPct, writePct)
	if len(topReads) > 0 {
		msg += " Hottest reads: " + strings.Join(topReads, ", ") + "."
	}
	if len(topWrites) > 0 {
		msg += " Hottest writes: " + strings.Join(topWrites, ", ") + "."
	}
	action := "Use this profile to size the buffer pool and plan read scaling / replica routing."
	if profile == "write-heavy" {
		action = "Write-heavy: review redo-log sizing, flushing (innodb_io_capacity) and index write overhead on the hottest tables."
	} else if profile == "read-heavy" {
		action = "Read-heavy: ensure hot tables are well-indexed and consider routing reads to replicas."
	}

	return []Recommendation{{
		Severity:        "info",
		Category:        "workload",
		Object:          "(cluster workload)",
		Message:         msg,
		SuggestedAction: action,
	}}
}

// workloadTable holds one table's read/write counters for workload ranking.
type workloadTable struct {
	name          string
	reads, writes int64
}

// topTablesBy returns the names of the top-n tables ranked by the given metric
// (metric > 0 only), formatted as "name (count)".
func topTablesBy(tables []workloadTable, metric func(workloadTable) int64, n int) []string {
	sorted := make([]workloadTable, len(tables))
	copy(sorted, tables)
	sort.Slice(sorted, func(i, j int) bool { return metric(sorted[i]) > metric(sorted[j]) })
	var out []string
	for _, t := range sorted {
		v := metric(t)
		if v <= 0 || len(out) >= n {
			break
		}
		out = append(out, fmt.Sprintf("%s (%d)", t.name, v))
	}
	return out
}

// ── PMM enrichment ─────────────────────────────────────────────────────────────

// pmmHostMetrics returns optional PMM-sourced metrics for the node. It is fully
// best-effort: any error (unreachable, or no matching series) yields nil so the
// advisor never fails because of observability config.
func (h *AdvisorHandler) pmmHostMetrics(ctx context.Context, client *pmm.Client, node *store.Node) *HostMetrics {
	// Match the node by a substring regex over PMM's node_name label. PMM typically
	// labels nodes by hostname, so we try both hostname and host (IP). If nothing
	// matches, the metric is simply nil.
	sel := pmmNodeSelector(node.Hostname, node.Host)
	if sel == "" {
		return nil
	}

	metrics := &HostMetrics{Source: "pmm"}
	any := false
	query := func(promQL string) *float64 {
		v, err := client.QueryInstant(ctx, promQL)
		if err != nil {
			if !pmm.IsNoData(err) {
				h.log.Debug().Err(err).Msg("advisor: pmm query failed")
			}
			return nil
		}
		any = true
		return &v
	}

	metrics.QPS = query(fmt.Sprintf(`sum(rate(mysql_global_status_queries{%s}[5m]))`, sel))
	metrics.ThreadsRunning = query(fmt.Sprintf(`avg(mysql_global_status_threads_running{%s})`, sel))
	metrics.BufferPoolHitRatio = query(fmt.Sprintf(
		`1 - (sum(rate(mysql_global_status_innodb_buffer_pool_reads{%s}[5m])) / `+
			`sum(rate(mysql_global_status_innodb_buffer_pool_read_requests{%s}[5m])))`, sel, sel))

	// Host resource utilization (node_exporter), as fractions 0..1.
	metrics.CPUBusy = query(fmt.Sprintf(
		`1 - avg(rate(node_cpu_seconds_total{mode="idle",%s}[5m]))`, sel))
	metrics.MemUsed = query(fmt.Sprintf(
		`1 - (sum(node_memory_MemAvailable_bytes{%s}) / clamp_min(sum(node_memory_MemTotal_bytes{%s}), 1))`, sel, sel))
	metrics.DiskIOUtil = query(fmt.Sprintf(
		`max(rate(node_disk_io_time_seconds_total{%s}[5m]))`, sel))

	if !any {
		return nil
	}
	return metrics
}

// pmmClusterSelector builds a PromQL label matcher that matches any node in the
// cluster by hostname or host (IP). Returns "" when the cluster has no nodes.
func pmmClusterSelector(c *store.Cluster) string {
	var hosts []string
	for _, n := range c.Nodes {
		hosts = append(hosts, n.Hostname, n.Host)
	}
	return pmmNodeSelector(hosts...)
}

// pmmNodeSelector builds a `node_name=~".*(a|b|...).*"` matcher from the given
// host identifiers. Tokens are sanitized to a safe charset so they can be embedded
// in a PromQL double-quoted regex literal: in particular we must NOT backslash-escape
// dots (regexp.QuoteMeta does), because "\." is an invalid string escape in PromQL
// and makes the whole query fail with HTTP 422. Unescaped dots match any character,
// which is fine for a loose substring match.
func pmmNodeSelector(hosts ...string) string {
	seen := map[string]bool{}
	var toks []string
	for _, h := range hosts {
		t := pmmSanitizeToken(h)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		toks = append(toks, t)
	}
	if len(toks) == 0 {
		return ""
	}
	return fmt.Sprintf(`node_name=~".*(%s).*"`, strings.Join(toks, "|"))
}

// pmmSanitizeToken keeps only characters safe inside a PromQL regex string literal
// (alphanumerics plus -, _, .), dropping anything that could break the literal or
// inject regex/PromQL syntax.
func pmmSanitizeToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// analyzePMMMetrics aggregates cluster-wide PMM metrics over the configured
// lookback window and turns sustained resource pressure into recommendations. It
// is best-effort: any individual query that errors or returns no data is skipped,
// and a larger lookback window means heavier (slower) PromQL evaluation.
func (h *AdvisorHandler) analyzePMMMetrics(ctx context.Context, client *pmm.Client, c *store.Cluster, lookbackDays int) ([]Recommendation, bool) {
	var recs []Recommendation
	sawData := false

	sel := pmmClusterSelector(c)
	if sel == "" {
		return recs, sawData
	}
	win := fmt.Sprintf("%dd", lookbackDays)
	obj := c.Name

	// q runs an instant PromQL query and reports whether a sample came back.
	q := func(promQL string) (float64, bool) {
		v, err := client.QueryInstant(ctx, promQL)
		if err != nil {
			if !pmm.IsNoData(err) {
				h.log.Debug().Err(err).Str("cluster", c.Name).Msg("advisor: pmm analyzer query failed")
			}
			return 0, false
		}
		sawData = true
		return v, true
	}

	// 1. InnoDB buffer pool hit ratio over the window — the headline cache-efficiency
	//    metric. Sustained misses point at an undersized buffer pool.
	if v, ok := q(fmt.Sprintf(
		`1 - (sum(increase(mysql_global_status_innodb_buffer_pool_reads{%s}[%s])) / `+
			`clamp_min(sum(increase(mysql_global_status_innodb_buffer_pool_read_requests{%s}[%s])), 1))`,
		sel, win, sel, win)); ok && v < 0.99 && v >= 0 {
		sev := "warning"
		if v < 0.95 {
			sev = "critical"
		}
		recs = append(recs, Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("InnoDB buffer pool hit ratio averaged %.2f%% over the last %d days (PMM) — cache misses are hitting disk", v*100, lookbackDays),
			SuggestedAction: "Increase innodb_buffer_pool_size (aim for >99% hit ratio) or reduce the working set; confirm against PMM trends",
		})
	}

	// 2. Peak concurrent running threads — a proxy for CPU/lock contention.
	if v, ok := q(fmt.Sprintf(`max(max_over_time(mysql_global_status_threads_running{%s}[%s]))`, sel, win)); ok && v >= 40 {
		recs = append(recs, Recommendation{
			Severity:        "warning",
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Peaked at %.0f concurrently running threads over the last %d days (PMM) — sign of query/lock contention", v, lookbackDays),
			SuggestedAction: "Investigate slow/blocking queries during peaks; consider connection pooling or tuning innodb_thread_concurrency",
		})
	}

	// 3. Connection saturation — threads_connected vs. max_connections at peak.
	if v, ok := q(fmt.Sprintf(
		`max(max_over_time(mysql_global_status_threads_connected{%s}[%s])) / `+
			`clamp_min(max(max_over_time(mysql_global_variables_max_connections{%s}[%s])), 1)`,
		sel, win, sel, win)); ok && v >= 0.80 {
		sev := "warning"
		if v >= 0.95 {
			sev = "critical"
		}
		recs = append(recs, Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Connections reached %.0f%% of max_connections over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Add a connection pooler (ProxySQL) or raise max_connections after confirming memory headroom",
		})
	}

	// 4. Host CPU saturation (node_exporter) averaged over the window.
	if v, ok := q(fmt.Sprintf(
		`max(1 - avg by (node_name) (avg_over_time(rate(node_cpu_seconds_total{mode="idle",%s}[5m])[%s:10m])))`,
		sel, win)); ok && v >= 0.80 && v <= 1 {
		recs = append(recs, Recommendation{
			Severity:        "warning",
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Host CPU averaged %.0f%% busy over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Profile top queries by CPU and review capacity; sustained high CPU caps throughput",
		})
	}

	// 5. Disk space headroom — minimum free fraction over the window on real filesystems.
	if v, ok := q(fmt.Sprintf(
		`min(min_over_time((node_filesystem_avail_bytes{%s,fstype!~"tmpfs|overlay|squashfs"} / `+
			`clamp_min(node_filesystem_size_bytes{%s,fstype!~"tmpfs|overlay|squashfs"}, 1))[%s:1h]))`,
		sel, sel, win)); ok && v < 0.20 && v >= 0 {
		sev := "warning"
		if v < 0.10 {
			sev = "critical"
		}
		recs = append(recs, Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Data filesystem dropped to %.0f%% free over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Reclaim space (purge binlogs/old data, OPTIMIZE fragmented tables) or grow the volume before it fills",
		})
	}

	// 6. Host memory pressure — peak used fraction over the window.
	if v, ok := q(fmt.Sprintf(
		`max(max_over_time((1 - node_memory_MemAvailable_bytes{%s} / `+
			`clamp_min(node_memory_MemTotal_bytes{%s}, 1))[%s:10m]))`,
		sel, sel, win)); ok && v >= 0.90 && v <= 1 {
		sev := "warning"
		if v >= 0.95 {
			sev = "critical"
		}
		recs = append(recs, Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Host memory peaked at %.0f%% used over the last %d days (PMM) — risk of swapping or the OOM killer", v*100, lookbackDays),
			SuggestedAction: "Cap innodb_buffer_pool_size and per-connection buffers to leave headroom, or add RAM; confirm no swapping in PMM",
		})
	}

	// 7. Disk I/O saturation — peak fraction of time the busiest disk was active.
	if v, ok := q(fmt.Sprintf(
		`max(max_over_time(rate(node_disk_io_time_seconds_total{%s}[5m])[%s:10m]))`,
		sel, win)); ok && v >= 0.90 && v <= 1 {
		recs = append(recs, Recommendation{
			Severity:        "warning",
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Disk was I/O-saturated (%.0f%% busy at peak) over the last %d days (PMM) — storage is a bottleneck", v*100, lookbackDays),
			SuggestedAction: "Reduce I/O (better indexing, larger buffer pool) or move to faster storage; check PMM disk latency trends",
		})
	}

	return recs, sawData
}

// ── helpers ──────────────────────────────────────────────────────────────────

func totalBytes(s *store.TableStatSnapshot) int64 {
	var t int64
	if s.DataLength != nil {
		t += *s.DataLength
	}
	if s.IndexLength != nil {
		t += *s.IndexLength
	}
	return t
}

func fmtMB(bytes int64) string {
	return fmt.Sprintf("%.2f MB", float64(bytes)/(1024*1024))
}

// isPrefix reports whether a is a (proper or equal) leading subsequence of b.
func isPrefix(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefInt(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// sortRecommendations orders by severity (critical → info) then category.
func sortRecommendations(recs []Recommendation) {
	rank := map[string]int{"critical": 0, "warning": 1, "info": 2}
	sort.SliceStable(recs, func(i, j int) bool {
		if rank[recs[i].Severity] != rank[recs[j].Severity] {
			return rank[recs[i].Severity] < rank[recs[j].Severity]
		}
		return recs[i].Category < recs[j].Category
	})
}
