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
// Restart behaviour: in-memory previous state is lost on restart. The first
// cycle after restart stores the full cumulative value as the delta (slight
// over-count for one cycle). All subsequent cycles are accurate.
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

	type currentRow struct {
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

	current := make(map[string]currentRow)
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
		current[digest.String] = currentRow{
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

	p.mu.Lock()
	prevMap := p.prev[nodeKey]
	newPrev := make(map[string]digestPrev, len(current))
	p.mu.Unlock()

	periodSec := int(p.interval.Seconds())
	if periodSec <= 0 {
		periodSec = 300
	}

	var out []*store.QueryDigestMetric
	for digest, cur := range current {
		m := &store.QueryDigestMetric{
			ClusterName:  clusterName,
			NodeHostname: hostname,
			CollectedAt:  now,
			PeriodSec:    periodSec,
			Digest:       digest,
			SchemaName:   cur.schemaName,
			QuerySample:  cur.querySample,
			QueryTimeAvg: cur.queryTimeAvg,
			QueryTimeMax: cur.queryTimeMax,
		}

		if prev, ok := prevMap[digest]; ok {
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
			if dCount == 0 {
				newPrev[digest] = digestPrev{
					queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
					lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
					rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
					noIndexUsed: cur.noIndexUsed,
				}
				continue
			}
			m.QueryCount = dCount
			m.QueryTimeMs = dTime
			m.LockTimeMs = dLock
			m.RowsSent = dSent
			m.RowsExamined = dExam
			m.RowsAffected = dAff
			m.NoIndexUsed = dNoIdx
		} else {
			// First observation — store full cumulative value as initial bucket.
			m.QueryCount = cur.queryCount
			m.QueryTimeMs = cur.queryTimeMs
			m.LockTimeMs = cur.lockTimeMs
			m.RowsSent = cur.rowsSent
			m.RowsExamined = cur.rowsExamined
			m.RowsAffected = cur.rowsAffected
			m.NoIndexUsed = cur.noIndexUsed
		}

		newPrev[digest] = digestPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
			noIndexUsed: cur.noIndexUsed,
		}
		out = append(out, m)
	}

	p.mu.Lock()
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

	type currentUser struct {
		queryCount   int64
		queryTimeMs  float64
		lockTimeMs   float64
		rowsSent     int64
		rowsExamined int64
		rowsAffected int64
	}

	current := make(map[string]currentUser)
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
		current[user.String] = currentUser{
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

	p.mu.Lock()
	prevMap := p.prevUser[nodeKey]
	newPrev := make(map[string]userPrev, len(current))
	p.mu.Unlock()

	var out []*store.QueryUserMetric
	for userName, cur := range current {
		m := &store.QueryUserMetric{
			ClusterName:  clusterName,
			NodeHostname: hostname,
			CollectedAt:  now,
			UserName:     userName,
		}

		if prev, ok := prevMap[userName]; ok {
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
			if dCount == 0 {
				newPrev[userName] = userPrev{
					queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
					lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
					rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
				}
				continue
			}
			m.QueryCount = dCount
			m.QueryTimeMs = dTime
			m.LockTimeMs = dLock
			m.RowsSent = dSent
			m.RowsExamined = dExam
			m.RowsAffected = dAff
		} else {
			m.QueryCount = cur.queryCount
			m.QueryTimeMs = cur.queryTimeMs
			m.LockTimeMs = cur.lockTimeMs
			m.RowsSent = cur.rowsSent
			m.RowsExamined = cur.rowsExamined
			m.RowsAffected = cur.rowsAffected
		}

		newPrev[userName] = userPrev{
			queryCount: cur.queryCount, queryTimeMs: cur.queryTimeMs,
			lockTimeMs: cur.lockTimeMs, rowsSent: cur.rowsSent,
			rowsExamined: cur.rowsExamined, rowsAffected: cur.rowsAffected,
		}
		out = append(out, m)
	}

	p.mu.Lock()
	p.prevUser[nodeKey] = newPrev
	p.mu.Unlock()

	return out, nil
}
