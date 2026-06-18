package analyzer

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

const defaultAnalyzerConcurrency = 8

// Runner periodically triggers analysis for every cluster/node pair and
// persists results to the recommendations table so the HTTP SERVER can serve
// them without running live queries on every request.
type Runner struct {
	analyzer    *Analyzer
	interval    time.Duration
	concurrency int
	log         *logger.Logger
}

// NewRunner creates a Runner that re-analyzes all nodes every interval, running
// up to concurrency nodes in parallel (mirrors the scheduler's node worker pool so
// a 60-node fleet finishes well within the interval instead of serially).
func NewRunner(a *Analyzer, interval time.Duration, concurrency int, log *logger.Logger) *Runner {
	if concurrency <= 0 {
		concurrency = defaultAnalyzerConcurrency
	}
	return &Runner{analyzer: a, interval: interval, concurrency: concurrency, log: log}
}

// Run starts the analysis loop. Blocks until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	r.log.Info().Dur("interval", r.interval).Msg("analyzer runner starting")
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	// Run once immediately, then on each tick.
	r.runOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			r.log.Info().Msg("analyzer runner stopping")
			return
		case <-ticker.C:
			r.runOnce(ctx)
		}
	}
}

// runOnce builds the flat list of every cluster/node pair and analyzes them with
// a bounded worker pool. Each node still gets its own timeout, and per-node errors
// are logged but never abort the cycle (the group always returns nil).
func (r *Runner) runOnce(ctx context.Context) {
	clusters, err := r.analyzer.store.List(ctx)
	if err != nil {
		r.log.Warn().Err(err).Msg("analyzer runner: failed to list clusters")
		return
	}

	type job struct{ cluster, node string }
	var jobs []job
	for _, cs := range clusters {
		c, err := r.analyzer.store.Get(ctx, cs.Name)
		if err != nil {
			r.log.Warn().Err(err).Str("cluster", cs.Name).Msg("analyzer runner: failed to get cluster")
			continue
		}
		for _, node := range c.Nodes {
			jobs = append(jobs, job{cluster: cs.Name, node: node.Hostname})
		}
	}

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(r.concurrency)
	for _, j := range jobs {
		j := j
		g.Go(func() error {
			// Bounded per-node timeout so one slow node can't stall a worker forever.
			nodeCtx, cancel := context.WithTimeout(gctx, 45*time.Second)
			defer cancel()
			if _, _, _, err := r.analyzer.AnalyzeNode(nodeCtx, j.cluster, j.node, ""); err != nil {
				r.log.Warn().Err(err).Str("cluster", j.cluster).Str("node", j.node).
					Msg("analyzer runner: node analysis failed")
			} else {
				r.log.Debug().Str("cluster", j.cluster).Str("node", j.node).
					Msg("analyzer runner: node analysis complete")
			}
			return nil // best-effort: never cancel siblings on a single node failure
		})
	}
	_ = g.Wait()
}
