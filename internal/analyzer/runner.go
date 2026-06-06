package analyzer

import (
	"context"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Runner periodically triggers analysis for every cluster/node pair and
// persists results to the recommendations table so the HTTP SERVER can serve
// them without running live queries on every request.
type Runner struct {
	analyzer *Analyzer
	interval time.Duration
	log      *logger.Logger
}

// NewRunner creates a Runner that re-analyzes all nodes every interval.
func NewRunner(a *Analyzer, interval time.Duration, log *logger.Logger) *Runner {
	return &Runner{analyzer: a, interval: interval, log: log}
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

// runOnce iterates all clusters/nodes and triggers analysis for each.
func (r *Runner) runOnce(ctx context.Context) {
	clusters, err := r.analyzer.store.List(ctx)
	if err != nil {
		r.log.Warn().Err(err).Msg("analyzer runner: failed to list clusters")
		return
	}

	for _, cs := range clusters {
		c, err := r.analyzer.store.Get(ctx, cs.Name)
		if err != nil {
			r.log.Warn().Err(err).Str("cluster", cs.Name).Msg("analyzer runner: failed to get cluster")
			continue
		}

		for _, node := range c.Nodes {
			// Each node analysis gets a bounded timeout so one slow node doesn't block the rest.
			nodeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			_, _, _, err := r.analyzer.AnalyzeNode(nodeCtx, cs.Name, node.Hostname, "")
			cancel()
			if err != nil {
				r.log.Warn().Err(err).
					Str("cluster", cs.Name).
					Str("node", node.Hostname).
					Msg("analyzer runner: node analysis failed")
			} else {
				r.log.Debug().
					Str("cluster", cs.Name).
					Str("node", node.Hostname).
					Msg("analyzer runner: node analysis complete")
			}
		}
	}
}
