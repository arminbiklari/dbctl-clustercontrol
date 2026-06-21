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
// queries), so the first observation of any digest/user after a probe restart
// has NO valid baseline. Emitting the full cumulative value as a single bucket
// would inject a multi-billion-row spike that dwarfs the real per-cycle deltas.
// Instead the first observation only seeds the baseline and emits nothing; the
// next cycle produces the first real delta. The genuine first-cycle traffic
// (one interval) is lost — negligible vs the corruption it prevents.
type queryAnalyticsProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger

	mu       sync.Mutex
	prev     map[string]map[string]digestPrev // nodeKey → digest → prev snapshot
	prevUser map[string]map[string]userPrev   // nodeKey → userName → prev snapshot
}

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
// collectDigests, isolated so the first-observation / restart / reset / zero
// behaviours are unit-testable without a live MySQL connection.
//
// Rules:
//   - no prev for a digest (first observation after probe start/restart): seed
//     the baseline, emit nothing — the cumulative value is not a single-cycle delta.
//   - negative delta (perf_schema reset on MySQL restart): emit the full current
//     value, which is the post-reset accumulation.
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

		prev, ok := prevMap[digest]
		if !ok {
			// First observation — no baseline to diff against. The cumulative
			// value spans the whole MySQL uptime, not this cycle, so emitting it
			// would corrupt every aggregation. Seed the baseline and skip; the
			// next cycle yields the first real delta.
			newPrev[digest] = snap
			continue
		}

		dCount := cur.queryCount - prev.queryCount
		dTime := cur.queryTimeMs - prev.queryTimeMs
		dLock := cur.lockTimeMs - prev.lockTimeMs
		dSent := cur.rowsSent - prev.rowsSent
		dExam := cur.rowsExamined - prev.rowsExamined
		dAff := cur.rowsAffected - prev.rowsAffected
		dNoIdx := cur.noIndexUsed - prev.noIndexUsed

		// Negative delta = perf_schema reset (MySQL restart). Use full current
		// value so the restart cycle isn't silently dropped.
		if dCount < 0 || dTime < 0 {
			dCount = cur.queryCount
			dTime = cur.queryTimeMs
			dLock = cur.lockTimeMs
			dSent = cur.rowsSent
			dExam = cur.rowsExamined
			dAff = cur.rowsAffected
			dNoIdx = cur.noIndexUsed
		}

		newPrev[digest] = snap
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

// buildUserRows is the per-user analogue of buildDigestRows. Same first-observation
// / reset / zero rules apply.
func buildUserRows(prevMap map[string]userPrev, current map[string]userCurrent, meta rowMeta) ([]*store.QueryUserMetric, map[string]userPrev) {
	newPrev := make(map[string]userPrev, len(current))
	var out []*store.QueryUserMetric

	for userName, cur := range current {
		snap := userPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
		}

		prev, ok := prevMap[userName]
		if !ok {
			// First observation — no baseline. Seed and skip (see buildDigestRows).
			newPrev[userName] = snap
			continue
		}

		dCount := cur.queryCount - prev.queryCount
		dTime := cur.queryTimeMs - prev.queryTimeMs
		dLock := cur.lockTimeMs - prev.lockTimeMs
		dSent := cur.rowsSent - prev.rowsSent
		dExam := cur.rowsExamined - prev.rowsExamined
		dAff := cur.rowsAffected - prev.rowsAffected

		if dCount < 0 || dTime < 0 {
			dCount = cur.queryCount
			dTime = cur.queryTimeMs
			dLock = cur.lockTimeMs
			dSent = cur.rowsSent
			dExam = cur.rowsExamined
			dAff = cur.rowsAffected
		}

		newPrev[userName] = snap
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
		if !digest.Valid || digest.String == "" {
			continue
		}
		var schPtr, samplePtr *string
		if schema.Valid && schema.String != "" {
			schPtr = &schema.String
		}
		if sample.Valid && sample.String != "" {
			samplePtr = &sample.String
		}
		current[digest.String] = digestCurrent{
			digest:       digest.String,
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

	periodSec := int(p.interval.Seconds())
	if periodSec <= 0 {
		periodSec = 300
	}
	meta := rowMeta{clusterName: clusterName, hostname: hostname, now: now, periodSec: periodSec}

	p.mu.Lock()
	out, newPrev := buildDigestRows(p.prev[nodeKey], current, meta)
	p.prev[nodeKey] = newPrev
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
	out, newPrev := buildUserRows(p.prevUser[nodeKey], current, meta)
	p.prevUser[nodeKey] = newPrev
	p.mu.Unlock()

	return out, nil
}
