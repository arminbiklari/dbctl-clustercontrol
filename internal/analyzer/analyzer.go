// Package analyzer is the ANALYZER component: it reads snapshot data that the
// SCHEDULER wrote to PostgreSQL, runs all performance-analysis functions, and
// persists Recommendation rows so the HTTP SERVER can serve them without
// running expensive live queries on every request.
package analyzer

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/cache"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/pmm"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Thresholds (kept conservative to avoid noisy recommendations).
const (
	advFragMinBytes      = 50 * 1024 * 1024
	advFragRatio         = 0.20
	advLargeBytes        = 100 * 1024 * 1024
	advLargeRows         = 1_000_000
	advGrowthMinBytes    = 50 * 1024 * 1024
	advGrowthRatio       = 0.20
	advGrowthDays        = 30
	advSlowTopN          = 5
	advIndexMinTableSize = 10 * 1024 * 1024
	advUptimeGuardSecs   = 7 * 24 * 3600
	advTrendMinDays      = 3.0
	advExamineRatioWarn  = 100.0
	// snapshotCacheTTL bounds how often the 30-day table-stat / index-usage windows
	// are re-read from PostgreSQL. Those snapshots only change on the 24h schema
	// probe, so re-scanning a month of rows every 5-minute analysis cycle is wasted
	// I/O; caching for a few hours yields identical recommendations.
	snapshotCacheTTL = 6 * time.Hour
)

// Analyzer holds the dependencies needed to analyze a MySQL node.
type Analyzer struct {
	store   AnalyzerStore
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	cipher  *crypto.Cipher // may be nil — PMM password decryption
	log     *logger.Logger

	// 30-day snapshot read caches (keyed by cluster|node|dbFilter). Read-only data
	// shared across analysis cycles; see snapshotCacheTTL.
	tableStatCache  *cache.TTL[[]*store.TableStatSnapshot]
	indexUsageCache *cache.TTL[[]*store.IndexUsageSnapshot]
}

// New creates an Analyzer.
func New(
	st AnalyzerStore,
	factory *mysqlclient.NodeClientFactory,
	creds credentials.Provider,
	cipher *crypto.Cipher,
	log *logger.Logger,
) *Analyzer {
	return &Analyzer{
		store: st, factory: factory, creds: creds, cipher: cipher, log: log,
		tableStatCache:  cache.NewTTL[[]*store.TableStatSnapshot](snapshotCacheTTL),
		indexUsageCache: cache.NewTTL[[]*store.IndexUsageSnapshot](snapshotCacheTTL),
	}
}

// snapshotCacheKey builds the per-node, per-filter key for the 30-day read caches.
func snapshotCacheKey(cluster, host, dbFilter string) string {
	return cluster + "\x00" + host + "\x00" + dbFilter
}

// AnalyzeNode runs all 11 analysis functions for a single node, stores the results
// in the recommendations table, and returns them. Any individual analyzer failure
// is logged and skipped (best-effort).
func (a *Analyzer) AnalyzeNode(ctx context.Context, clusterName, nodeHostname, dbFilter string) ([]domain.Recommendation, *domain.HostMetrics, *domain.PMMStatus, error) {
	c, err := a.store.Get(ctx, clusterName)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("get cluster: %w", err)
	}

	var targetNode *store.Node
	for _, n := range c.Nodes {
		if n.Hostname == nodeHostname {
			targetNode = n
			break
		}
	}
	if targetNode == nil {
		return nil, nil, nil, fmt.Errorf("node %q not found in cluster %q", nodeHostname, clusterName)
	}

	mgmtUser, mgmtPwd, err := a.creds.GetManagementPassword(ctx, c)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("credential error: %w", err)
	}
	defer credentials.ZeroBytes(mgmtPwd)

	client, err := a.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: targetNode.Hostname,
		Host:     targetNode.Host,
		Port:     targetNode.Port,
	}, mgmtUser, mgmtPwd)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("connection error: %w", err)
	}
	defer client.Close()

	_, _ = client.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 86400")

	uptime := a.readUptime(ctx, client)

	settings, _ := a.store.GetAppSettings(ctx)
	disabled := func(key string) bool { return settings != nil && settings.IsAnalyzerDisabled(key) }
	allDisabled := func(keys ...string) bool {
		for _, k := range keys {
			if !disabled(k) {
				return false
			}
		}
		return true
	}

	var recs []domain.Recommendation
	if !allDisabled("fragmentation", "missing_primary_key") {
		recs = append(recs, a.analyzeTables(ctx, client, dbFilter)...)
	}
	if !allDisabled("unused_index", "write_only_index") {
		recs = append(recs, a.analyzeIndexes(ctx, client, clusterName, nodeHostname, dbFilter, uptime)...)
	}
	if !disabled("redundant_index") {
		recs = append(recs, a.analyzeRedundantIndexes(ctx, client, dbFilter)...)
	}
	if !disabled("growth") {
		recs = append(recs, a.analyzeGrowth(ctx, clusterName, nodeHostname, dbFilter)...)
	}
	// Both missing-index and slow-query analyses read the same 24h slow-query
	// snapshots — fetch once and share the slice (read-only in both).
	if !disabled("missing_index") || !disabled("slow_query") {
		since := time.Now().Add(-24 * time.Hour)
		slowSnaps, err := a.store.ListSlowQuerySnapshots(ctx, clusterName, nodeHostname, since)
		if err != nil {
			a.log.Debug().Err(err).Str("node", nodeHostname).Msg("analyzer: slow-query snapshot read failed")
		}
		if !disabled("missing_index") {
			recs = append(recs, a.analyzeMissingIndexes(slowSnaps)...)
		}
		if !disabled("slow_query") {
			recs = append(recs, a.analyzeSlowQueries(slowSnaps)...)
		}
	}
	if !disabled("security_account") {
		recs = append(recs, a.analyzeSecurity(ctx, client)...)
	}
	if !disabled("innodb_log") {
		recs = append(recs, a.analyzeInnoDBLog(ctx, client, uptime)...)
	}
	if !allDisabled("lock_deadlock", "lock_wait") {
		recs = append(recs, a.analyzeLocks(ctx, client, clusterName, nodeHostname)...)
	}
	if !disabled("workload") {
		recs = append(recs, a.analyzeWorkload(ctx, clusterName, nodeHostname)...)
	}

	var hostMetrics *domain.HostMetrics
	pmmStatus := &domain.PMMStatus{}
	matchHost := targetNode.Hostname
	if matchHost == "" {
		matchHost = targetNode.Host
	}

	if settings != nil {
		pmmStatus.Configured = settings.PMMAddress != "" && (settings.PMMEnabled || settings.PMMAnalyzerEnabled)
		pmmStatus.AnalyzerEnabled = settings.PMMAnalyzerEnabled
		pmmStatus.LookbackDays = settings.LookbackDays()
		if pmmClient, cerr := PMMClientFor(settings, a.cipher); cerr == nil && pmmClient != nil {
			hostMetrics = a.pmmHostMetrics(ctx, pmmClient, targetNode)
			pmmStatus.MatchedSeries = hostMetrics != nil
			if settings.PMMAnalyzerEnabled && !disabled("pmm_resource") {
				pmmRecs, sawData := a.analyzePMMMetrics(ctx, pmmClient, c, settings.LookbackDays())
				pmmStatus.MatchedSeries = pmmStatus.MatchedSeries || sawData
				recs = append(recs, pmmRecs...)
			}
		}
	}
	pmmStatus.Note = pmmStatusNote(pmmStatus, matchHost)

	// Filter disabled categories.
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

	// Persist results so the HTTP SERVER can serve them without re-running analysis.
	if err := a.store.UpsertRecommendations(ctx, clusterName, nodeHostname, recs); err != nil {
		a.log.Warn().Err(err).Str("cluster", clusterName).Str("node", nodeHostname).
			Msg("analyzer: failed to persist recommendations")
	}
	a.persistMeta(ctx, clusterName, nodeHostname, hostMetrics, pmmStatus)

	// Server configuration snapshot for the Smart Advisor (best-effort).
	if cfgJSON := a.collectServerConfig(ctx, client); cfgJSON != nil {
		if err := a.store.UpsertServerConfig(ctx, clusterName, nodeHostname, cfgJSON); err != nil {
			a.log.Warn().Err(err).Str("cluster", clusterName).Str("node", nodeHostname).
				Msg("analyzer: failed to persist server config")
		}
	}

	return recs, hostMetrics, pmmStatus, nil
}

// hostMetricsWire / pmmStatusWire are the snake_case wire forms persisted as JSONB
// and served verbatim by the HTTP SERVER's advisor endpoint. They are the canonical
// contract between ANALYZER (writer) and HTTP SERVER (reader); the frontend's
// HostMetrics / PMMStatus types mirror them.
type hostMetricsWire struct {
	Source             string   `json:"source"`
	QPS                *float64 `json:"qps"`
	ThreadsRunning     *float64 `json:"threads_running"`
	BufferPoolHitRatio *float64 `json:"buffer_pool_hit_ratio"`
	CPUBusy            *float64 `json:"cpu_busy"`
	MemUsed            *float64 `json:"mem_used"`
	DiskIOUtil         *float64 `json:"disk_io_util"`
}

type pmmStatusWire struct {
	Configured      bool   `json:"configured"`
	AnalyzerEnabled bool   `json:"analyzer_enabled"`
	LookbackDays    int    `json:"lookback_days"`
	MatchedSeries   bool   `json:"matched_series"`
	Note            string `json:"note,omitempty"`
}

// persistMeta marshals host metrics + PMM status into the wire shape and stores
// them. Best-effort: a marshalling or store failure only drops enrichment.
func (a *Analyzer) persistMeta(ctx context.Context, clusterName, nodeHostname string, hm *domain.HostMetrics, pmmStatus *domain.PMMStatus) {
	var hmJSON, pmmJSON []byte
	if hm != nil {
		hmJSON, _ = json.Marshal(hostMetricsWire{
			Source:             hm.Source,
			QPS:                hm.QPS,
			ThreadsRunning:     hm.ThreadsRunning,
			BufferPoolHitRatio: hm.BufferPoolHitRatio,
			CPUBusy:            hm.CPUBusy,
			MemUsed:            hm.MemUsed,
			DiskIOUtil:         hm.DiskIOUtil,
		})
	}
	if pmmStatus != nil {
		pmmJSON, _ = json.Marshal(pmmStatusWire{
			Configured:      pmmStatus.Configured,
			AnalyzerEnabled: pmmStatus.AnalyzerEnabled,
			LookbackDays:    pmmStatus.LookbackDays,
			MatchedSeries:   pmmStatus.MatchedSeries,
			Note:            pmmStatus.Note,
		})
	}
	if err := a.store.UpsertAdvisorMeta(ctx, clusterName, nodeHostname, hmJSON, pmmJSON); err != nil {
		a.log.Warn().Err(err).Str("cluster", clusterName).Str("node", nodeHostname).
			Msg("analyzer: failed to persist advisor meta")
	}
}

// PMMClientFor builds a PMM client from an already-fetched settings row.
// Returns (nil, nil) when PMM is not configured (not an error).
func PMMClientFor(s *store.AppSettings, cipher *crypto.Cipher) (*pmm.Client, error) {
	if s == nil || s.PMMAddress == "" || !(s.PMMEnabled || s.PMMAnalyzerEnabled) {
		return nil, nil
	}
	password := ""
	if len(s.PMMPasswordEnc) > 0 && cipher != nil {
		if pw, derr := cipher.DecryptString(string(s.PMMPasswordEnc)); derr == nil {
			password = pw
		}
	}
	return pmm.New(pmm.Config{
		Address:       s.PMMAddress,
		Username:      s.PMMUsername,
		Password:      password,
		TLSSkipVerify: s.PMMTLSSkipVerify,
	})
}

func pmmStatusNote(s *domain.PMMStatus, host string) string {
	switch {
	case !s.Configured:
		return "PMM is not configured — enable it in Settings → PMM to enrich the advisor with host and cluster metrics."
	case !s.AnalyzerEnabled:
		return `PMM is connected. Turn on "Analyzer enhancement" in Settings → PMM to add resource recommendations.`
	case !s.MatchedSeries:
		return fmt.Sprintf("PMM enhancement is on, but no metrics matched this host (looking for node_name ~ %q over the last %d days). Check the node's labels in PMM.", host, s.LookbackDays)
	default:
		return fmt.Sprintf("PMM enhancement active — metrics aggregated over the last %d days.", s.LookbackDays)
	}
}

// ── Analysis functions ────────────────────────────────────────────────────────

func (a *Analyzer) readUptime(ctx context.Context, client *mysqlclient.NodeClient) int64 {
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

func (a *Analyzer) analyzeTables(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []domain.Recommendation {
	var recs []domain.Recommendation

	q, args := queries.BuildAdvisorTableStats(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: table stats query failed")
		return recs
	}
	defer rows.Close()

	for rows.Next() {
		var schema, table string
		var engine sql.NullString
		var tableRows, dataLen, indexLen, dataFree sql.NullInt64
		var hasPK int
		if err := rows.Scan(&schema, &table, &engine, &tableRows, &dataLen, &indexLen, &dataFree, &hasPK); err != nil {
			a.log.Debug().Err(err).Msg("analyzer: table stats scan failed")
			continue
		}
		obj := schema + "." + table

		if dataFree.Int64 > advFragMinBytes && dataLen.Int64 > 0 &&
			float64(dataFree.Int64)/float64(dataLen.Int64) > advFragRatio {
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityWarning,
				Category:        "fragmentation",
				Object:          obj,
				Message:         fmt.Sprintf("%s of free space (%.0f%% of data) — table is fragmented", fmtMB(dataFree.Int64), 100*float64(dataFree.Int64)/float64(dataLen.Int64)),
				SuggestedAction: fmt.Sprintf("Run OPTIMIZE TABLE `%s`.`%s` during a maintenance window to reclaim space", schema, table),
			})
		}

		if hasPK == 0 {
			isLarge := dataLen.Int64+indexLen.Int64 > advLargeBytes || tableRows.Int64 > advLargeRows
			sev := domain.SeverityWarning
			if isLarge {
				sev = domain.SeverityCritical
			}
			recs = append(recs, domain.Recommendation{
				Severity:        sev,
				Category:        "missing_primary_key",
				Object:          obj,
				Message:         "Table has no PRIMARY KEY — hurts InnoDB clustering, replication and query performance",
				SuggestedAction: fmt.Sprintf("Add a PRIMARY KEY to `%s`.`%s` (a surrogate AUTO_INCREMENT column if no natural key fits)", schema, table),
			})
		}
	}
	if err := rows.Err(); err != nil {
		a.log.Debug().Err(err).Msg("analyzer: table stats iteration failed")
	}
	return recs
}

type indexTrend struct {
	readDelta int64
	spanDays  float64
	samples   int
}

func (a *Analyzer) indexReadDeltas(ctx context.Context, clusterName, hostname, dbFilter string) map[string]indexTrend {
	out := map[string]indexTrend{}
	key := snapshotCacheKey(clusterName, hostname, dbFilter)
	snaps, ok := a.indexUsageCache.Get(key)
	if !ok {
		since := time.Now().AddDate(0, 0, -advGrowthDays)
		var err error
		snaps, err = a.store.ListIndexUsageSnapshots(ctx, clusterName, hostname, dbFilter, "", since)
		if err != nil {
			return out
		}
		a.indexUsageCache.Set(key, snaps)
	}
	if len(snaps) == 0 {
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

func (a *Analyzer) analyzeIndexes(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname, dbFilter string, uptimeSecs int64) []domain.Recommendation {
	var recs []domain.Recommendation

	q, args := queries.BuildIndexUsage(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: index usage query failed")
		return recs
	}
	defer rows.Close()

	deltas := a.indexReadDeltas(ctx, clusterName, hostname, dbFilter)
	lowUptime := uptimeSecs > 0 && uptimeSecs < advUptimeGuardSecs

	for rows.Next() {
		var schema, table, index string
		var fetch, insert, update, del, countStar, dataLen, indexLen sql.NullInt64
		if err := rows.Scan(&schema, &table, &index, &fetch, &insert, &update, &del, &countStar, &dataLen, &indexLen); err != nil {
			a.log.Debug().Err(err).Msg("analyzer: index usage scan failed")
			continue
		}
		if dataLen.Int64+indexLen.Int64 < advIndexMinTableSize {
			continue
		}
		writes := insert.Int64 + update.Int64 + del.Int64
		obj := schema + "." + table

		key := schema + "." + table + "." + index
		trend, hasTrend := deltas[key]
		confirmedNoReads := hasTrend && trend.readDelta == 0 && trend.spanDays >= advTrendMinDays && trend.samples >= 2

		switch {
		case countStar.Int64 == 0:
			sev := domain.SeverityWarning
			note := ""
			if lowUptime && !confirmedNoReads {
				sev = domain.SeverityInfo
				note = " (server uptime < 7d — stats may be incomplete)"
			} else if confirmedNoReads {
				note = fmt.Sprintf(" (no reads observed over %.0f days of history)", trend.spanDays)
			}
			recs = append(recs, domain.Recommendation{
				Severity:        sev,
				Category:        "unused_index",
				Object:          obj,
				Message:         fmt.Sprintf("Index `%s` shows no usage%s", index, note),
				SuggestedAction: fmt.Sprintf("Verify on the application, then DROP INDEX `%s` ON `%s`.`%s` to cut write overhead and storage", index, schema, table),
			})
		case fetch.Int64 == 0 && writes > 0:
			sev := domain.SeverityWarning
			note := ""
			if lowUptime && !confirmedNoReads {
				sev = domain.SeverityInfo
				note = " (server uptime < 7d — stats may be incomplete)"
			} else if confirmedNoReads {
				note = fmt.Sprintf(" (no reads over %.0f days, %d writes maintained it)", trend.spanDays, writes)
			}
			recs = append(recs, domain.Recommendation{
				Severity:        sev,
				Category:        "write_only_index",
				Object:          obj,
				Message:         fmt.Sprintf("Index `%s` is written (%d ops) but never read%s", index, writes, note),
				SuggestedAction: fmt.Sprintf("Consider DROP INDEX `%s` ON `%s`.`%s` — it only adds write cost", index, schema, table),
			})
		}
	}
	if err := rows.Err(); err != nil {
		a.log.Debug().Err(err).Msg("analyzer: index usage iteration failed")
	}
	return recs
}

func (a *Analyzer) analyzeRedundantIndexes(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []domain.Recommendation {
	rows, err := client.QueryContext(ctx, queries.SelectRedundantIndexes)
	if err != nil {
		return a.analyzeRedundantIndexesPrefix(ctx, client, dbFilter)
	}
	defer rows.Close()

	var recs []domain.Recommendation
	for rows.Next() {
		var schema, table, redName, redCols, domName, domCols, dropSQL string
		if err := rows.Scan(&schema, &table, &redName, &redCols, &domName, &domCols, &dropSQL); err != nil {
			continue
		}
		if dbFilter != "" && schema != dbFilter {
			continue
		}
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityInfo,
			Category:        "redundant_index",
			Object:          schema + "." + table,
			Message:         fmt.Sprintf("Index `%s` (%s) is redundant — covered by `%s` (%s)", redName, redCols, domName, domCols),
			SuggestedAction: dropSQL,
		})
	}
	if err := rows.Err(); err != nil {
		a.log.Debug().Err(err).Msg("analyzer: redundant index iteration failed")
	}
	return recs
}

func (a *Analyzer) analyzeRedundantIndexesPrefix(ctx context.Context, client *mysqlclient.NodeClient, dbFilter string) []domain.Recommendation {
	var recs []domain.Recommendation

	q, args := queries.BuildAdvisorIndexColumns(dbFilter)
	rows, err := client.QueryContext(ctx, q, args...)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: index columns query failed")
		return recs
	}
	defer rows.Close()

	type tableIdx struct {
		schema, table string
		cols          map[string][]string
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
		a.log.Debug().Err(err).Msg("analyzer: index columns iteration failed")
		return recs
	}

	for _, t := range tables {
		names := make([]string, 0, len(t.cols))
		for n := range t.cols {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, aIdx := range names {
			if aIdx == "PRIMARY" {
				continue
			}
			for _, bIdx := range names {
				if aIdx == bIdx {
					continue
				}
				if isPrefix(t.cols[aIdx], t.cols[bIdx]) {
					recs = append(recs, domain.Recommendation{
						Severity:        domain.SeverityInfo,
						Category:        "redundant_index",
						Object:          t.schema + "." + t.table,
						Message:         fmt.Sprintf("Index `%s` (%v) is a prefix of `%s` (%v) and is likely redundant", aIdx, t.cols[aIdx], bIdx, t.cols[bIdx]),
						SuggestedAction: fmt.Sprintf("Consider DROP INDEX `%s` ON `%s`.`%s` to reduce write overhead", aIdx, t.schema, t.table),
					})
					break
				}
			}
		}
	}
	return recs
}

func (a *Analyzer) analyzeGrowth(ctx context.Context, clusterName, hostname, db string) []domain.Recommendation {
	var recs []domain.Recommendation

	key := snapshotCacheKey(clusterName, hostname, db)
	snaps, ok := a.tableStatCache.Get(key)
	if !ok {
		since := time.Now().AddDate(0, 0, -advGrowthDays)
		var err error
		snaps, err = a.store.ListTableStatSnapshots(ctx, clusterName, hostname, db, "", since)
		if err != nil {
			return recs
		}
		a.tableStatCache.Set(key, snaps)
	}
	if len(snaps) == 0 {
		return recs
	}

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
			continue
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
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityInfo,
			Category:        "growth",
			Object:          obj,
			Message:         fmt.Sprintf("Grew %s (%.0f%%) over %.0f days (~%s)", fmtMB(delta), 100*float64(delta)/float64(oldSize), days, perDay),
			SuggestedAction: "Review retention/archiving and capacity planning for this table",
		})
	}
	return recs
}

func (a *Analyzer) analyzeMissingIndexes(snaps []*store.SlowQuerySnapshot) []domain.Recommendation {
	var recs []domain.Recommendation

	if len(snaps) == 0 {
		return recs
	}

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
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityWarning,
			Category:        "missing_index",
			Object:          derefStr(s.SchemaName),
			Message:         fmt.Sprintf("%s: %s", msg, sample),
			SuggestedAction: "Run EXPLAIN on this query and add an index covering the filtered/joined columns",
		})
		emitted++
	}
	return recs
}

func (a *Analyzer) analyzeSlowQueries(snaps []*store.SlowQuerySnapshot) []domain.Recommendation {
	var recs []domain.Recommendation

	if len(snaps) == 0 {
		return recs
	}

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
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityWarning,
			Category:        "slow_query",
			Object:          derefStr(s.SchemaName),
			Message:         fmt.Sprintf("avg %.1f ms over %d execs: %s", derefFloat(s.AvgLatencyMs), derefInt(s.ExecCount), sample),
			SuggestedAction: "Run EXPLAIN on this query and add indexes or rewrite to reduce rows examined",
		})
	}
	return recs
}

func (a *Analyzer) analyzeSecurity(ctx context.Context, client *mysqlclient.NodeClient) []domain.Recommendation {
	var recs []domain.Recommendation

	rows, err := client.QueryContext(ctx, queries.SelectUserAccounts)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: user accounts query failed")
		return recs
	}
	defer rows.Close()

	for rows.Next() {
		var user, host string
		var plugin, authStr sql.NullString
		if err := rows.Scan(&user, &host, &plugin, &authStr); err != nil {
			a.log.Debug().Err(err).Msg("analyzer: user accounts scan failed")
			continue
		}
		if strings.HasPrefix(user, "mysql.") {
			continue
		}
		acct := fmt.Sprintf("'%s'@'%s'", user, host)

		if strings.TrimSpace(authStr.String) == "" && isPasswordPlugin(plugin.String) {
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityCritical,
				Category:        "security_account",
				Object:          acct,
				Message:         "Account has no password set — anyone who can reach MySQL can authenticate as this user",
				SuggestedAction: fmt.Sprintf("Set a strong password: ALTER USER %s IDENTIFIED BY '<strong-password>'; (or DROP USER if unused)", acct),
			})
		}

		if host == "%" {
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityWarning,
				Category:        "security_account",
				Object:          acct,
				Message:         "Account may connect from any host ('%') — widens the attack surface",
				SuggestedAction: fmt.Sprintf("Restrict the host to known networks, e.g. RENAME USER %s TO '%s'@'10.0.0.%%';", acct, user),
			})
		}
	}
	if err := rows.Err(); err != nil {
		a.log.Debug().Err(err).Msg("analyzer: user accounts iteration failed")
	}
	return recs
}

func isPasswordPlugin(plugin string) bool {
	switch plugin {
	case "", "mysql_native_password", "caching_sha2_password", "sha256_password", "mysql_old_password":
		return true
	default:
		return false
	}
}

func (a *Analyzer) analyzeInnoDBLog(ctx context.Context, client *mysqlclient.NodeClient, uptimeSecs int64) []domain.Recommendation {
	var recs []domain.Recommendation

	if uptimeSecs < 3600 {
		return recs
	}
	vars := a.readVarMap(ctx, client, queries.SelectInnoDBLogVariables)
	logWritten, ok := a.readStatusFloat(ctx, client, queries.SelectInnoDBLogWritten)
	if !ok || logWritten <= 0 {
		return recs
	}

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
		recs = append(recs, domain.Recommendation{
			Severity: domain.SeverityWarning,
			Category: "innodb_log",
			Object:   "innodb redo log",
			Message: fmt.Sprintf("Redo log capacity is %s but InnoDB writes ~%s/hour — the log can't hold an hour of writes, forcing frequent checkpoints",
				fmtMB(int64(capacity)), fmtMB(int64(perHour))),
			SuggestedAction: "Increase innodb_redo_log_capacity (MySQL 8.0.30+) or innodb_log_file_size so total redo ≳ one hour of writes",
		})
	}
	return recs
}

func (a *Analyzer) analyzeLocks(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname string) []domain.Recommendation {
	at := time.Now()

	snap := &store.LockSnapshot{
		ClusterName:  clusterName,
		NodeHostname: hostname,
		CapturedAt:   at,
	}
	liveWaits, liveErr := a.fetchLiveLockWaits(ctx, client)
	if liveErr != nil {
		a.log.Warn().Err(liveErr).Str("node", hostname).Msg("analyzer: lock wait query failed")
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
	if err := a.store.InsertLockSnapshot(ctx, snap); err != nil {
		a.log.Warn().Err(err).Str("node", hostname).Msg("analyzer: could not persist lock snapshot")
	}

	snaps, _ := a.store.RecentLockSnapshots(ctx, clusterName, hostname, at.Add(-24*time.Hour))
	currentWaits := snap.LockWaits
	recs := applyLockAnalysis(hostname, snaps, currentWaits)

	if liveErr != nil {
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityInfo,
			Category:        "lock_wait",
			Object:          hostname,
			Message:         "Lock wait detail unavailable: " + liveErr.Error(),
			SuggestedAction: "Grant PROCESS privilege to the management user: GRANT PROCESS ON *.* TO '<mgmt_user>'@'%';",
		})
	}
	return recs
}

func applyLockAnalysis(hostname string, snaps []*store.LockSnapshot, liveWaits []store.LockWait) []domain.Recommendation {
	var recs []domain.Recommendation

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
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityCritical,
				Category:        "lock_deadlock",
				Object:          hostname,
				Message:         fmt.Sprintf("Deadlock storm: %.1f deadlocks/hour over the last 24h", deadlocksPerHour),
				SuggestedAction: "Review transactions for inconsistent lock ordering; ensure short transactions acquire locks in the same order",
			})
		} else if deadlocksPerHour > 1 {
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityWarning,
				Category:        "lock_deadlock",
				Object:          hostname,
				Message:         fmt.Sprintf("Frequent deadlocks: %.1f/hour over the last 24h", deadlocksPerHour),
				SuggestedAction: "Check application transaction logic for lock order inconsistencies; add retry logic for deadlock errors (ER_LOCK_DEADLOCK 1213)",
			})
		}

		contentionPct := float64(samplesWithBlockers) / float64(len(snaps)) * 100
		if contentionPct > 20 {
			recs = append(recs, domain.Recommendation{
				Severity:        domain.SeverityWarning,
				Category:        "lock_wait",
				Object:          hostname,
				Message:         fmt.Sprintf("Chronic lock contention: %.0f%% of samples in the last 24h had blocked transactions", contentionPct),
				SuggestedAction: "Investigate long-running transactions; reduce transaction scope; consider optimistic locking",
			})
		}
	}

	seen := make(map[int64]bool)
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

		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityCritical,
			Category:        "lock_wait",
			Object:          table,
			Message:         msg,
			SuggestedAction: fmt.Sprintf("KILL %d;  /* holding lock on %s — query: %s */", w.BlockerPID, table, blocker),
		})
	}

	return recs
}

func (a *Analyzer) fetchLiveLockWaits(ctx context.Context, client *mysqlclient.NodeClient) ([]store.LockWait, error) {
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

func (a *Analyzer) readVarMap(ctx context.Context, client *mysqlclient.NodeClient, query string) map[string]float64 {
	out := map[string]float64{}
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: variable query failed")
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

func (a *Analyzer) readStatusFloat(ctx context.Context, client *mysqlclient.NodeClient, query string) (float64, bool) {
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: status query failed")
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

// analyzeWorkload classifies the node's read/write mix from the QAN digest deltas
// stored over the last 24h. This replaces the old approach of summing
// table_io_waits_summary_by_table COUNT_READ/COUNT_WRITE, which were cumulative
// since server start (lifetime totals in the trillions) and counted row-I/O — the
// read phase of every UPDATE inflated "reads" so write% rounded to ~0, producing a
// false "100% reads" verdict. Here the unit is the executed statement over a real
// window, classified by its leading keyword, so the split reflects actual traffic.
func (a *Analyzer) analyzeWorkload(ctx context.Context, clusterName, hostname string) []domain.Recommendation {
	until := time.Now()
	since := until.Add(-24 * time.Hour)
	digs, err := a.store.SumQueryDigestMetrics(ctx, clusterName, hostname, since, until)
	if err != nil {
		a.log.Debug().Err(err).Msg("analyzer: workload digest query failed")
		return nil
	}

	// reads/writes fields hold the per-digest statement count so topTablesBy can
	// rank the hottest of each kind. Each digest contributes to exactly one side.
	var tables []workloadTable
	var totalRead, totalWrite int64
	for _, d := range digs {
		switch classifyStatement(d.QuerySample) {
		case stmtRead:
			totalRead += d.QueryCount
			tables = append(tables, workloadTable{name: workloadDigestLabel(d), reads: d.QueryCount})
		case stmtWrite:
			totalWrite += d.QueryCount
			tables = append(tables, workloadTable{name: workloadDigestLabel(d), writes: d.QueryCount})
		}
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

	msg := fmt.Sprintf("Workload is %s (%.1f%% reads / %.1f%% writes over the last 24h).", profile, readPct, writePct)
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

	return []domain.Recommendation{{
		Severity:        domain.SeverityInfo,
		Category:        "workload",
		Object:          "(cluster workload)",
		Message:         msg,
		SuggestedAction: action,
	}}
}

// ── PMM enrichment ─────────────────────────────────────────────────────────────

func (a *Analyzer) pmmHostMetrics(ctx context.Context, client *pmm.Client, node *store.Node) *domain.HostMetrics {
	sel := pmmNodeSelector(node.Hostname, node.Host)
	if sel == "" {
		return nil
	}

	metrics := &domain.HostMetrics{Source: "pmm"}
	any := false
	query := func(promQL string) *float64 {
		v, err := client.QueryInstant(ctx, promQL)
		if err != nil {
			if !pmm.IsNoData(err) {
				a.log.Debug().Err(err).Msg("analyzer: pmm query failed")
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

func pmmClusterSelector(c *store.Cluster) string {
	var hosts []string
	for _, n := range c.Nodes {
		hosts = append(hosts, n.Hostname, n.Host)
	}
	return pmmNodeSelector(hosts...)
}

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

func (a *Analyzer) analyzePMMMetrics(ctx context.Context, client *pmm.Client, c *store.Cluster, lookbackDays int) ([]domain.Recommendation, bool) {
	var recs []domain.Recommendation
	sawData := false

	sel := pmmClusterSelector(c)
	if sel == "" {
		return recs, sawData
	}
	win := fmt.Sprintf("%dd", lookbackDays)
	obj := c.Name

	q := func(promQL string) (float64, bool) {
		v, err := client.QueryInstant(ctx, promQL)
		if err != nil {
			if !pmm.IsNoData(err) {
				a.log.Debug().Err(err).Str("cluster", c.Name).Msg("analyzer: pmm analyzer query failed")
			}
			return 0, false
		}
		sawData = true
		return v, true
	}

	if v, ok := q(fmt.Sprintf(
		`1 - (sum(increase(mysql_global_status_innodb_buffer_pool_reads{%s}[%s])) / `+
			`clamp_min(sum(increase(mysql_global_status_innodb_buffer_pool_read_requests{%s}[%s])), 1))`,
		sel, win, sel, win)); ok && v < 0.99 && v >= 0 {
		sev := domain.SeverityWarning
		if v < 0.95 {
			sev = domain.SeverityCritical
		}
		recs = append(recs, domain.Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("InnoDB buffer pool hit ratio averaged %.2f%% over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Increase innodb_buffer_pool_size (aim for >99% hit ratio) or reduce the working set",
		})
	}

	if v, ok := q(fmt.Sprintf(`max(max_over_time(mysql_global_status_threads_running{%s}[%s]))`, sel, win)); ok && v >= 40 {
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityWarning,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Peaked at %.0f concurrently running threads over the last %d days (PMM)", v, lookbackDays),
			SuggestedAction: "Investigate slow/blocking queries during peaks; consider connection pooling",
		})
	}

	if v, ok := q(fmt.Sprintf(
		`max(max_over_time(mysql_global_status_threads_connected{%s}[%s])) / `+
			`clamp_min(max(max_over_time(mysql_global_variables_max_connections{%s}[%s])), 1)`,
		sel, win, sel, win)); ok && v >= 0.80 {
		sev := domain.SeverityWarning
		if v >= 0.95 {
			sev = domain.SeverityCritical
		}
		recs = append(recs, domain.Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Connections reached %.0f%% of max_connections over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Add a connection pooler (ProxySQL) or raise max_connections after confirming memory headroom",
		})
	}

	if v, ok := q(fmt.Sprintf(
		`max(1 - avg by (node_name) (avg_over_time(rate(node_cpu_seconds_total{mode="idle",%s}[5m])[%s:10m])))`,
		sel, win)); ok && v >= 0.80 && v <= 1 {
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityWarning,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Host CPU averaged %.0f%% busy over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Profile top queries by CPU and review capacity; sustained high CPU caps throughput",
		})
	}

	if v, ok := q(fmt.Sprintf(
		`min(min_over_time((node_filesystem_avail_bytes{%s,fstype!~"tmpfs|overlay|squashfs"} / `+
			`clamp_min(node_filesystem_size_bytes{%s,fstype!~"tmpfs|overlay|squashfs"}, 1))[%s:1h]))`,
		sel, sel, win)); ok && v < 0.20 && v >= 0 {
		sev := domain.SeverityWarning
		if v < 0.10 {
			sev = domain.SeverityCritical
		}
		recs = append(recs, domain.Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Data filesystem dropped to %.0f%% free over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Reclaim space or grow the volume before it fills",
		})
	}

	if v, ok := q(fmt.Sprintf(
		`max(max_over_time((1 - node_memory_MemAvailable_bytes{%s} / `+
			`clamp_min(node_memory_MemTotal_bytes{%s}, 1))[%s:10m]))`,
		sel, sel, win)); ok && v >= 0.90 && v <= 1 {
		sev := domain.SeverityWarning
		if v >= 0.95 {
			sev = domain.SeverityCritical
		}
		recs = append(recs, domain.Recommendation{
			Severity:        sev,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Host memory peaked at %.0f%% used over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Cap innodb_buffer_pool_size and per-connection buffers to leave headroom, or add RAM",
		})
	}

	if v, ok := q(fmt.Sprintf(
		`max(max_over_time(rate(node_disk_io_time_seconds_total{%s}[5m])[%s:10m]))`,
		sel, win)); ok && v >= 0.90 && v <= 1 {
		recs = append(recs, domain.Recommendation{
			Severity:        domain.SeverityWarning,
			Category:        "pmm_resource",
			Object:          obj,
			Message:         fmt.Sprintf("Disk was I/O-saturated (%.0f%% busy at peak) over the last %d days (PMM)", v*100, lookbackDays),
			SuggestedAction: "Reduce I/O (better indexing, larger buffer pool) or move to faster storage",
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

func sortRecommendations(recs []domain.Recommendation) {
	rank := map[string]int{domain.SeverityCritical: 0, domain.SeverityWarning: 1, domain.SeverityInfo: 2}
	sort.SliceStable(recs, func(i, j int) bool {
		if rank[recs[i].Severity] != rank[recs[j].Severity] {
			return rank[recs[i].Severity] < rank[recs[j].Severity]
		}
		return recs[i].Category < recs[j].Category
	})
}

type workloadTable struct {
	name          string
	reads, writes int64
}

type stmtKind int

const (
	stmtOther stmtKind = iota
	stmtRead
	stmtWrite
)

// classifyStatement maps a query sample to read / write / other by its leading
// keyword. Leading block comments (e.g. "/* ApplicationName=... */ SELECT ...")
// and whitespace are skipped first. TCL/SET is already excluded upstream, so it
// is not handled here.
func classifyStatement(sample string) stmtKind {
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
	case "SELECT", "WITH", "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "TABLE", "VALUES":
		return stmtRead
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE", "LOAD":
		return stmtWrite
	default:
		return stmtOther
	}
}

// workloadDigestLabel builds a concise "schema: sample" label for a hottest-list
// entry from a stored digest summary.
func workloadDigestLabel(d *store.QueryDigestSummary) string {
	label := truncate(strings.Join(strings.Fields(d.QuerySample), " "), 60)
	if label == "" {
		label = d.Digest
	}
	if d.SchemaName != "" {
		return d.SchemaName + ": " + label
	}
	return label
}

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
