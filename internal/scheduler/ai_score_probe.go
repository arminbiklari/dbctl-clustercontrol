package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// aiScoreTask is a Maintenance probe that asks the LLM for a 0-100 performance
// score per node and persists it to ai_performance_scores for the statistics page.
// It is registered only when ai.enabled and ai.score_enabled are both set; the
// advisor is therefore non-nil here, but the probe still guards defensively.
type aiScoreTask struct {
	advisor  *ai.Advisor
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger
}

// NewAIScoreProbe returns a Maintenance task that scores every node on interval.
func NewAIScoreProbe(advisor *ai.Advisor, repo store.ClusterRepo, interval time.Duration, log *logger.Logger) Maintenance {
	return &aiScoreTask{advisor: advisor, repo: repo, interval: interval, log: log}
}

func (t *aiScoreTask) Key() string         { return "ai_score" }
func (t *aiScoreTask) DisplayName() string { return "AI performance score" }
func (t *aiScoreTask) Description() string {
	return "Asks the configured LLM for a 0-100 performance score and rationale per node, based on redacted metrics and rule-based findings, and stores it for the statistics page"
}
func (t *aiScoreTask) Type() string                   { return TypeMonitoring }
func (t *aiScoreTask) DefaultInterval() time.Duration { return t.interval }

func (t *aiScoreTask) Run(ctx context.Context, run *Run) error {
	if t.advisor == nil {
		run.Log("AI advisor not configured — skipping")
		return nil
	}

	clusters, err := t.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list clusters: %w", err)
	}

	var scored int
	for _, sum := range clusters {
		if ctx.Err() != nil {
			break
		}
		cl, err := t.repo.Get(ctx, sum.Name)
		if err != nil {
			run.Log(fmt.Sprintf("[%s] get cluster failed: %s", sum.Name, err))
			continue
		}
		for _, node := range cl.Nodes {
			// Bound each node so one slow LLM call can't stall the whole cycle.
			nodeCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			result, err := t.advisor.Score(nodeCtx, cl.Name, node.Hostname)
			cancel()
			if err != nil {
				run.Log(fmt.Sprintf("[%s/%s] scoring failed: %s", cl.Name, node.Hostname, err))
				continue
			}
			// The model replied but produced no parseable score. Persisting the
			// default 0 would surface a false "Critical failure" in the UI, so skip.
			if !result.Found {
				run.Log(fmt.Sprintf("[%s/%s] no parseable score in model reply — skipping", cl.Name, node.Hostname))
				continue
			}

			var details []byte
			if len(result.Subscores) > 0 {
				details, _ = json.Marshal(result.Subscores)
			}
			if err := t.repo.InsertAIScore(ctx, &store.AIPerformanceScore{
				ClusterName:  cl.Name,
				NodeHostname: node.Hostname,
				Score:        result.Score,
				Rationale:    result.Rationale,
				Model:        result.Model,
				Tokens:       int(result.Usage.TotalTokens),
				Details:      details,
			}); err != nil {
				run.Log(fmt.Sprintf("[%s/%s] insert failed: %s", cl.Name, node.Hostname, err))
				continue
			}

			run.Log(fmt.Sprintf("[%s/%s] score=%d tokens=%d redacted=%d",
				cl.Name, node.Hostname, result.Score, result.Usage.TotalTokens, result.Redaction.Masked))
			run.AddRows(1)
			scored++
		}
	}

	if scored == 0 && len(clusters) > 0 {
		run.Log("no nodes scored this cycle")
	}
	return nil
}
