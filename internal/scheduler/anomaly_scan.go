package scheduler

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/anomaly"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// anomalyScanTask is the Incident Radar probe: a PostgreSQL-only Maintenance task
// that runs the statistical anomaly engine for every node, upserts/resolves
// anomaly_events, and — when an AI advisor is configured — asks the model to
// interpret NEW warning/critical anomalies into an incident assessment (rate
// limited by a per-node cooldown so token spend stays bounded).
type anomalyScanTask struct {
	engine   *anomaly.Engine
	repo     store.ClusterRepo
	advisor  *ai.Advisor   // nil → detection only, no LLM assessment
	cooldown time.Duration // min gap between assessments for one node
	interval time.Duration
	log      *logger.Logger
}

// NewAnomalyScanProbe builds the anomaly scan. advisor may be nil (detection
// still runs; only the LLM assessment is skipped).
func NewAnomalyScanProbe(repo store.ClusterRepo, advisor *ai.Advisor, baselineDays int, cooldown, interval time.Duration, log *logger.Logger) Maintenance {
	return &anomalyScanTask{
		engine:   anomaly.NewEngine(repo, anomaly.Config{BaselineDays: baselineDays}),
		repo:     repo,
		advisor:  advisor,
		cooldown: cooldown,
		interval: interval,
		log:      log,
	}
}

func (t *anomalyScanTask) Key() string         { return "anomaly_scan" }
func (t *anomalyScanTask) DisplayName() string { return "Anomaly scan" }
func (t *anomalyScanTask) Description() string {
	return "Learns a per-node baseline from collected time-series and detects deviations, trends and saturation forecasts; optionally asks the LLM to interpret new critical anomalies into an incident prediction"
}
func (t *anomalyScanTask) Type() string                   { return TypeMonitoring }
func (t *anomalyScanTask) DefaultInterval() time.Duration { return t.interval }

func (t *anomalyScanTask) Run(ctx context.Context, run *Run) error {
	clusters, err := t.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list clusters: %w", err)
	}

	var detected int
	for _, sum := range clusters {
		if ctx.Err() != nil {
			break
		}
		cl, err := t.repo.Get(ctx, sum.Name)
		if err != nil {
			run.Log(fmt.Sprintf("[%s] get cluster failed: %s", sum.Name, err))
			continue
		}
		activeHosts := make([]string, 0, len(cl.Nodes))
		for _, node := range cl.Nodes {
			activeHosts = append(activeHosts, node.Hostname)
			n := t.scanNode(ctx, run, cl.Name, node.Hostname)
			detected += n
		}
		if resolved, err := t.repo.ResolveClusterAnomalyEventsForMissingNodes(ctx, cl.Name, activeHosts); err != nil {
			run.Log(fmt.Sprintf("[%s] resolve removed-node anomalies failed: %s", cl.Name, err))
		} else if resolved > 0 {
			run.Log(fmt.Sprintf("[%s] resolved %d removed-node anomalies", cl.Name, resolved))
		}
	}

	if detected == 0 {
		run.Log("no anomalies detected this cycle")
	}
	return nil
}

// scanNode runs the engine for one node, persists the event set, and triggers an
// assessment when warranted. Returns the number of active anomalies.
func (t *anomalyScanTask) scanNode(ctx context.Context, run *Run, cluster, node string) int {
	events, err := t.engine.Scan(ctx, cluster, node)
	if err != nil {
		run.Log(fmt.Sprintf("[%s/%s] scan failed: %s", cluster, node, err))
		return 0
	}

	// Persist the current event set: upsert each firing anomaly, then resolve any
	// previously-open anomaly whose signature is no longer present.
	keep := make([]string, 0, len(events))
	for _, e := range events {
		keep = append(keep, e.Signature())
		if uerr := t.repo.UpsertAnomalyEvent(ctx, toStoreEvent(cluster, node, e)); uerr != nil {
			run.Log(fmt.Sprintf("[%s/%s] upsert %s failed: %s", cluster, node, e.Signature(), uerr))
		}
	}
	if rerr := t.repo.ResolveAnomalyEventsExcept(ctx, cluster, node, keep); rerr != nil {
		run.Log(fmt.Sprintf("[%s/%s] resolve stale failed: %s", cluster, node, rerr))
	}

	if len(events) > 0 {
		run.Log(fmt.Sprintf("[%s/%s] %d active anomalies", cluster, node, len(events)))
		run.AddRows(int64(len(events)))
	}

	t.maybeAssess(ctx, run, cluster, node, events)
	return len(events)
}

// maybeAssess runs the LLM incident assessment when AI is configured, there is at
// least one warning/critical anomaly, and the node is outside its cooldown.
func (t *anomalyScanTask) maybeAssess(ctx context.Context, run *Run, cluster, node string, events []anomaly.Event) {
	if t.advisor == nil {
		return
	}
	findings := significantFindings(events)
	if len(findings) == 0 {
		return
	}
	if t.inCooldown(ctx, cluster, node) {
		return
	}

	// Bound the LLM call so one slow assessment can't stall the scan cycle.
	assessCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	as, err := t.advisor.AssessIncident(assessCtx, cluster, node, findings)
	if err != nil {
		run.Log(fmt.Sprintf("[%s/%s] assessment failed: %s", cluster, node, err))
		return
	}
	if serr := t.repo.SetAnomalyAssessmentForNode(ctx, cluster, node, as.Markdown(), as.Model, time.Now()); serr != nil {
		run.Log(fmt.Sprintf("[%s/%s] store assessment failed: %s", cluster, node, serr))
		return
	}
	run.Log(fmt.Sprintf("[%s/%s] assessed: %s (confidence=%s, %d tokens)",
		cluster, node, as.Incident, as.Confidence, as.Usage.TotalTokens))
}

// inCooldown reports whether the node was assessed within the cooldown window.
func (t *anomalyScanTask) inCooldown(ctx context.Context, cluster, node string) bool {
	active, err := t.repo.ListAnomalyEvents(ctx, cluster, node, time.Now().Add(-24*time.Hour), true)
	if err != nil {
		return false // fail open: better a duplicate assessment than none
	}
	cut := time.Now().Add(-t.cooldown)
	for _, e := range active {
		if e.AssessedAt != nil && e.AssessedAt.After(cut) {
			return true
		}
	}
	return false
}

// significantFindings maps warning/critical engine events to ai.AnomalyFinding.
func significantFindings(events []anomaly.Event) []ai.AnomalyFinding {
	var out []ai.AnomalyFinding
	for _, e := range events {
		if e.Severity != anomaly.SevWarning && e.Severity != anomaly.SevCritical {
			continue
		}
		out = append(out, ai.AnomalyFinding{
			Metric:      e.Metric,
			Kind:        e.Kind,
			Severity:    e.Severity,
			Observed:    e.Observed,
			Baseline:    e.Baseline,
			Unit:        e.Unit,
			Description: e.Description,
		})
	}
	return out
}

func toStoreEvent(cluster, node string, e anomaly.Event) *store.AnomalyEvent {
	observed, baseline := e.Observed, e.Baseline
	return &store.AnomalyEvent{
		ClusterName:  cluster,
		NodeHostname: node,
		Metric:       e.Metric,
		Kind:         e.Kind,
		Severity:     e.Severity,
		Score:        e.Score,
		Observed:     &observed,
		Baseline:     &baseline,
		Unit:         e.Unit,
		Description:  e.Description,
	}
}
