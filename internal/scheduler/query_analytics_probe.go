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
// Restart behaviour: in-memory previous state is lost on restart. perf_schema
// counters are cumulative since the MySQL server started (potentially weeks of
// queries), so on the FIRST cycle for a node there is NO valid baseline. Emitting
// the full cumulative value as a single bucket would inject a multi-billion-row
// spike that dwarfs the real per-cycle deltas. That first cycle therefore only
// seeds the baseline and emits nothing (its one interval of traffic is lost —
// negligible vs the corruption it prevents). Once a baseline exists, a digest/user
// that appears with NO prev is genuinely new within that interval, so its full
// current value is a valid single-interval delta and IS emitted — this keeps
// one-shot DDL and rare queries visible in QAN. See buildDigestRows.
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
// collectDigests, isolated so the cold-start / new-key / reset / zero behaviours
// are unit-testable without a live MySQL connection.
//
// initialized reports whether this node has completed at least one prior cycle
// (i.e. a baseline snapshot of all then-existing digests already exists). It is
// what separates the two "no prev" cases:
//
//   - cold start (initialized == false): the probe just (re)started, so a digest
//     with no prev carries its whole MySQL-uptime cumulative value, not a single
//     cycle. Seed the baseline and emit nothing — emitting would inject a
//     multi-billion-row spike. The genuine first interval of traffic is lost.
//   - new key (initialized == true): a digest with no prev did not exist at the
//     last cycle, so it was born within this interval; its full current value IS a
//     valid single-interval delta. Emit it. This recovers one-shot DDL and rare
//     queries that would otherwise never appear in QAN.
//
// Other rules:
//   - negative delta (perf_schema reset on MySQL restart): emit the full current
//     value, which is the post-reset accumulation.
//   - zero delta: refresh baseline, emit nothing.
func buildDigestRows(prevMap map[string]digestPrev, initialized bool, current map[string]digestCurrent, meta rowMeta) ([]*store.QueryDigestMetric, map[string]digestPrev) {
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

		dCount := cur.queryCount
		dTime := cur.queryTimeMs
		dLock := cur.lockTimeMs
		dSent := cur.rowsSent
		dExam := cur.rowsExamined
		dAff := cur.rowsAffected
		dNoIdx := cur.noIndexUsed

		if prev, ok := prevMap[digest]; ok {
			dCount = cur.queryCount - prev.queryCount
			dTime = cur.queryTimeMs - prev.queryTimeMs
			dLock = cur.lockTimeMs - prev.lockTimeMs
			dSent = cur.rowsSent - prev.rowsSent
			dExam = cur.rowsExamined - prev.rowsExamined
			dAff = cur.rowsAffected - prev.rowsAffected
			dNoIdx = cur.noIndexUsed - prev.noIndexUsed

			// Negative delta = perf_schema reset (MySQL restart). Fall back to the
			// full current value so the restart cycle isn't silently dropped.
			if dCount < 0 || dTime < 0 {
				dCount = cur.queryCount
				dTime = cur.queryTimeMs
				dLock = cur.lockTimeMs
				dSent = cur.rowsSent
				dExam = cur.rowsExamined
				dAff = cur.rowsAffected
				dNoIdx = cur.noIndexUsed
			}
		} else if !initialized {
			// Cold start, no baseline: seed only (full current is uptime-cumulative).
			continue
		}
		// else: initialized && new key → dCount..dNoIdx already hold full current,
		// which is the correct single-interval delta.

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

// buildUserRows is the per-user analogue of buildDigestRows. Same cold-start /
// new-key / reset / zero rules apply (see buildDigestRows for the rationale).
func buildUserRows(prevMap map[string]userPrev, initialized bool, current map[string]userCurrent, meta rowMeta) ([]*store.QueryUserMetric, map[string]userPrev) {
	newPrev := make(map[string]userPrev, len(current))
	var out []*store.QueryUserMetric

	for userName, cur := range current {
		snap := userPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
		}
		newPrev[userName] = snap

		dCount := cur.queryCount
		dTime := cur.queryTimeMs
		dLock := cur.lockTimeMs
		dSent := cur.rowsSent
		dExam := cur.rowsExamined
		dAff := cur.rowsAffected

		if prev, ok := prevMap[userName]; ok {
			dCount = cur.queryCount - prev.queryCount
			dTime = cur.queryTimeMs - prev.queryTimeMs
			dLock = cur.lockTimeMs - prev.lockTimeMs
			dSent = cur.rowsSent - prev.rowsSent
			dExam = cur.rowsExamined - prev.rowsExamined
			dAff = cur.rowsAffected - prev.rowsAffected

			if dCount < 0 || dTime < 0 {
				dCount = cur.queryCount
				dTime = cur.queryTimeMs
				dLock = cur.lockTimeMs
				dSent = cur.rowsSent
				dExam = cur.rowsExamined
				dAff = cur.rowsAffected
			}
		} else if !initialized {
			// Cold start, no baseline: seed only.
			continue
		}
		// else: initialized && new user → full current is the single-interval delta.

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
	out, newPrev := buildDigestRows(prevMap, initialized, current, meta)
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
	prevMap, initialized := p.prevUser[nodeKey]
	out, newPrev := buildUserRows(prevMap, initialized, current, meta)
	p.prevUser[nodeKey] = newPrev
	p.mu.Unlock()

	return out, nil
}
