package ai

import (
	"context"
	"sort"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// TableTrend is the growth trajectory of one table over the trend window.
type TableTrend struct {
	Table        string  // schema.table
	NowBytes     int64   // latest data+index size
	GrowthPerDay int64   // bytes/day over the observed span
	Days         float64 // observed span in days
}

// SlowWindow aggregates slow-query snapshots inside one time window.
type SlowWindow struct {
	Digests      int
	TotalExec    int64
	AvgLatencyMs float64
}

// ScorePoint is one historical AI performance score (chronological).
type ScorePoint struct {
	At    time.Time
	Score int
}

// TrendSummary is the compact, numeric trend evidence handed to the model so it
// can predict future problems (capacity, degradation) instead of only describing
// the current state. All aggregation happens locally — raw snapshots never leave
// the process.
type TrendSummary struct {
	WindowDays        float64
	TotalDataBytes    int64 // sum of latest data+index size across observed tables
	TotalGrowthPerDay int64 // bytes/day across all observed tables
	TopGrowing        []TableTrend
	SlowLast24h       SlowWindow
	SlowPrev24h       SlowWindow
	ScoreHistory      []ScorePoint
}

const maxTopGrowingTables = 5

// computeTableTrends derives per-table and total growth from table-stat
// snapshots (newest first, as returned by the store). Tables from schemas the
// caller cannot see are dropped before any aggregation.
func computeTableTrends(snaps []*store.TableStatSnapshot, schemaAllowed SchemaFilter) (total int64, growthPerDay int64, top []TableTrend) {
	type span struct {
		firstAt, lastAt       time.Time
		firstBytes, lastBytes int64
	}
	spans := map[string]*span{}
	for _, s := range snaps {
		if schemaAllowed != nil && !schemaAllowed(s.SchemaName) {
			continue
		}
		var size int64
		if s.DataLength != nil {
			size += *s.DataLength
		}
		if s.IndexLength != nil {
			size += *s.IndexLength
		}
		key := s.SchemaName + "." + s.TableName
		sp, ok := spans[key]
		if !ok {
			// Rows arrive newest-first: the first row seen is the latest snapshot.
			spans[key] = &span{firstAt: s.CapturedAt, lastAt: s.CapturedAt, firstBytes: size, lastBytes: size}
			continue
		}
		// Every subsequent row is older; keep updating the "first" (oldest) edge.
		sp.firstAt = s.CapturedAt
		sp.firstBytes = size
	}

	trends := make([]TableTrend, 0, len(spans))
	for key, sp := range spans {
		total += sp.lastBytes
		days := sp.lastAt.Sub(sp.firstAt).Hours() / 24
		if days < 0.5 {
			continue // not enough span to extrapolate a daily rate
		}
		rate := int64(float64(sp.lastBytes-sp.firstBytes) / days)
		growthPerDay += rate
		if rate > 0 {
			trends = append(trends, TableTrend{Table: key, NowBytes: sp.lastBytes, GrowthPerDay: rate, Days: days})
		}
	}
	sort.Slice(trends, func(i, j int) bool { return trends[i].GrowthPerDay > trends[j].GrowthPerDay })
	if len(trends) > maxTopGrowingTables {
		trends = trends[:maxTopGrowingTables]
	}
	return total, growthPerDay, trends
}

// aggregateSlowWindow folds slow-query snapshots into a single window summary.
func aggregateSlowWindow(snaps []*store.SlowQuerySnapshot) SlowWindow {
	w := SlowWindow{}
	digests := map[string]bool{}
	var latencySum float64
	var latencyN int
	for _, s := range snaps {
		digests[s.Digest] = true
		if s.ExecCount != nil {
			w.TotalExec += *s.ExecCount
		}
		if s.AvgLatencyMs != nil {
			latencySum += *s.AvgLatencyMs
			latencyN++
		}
	}
	w.Digests = len(digests)
	if latencyN > 0 {
		w.AvgLatencyMs = latencySum / float64(latencyN)
	}
	return w
}

// gatherTrends assembles the TrendSummary for one node: table growth over the
// trend window, slow-query pressure last-24h vs the previous 24h, and the AI
// score trajectory. Best-effort: any failing source just leaves its part empty.
func (e *repoEvidence) gatherTrends(ctx context.Context, cluster, node string, schemaAllowed SchemaFilter) *TrendSummary {
	now := time.Now()
	t := &TrendSummary{WindowDays: e.budget.TrendLookback.Hours() / 24}

	if snaps, err := e.repo.ListTableStatSnapshots(ctx, cluster, node, "", "", now.Add(-e.budget.TrendLookback)); err == nil {
		t.TotalDataBytes, t.TotalGrowthPerDay, t.TopGrowing = computeTableTrends(snaps, schemaAllowed)
	}

	if slow, err := e.repo.ListSlowQuerySnapshots(ctx, cluster, node, now.Add(-48*time.Hour)); err == nil {
		slow = filterSlowBySchema(slow, schemaAllowed)
		cut := now.Add(-24 * time.Hour)
		var last, prev []*store.SlowQuerySnapshot
		for _, s := range slow {
			if s.SnapshotAt.After(cut) {
				last = append(last, s)
			} else {
				prev = append(prev, s)
			}
		}
		t.SlowLast24h = aggregateSlowWindow(last)
		t.SlowPrev24h = aggregateSlowWindow(prev)
	}

	// Score history carries only integers + timestamps (no rationale text), so it
	// is safe to include regardless of the caller's schema restriction.
	if scores, err := e.repo.ListAIScores(ctx, cluster, node, 10); err == nil {
		for i := len(scores) - 1; i >= 0; i-- { // newest-first → chronological
			t.ScoreHistory = append(t.ScoreHistory, ScorePoint{At: scores[i].ComputedAt, Score: scores[i].Score})
		}
	}

	if t.TotalDataBytes == 0 && t.SlowLast24h.Digests == 0 && t.SlowPrev24h.Digests == 0 && len(t.ScoreHistory) == 0 {
		return nil
	}
	return t
}
