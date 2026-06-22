package scheduler

import (
	"context"
	"database/sql"
	"sync"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// queryAnalyticsProbe collects all query digest metrics from
// performance_schema and stores per-cycle deltas in query_digest_metrics and
// query_user_metrics. It is the backend data source for the Query Analytics
// tab inside the Advisor component.
//
// Delta approach: perf_schema counters are cumulative. The probe records the
// current values, computes the increment since the previous call, and stores
// only that increment as a bucket row. This lets the API aggregate any time
// range with a plain SUM — no per-query delta math required.
//
// No-baseline rule: perf_schema counters are cumulative since the MySQL server
// started (potentially months of queries). Whenever a digest/user key has NO
// previous snapshot — the probe just (re)started, OR the key transiently left the
// snapshot and reappeared (e.g. proxysql multiplexing churns by_user rows, or a
// digest is evicted and re-seen) — its full current value is that lifetime
// cumulative counter, NOT a single interval. Emitting it injects a multi-billion-row
// spike that dwarfs every real delta (observed in prod: one bucket = 431M, the full
// statement/com/Execute counter). So any no-prev key ONLY seeds the baseline and
// emits nothing; one lost interval of a genuinely-new key is negligible, and QAN
// one-shot DDL is already covered by Recommendations' cumulative snapshots. See
// buildDigestRows.
type queryAnalyticsProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger

	mu       sync.Mutex
	prev     map[string]map[string]digestPrev // nodeKey → digest → prev snapshot
	prevUser map[string]map[string]userPrev   // nodeKey → userName → prev snapshot
	prevAt   map[string]time.Time             // nodeKey → wall-clock of previous digest observation
}

// effectivePeriodSec returns the true elapsed seconds between the previous digest
// observation for a node and now, so each bucket records the window it actually
// covers. perf_schema counters accumulate in real time; if a collection cycle runs
// late (scheduler busy, slow node) the delta spans more than the nominal interval,
// and labelling it with the static interval would over-report any delta/period rate.
// Falls back to the configured interval when there is no prior observation (cold
// start) or the measured gap is non-positive (clock skew).
func effectivePeriodSec(prevAt time.Time, hasPrev bool, now time.Time, fallbackSec int) int {
	if fallbackSec <= 0 {
		fallbackSec = 300
	}
	if !hasPrev {
		return fallbackSec
	}
	if el := now.Sub(prevAt).Seconds(); el > 0 {
		return int(el + 0.5) // round to nearest second
	}
	return fallbackSec
}

// overflowDigestKey is the synthetic digest/schema label for the
// performance_schema DIGEST=NULL overflow row (see collectDigests).
const overflowDigestKey = "(overflow)"

type digestPrev struct {
	queryCount   int64
	queryTimeMs  float64
	lockTimeMs   float64
	rowsSent     int64
	rowsExamined int64
	rowsAffected int64
	noIndexUsed  int64
}

type userPrev struct {
	queryCount   int64
	queryTimeMs  float64
	lockTimeMs   float64
	rowsSent     int64
	rowsExamined int64
	rowsAffected int64
}

// digestCurrent is one row of the current perf_schema digest snapshot.
type digestCurrent struct {
	digest       string
	schemaName   *string
	querySample  *string
	queryCount   int64
	queryTimeMs  float64
	queryTimeAvg float64
	queryTimeMax float64
	lockTimeMs   float64
	rowsSent     int64
	rowsExamined int64
	rowsAffected int64
	noIndexUsed  int64
}

// userCurrent is one row of the current perf_schema per-user snapshot.
type userCurrent struct {
	queryCount   int64
	queryTimeMs  float64
	lockTimeMs   float64
	rowsSent     int64
	rowsExamined int64
	rowsAffected int64
}

// rowMeta carries the per-cycle constants shared by every emitted bucket.
type rowMeta struct {
	clusterName string
	hostname    string
	now         time.Time
	periodSec   int
}

// buildDigestRows turns a current snapshot plus the previous snapshot into delta
// bucket rows and the next previous snapshot. It is the pure core of
// collectDigests, isolated so the no-baseline / reset / zero behaviours are
// unit-testable without a live MySQL connection.
//
// Rules:
//   - no prev: seed the baseline and emit nothing. The full current value is the
//     perf_schema lifetime-cumulative counter (since server start), not a single
//     interval — emitting it injects a multi-billion-row spike. This applies to BOTH
//     a cold (re)start AND a key that reappears mid-run after transiently leaving
//     the snapshot (proxysql multiplexing, digest eviction). The one lost interval
//     is negligible; the dump it prevents is not.
//   - negative delta (perf_schema reset on MySQL restart): emit the full current
//     value — right after a reset the counter is near zero, so it is at most one
//     interval of post-reset accumulation (bounded, unlike a no-prev counter).
//   - zero delta: refresh baseline, emit nothing.
func buildDigestRows(prevMap map[string]digestPrev, current map[string]digestCurrent, meta rowMeta) ([]*store.QueryDigestMetric, map[string]digestPrev) {
	newPrev := make(map[string]digestPrev, len(current))
	var out []*store.QueryDigestMetric

	for digest, cur := range current {
		snap := digestPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
			noIndexUsed: cur.noIndexUsed,
		}
		newPrev[digest] = snap

		prev, ok := prevMap[digest]
		if !ok {
			// No baseline: seed only, emit nothing (full current is lifetime-cumulative).
			continue
		}

		dCount := cur.queryCount - prev.queryCount
		dTime := cur.queryTimeMs - prev.queryTimeMs
		dLock := cur.lockTimeMs - prev.lockTimeMs
		dSent := cur.rowsSent - prev.rowsSent
		dExam := cur.rowsExamined - prev.rowsExamined
		dAff := cur.rowsAffected - prev.rowsAffected
		dNoIdx := cur.noIndexUsed - prev.noIndexUsed

		// Negative delta = perf_schema reset (MySQL restart). Fall back to the full
		// current value — near zero right after a reset, so bounded to one interval.
		if dCount < 0 || dTime < 0 {
			dCount = cur.queryCount
			dTime = cur.queryTimeMs
			dLock = cur.lockTimeMs
			dSent = cur.rowsSent
			dExam = cur.rowsExamined
			dAff = cur.rowsAffected
			dNoIdx = cur.noIndexUsed
		}

		if dCount == 0 {
			continue
		}

		out = append(out, &store.QueryDigestMetric{
			ClusterName:  meta.clusterName,
			NodeHostname: meta.hostname,
			CollectedAt:  meta.now,
			PeriodSec:    meta.periodSec,
			Digest:       digest,
			SchemaName:   cur.schemaName,
			QuerySample:  cur.querySample,
			QueryTimeAvg: cur.queryTimeAvg,
			QueryTimeMax: cur.queryTimeMax,
			QueryCount:   dCount,
			QueryTimeMs:  dTime,
			LockTimeMs:   dLock,
			RowsSent:     dSent,
			RowsExamined: dExam,
			RowsAffected: dAff,
			NoIndexUsed:  dNoIdx,
		})
	}

	return out, newPrev
}

// buildUserRows is the per-user analogue of buildDigestRows. Same no-baseline /
// reset / zero rules apply (see buildDigestRows for the rationale). The no-prev
// dump was the dominant user-tab inflation: statement/com/Execute is cumulative
// since server start, and proxysql multiplexing churns by_user rows in and out,
// so a reappearing user with no prev would emit its whole lifetime counter.
func buildUserRows(prevMap map[string]userPrev, current map[string]userCurrent, meta rowMeta) ([]*store.QueryUserMetric, map[string]userPrev) {
	newPrev := make(map[string]userPrev, len(current))
	var out []*store.QueryUserMetric

	for userName, cur := range current {
		snap := userPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
		}
		newPrev[userName] = snap

		prev, ok := prevMap[userName]
		if !ok {
			// No baseline: seed only, emit nothing (full current is lifetime-cumulative).
			continue
		}

		dCount := cur.queryCount - prev.queryCount
		dTime := cur.queryTimeMs - prev.queryTimeMs
		dLock := cur.lockTimeMs - prev.lockTimeMs
		dSent := cur.rowsSent - prev.rowsSent
		dExam := cur.rowsExamined - prev.rowsExamined
		dAff := cur.rowsAffected - prev.rowsAffected

		// Negative delta = perf_schema reset (MySQL restart). Bounded to one interval.
		if dCount < 0 || dTime < 0 {
			dCount = cur.queryCount
			dTime = cur.queryTimeMs
			dLock = cur.lockTimeMs
			dSent = cur.rowsSent
			dExam = cur.rowsExamined
			dAff = cur.rowsAffected
		}

		if dCount == 0 {
			continue
		}

		out = append(out, &store.QueryUserMetric{
			ClusterName:  meta.clusterName,
			NodeHostname: meta.hostname,
			CollectedAt:  meta.now,
			UserName:     userName,
			QueryCount:   dCount,
			QueryTimeMs:  dTime,
			LockTimeMs:   dLock,
			RowsSent:     dSent,
			RowsExamined: dExam,
			RowsAffected: dAff,
		})
	}

	return out, newPrev
}

// NewQueryAnalyticsProbe returns the QAN background collection probe.
func NewQueryAnalyticsProbe(repo store.ClusterRepo, interval time.Duration, log *logger.Logger) NodeCollector {
	return &queryAnalyticsProbe{
		repo:     repo,
		interval: interval,
		log:      log,
		prev:     make(map[string]map[string]digestPrev),
		prevUser: make(map[string]map[string]userPrev),
		prevAt:   make(map[string]time.Time),
	}
}

func (p *queryAnalyticsProbe) Key() string         { return "query_analytics" }
func (p *queryAnalyticsProbe) DisplayName() string { return "Query analytics (QAN)" }
func (p *queryAnalyticsProbe) Description() string {
	return "Collects all query digest metrics from performance_schema as delta buckets for the Query Analytics advisor tab"
}
func (p *queryAnalyticsProbe) Type() string                   { return TypeCollection }
func (p *queryAnalyticsProbe) DefaultInterval() time.Duration { return p.interval }
func (p *queryAnalyticsProbe) Cred() CredKind                 { return CredManagement }

func (p *queryAnalyticsProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}

	now := time.Now()
	nodeKey := clusterName + "\x00" + node.Hostname

	digestRows, err := p.collectDigests(ctx, client, clusterName, node.Hostname, nodeKey, now)
	if err != nil {
		p.log.Warn().Err(err).Str("node", node.Hostname).Msg("query_analytics: digest collection failed")
	} else if len(digestRows) > 0 {
		if err := p.repo.InsertQueryDigestMetrics(ctx, digestRows); err != nil {
			p.log.Warn().Err(err).Str("node", node.Hostname).Msg("query_analytics: digest insert failed")
		} else {
			run.AddRows(int64(len(digestRows)))
		}
	}

	userRows, err := p.collectUsers(ctx, client, clusterName, node.Hostname, nodeKey, now)
	if err != nil {
		p.log.Warn().Err(err).Str("node", node.Hostname).Msg("query_analytics: user collection failed")
	} else if len(userRows) > 0 {
		if err := p.repo.InsertQueryUserMetrics(ctx, userRows); err != nil {
			p.log.Warn().Err(err).Str("node", node.Hostname).Msg("query_analytics: user insert failed")
		} else {
			run.AddRows(int64(len(userRows)))
		}
	}

	return nil
}

func (p *queryAnalyticsProbe) collectDigests(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname, nodeKey string, now time.Time) ([]*store.QueryDigestMetric, error) {
	rows, err := client.QueryContext(ctx, queries.SelectQueryDigests)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	current := make(map[string]digestCurrent)
	for rows.Next() {
		var digest, schema, sample sql.NullString
		var count, rowsSent, rowsExam, rowsAff, noIdx sql.NullInt64
		var qtMs, qtAvg, qtMax, ltMs sql.NullFloat64

		if err := rows.Scan(&digest, &schema, &sample, &count,
			&qtMs, &qtAvg, &qtMax, &ltMs,
			&rowsSent, &rowsExam, &rowsAff, &noIdx); err != nil {
			continue
		}
		digestKey := digest.String
		if !digest.Valid || digestKey == "" {
			// DIGEST=NULL is the overflow row: once performance_schema_digests_size
			// is exceeded, every further distinct statement is summed here. Keep it
			// under a synthetic key instead of dropping it, or the db/query tabs
			// undercount the real workload by orders of magnitude.
			digestKey = overflowDigestKey
			if !schema.Valid || schema.String == "" {
				schema = sql.NullString{String: overflowDigestKey, Valid: true}
			}
			if !sample.Valid || sample.String == "" {
				sample = sql.NullString{String: "(performance_schema digest table full — raise performance_schema_digests_size)", Valid: true}
			}
		}
		var schPtr, samplePtr *string
		if schema.Valid && schema.String != "" {
			schPtr = &schema.String
		}
		if sample.Valid && sample.String != "" {
			samplePtr = &sample.String
		}
		current[digestKey] = digestCurrent{
			digest:       digestKey,
			schemaName:   schPtr,
			querySample:  samplePtr,
			queryCount:   count.Int64,
			queryTimeMs:  qtMs.Float64,
			queryTimeAvg: qtAvg.Float64,
			queryTimeMax: qtMax.Float64,
			lockTimeMs:   ltMs.Float64,
			rowsSent:     rowsSent.Int64,
			rowsExamined: rowsExam.Int64,
			rowsAffected: rowsAff.Int64,
			noIndexUsed:  noIdx.Int64,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	p.mu.Lock()
	prevMap, initialized := p.prev[nodeKey]
	prevAt, hasPrevAt := p.prevAt[nodeKey]
	// Bucket width = real elapsed since the last digest observation (honest under
	// scheduler cadence drift), not the static interval. See effectivePeriodSec.
	periodSec := effectivePeriodSec(prevAt, hasPrevAt && initialized, now, int(p.interval.Seconds()))
	meta := rowMeta{clusterName: clusterName, hostname: hostname, now: now, periodSec: periodSec}
	out, newPrev := buildDigestRows(prevMap, current, meta)
	p.prev[nodeKey] = newPrev
	p.prevAt[nodeKey] = now
	p.mu.Unlock()

	return out, nil
}

func (p *queryAnalyticsProbe) collectUsers(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname, nodeKey string, now time.Time) ([]*store.QueryUserMetric, error) {
	rows, err := client.QueryContext(ctx, queries.SelectUserMetrics)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	current := make(map[string]userCurrent)
	for rows.Next() {
		var user sql.NullString
		var count, rowsSent, rowsExam, rowsAff sql.NullInt64
		var qtMs, ltMs sql.NullFloat64

		if err := rows.Scan(&user, &count, &qtMs, &ltMs, &rowsSent, &rowsExam, &rowsAff); err != nil {
			continue
		}
		if !user.Valid || user.String == "" {
			continue
		}
		current[user.String] = userCurrent{
			queryCount:   count.Int64,
			queryTimeMs:  qtMs.Float64,
			lockTimeMs:   ltMs.Float64,
			rowsSent:     rowsSent.Int64,
			rowsExamined: rowsExam.Int64,
			rowsAffected: rowsAff.Int64,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	meta := rowMeta{clusterName: clusterName, hostname: hostname, now: now}

	p.mu.Lock()
	prevMap := p.prevUser[nodeKey]
	out, newPrev := buildUserRows(prevMap, current, meta)
	p.prevUser[nodeKey] = newPrev
	p.mu.Unlock()

	return out, nil
}
