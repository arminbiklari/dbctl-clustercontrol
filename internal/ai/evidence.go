package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Topic selects which slice of evidence to gather and which prompt to use.
type Topic string

const (
	TopicSlowQuery Topic = "slow_query"
	TopicIndex     Topic = "index"
	TopicSecurity  Topic = "security"
	TopicInnoDB    Topic = "innodb"
	TopicMetrics   Topic = "metrics"
	TopicConfig    Topic = "config"
	TopicAll       Topic = "all"
)

// ParseTopic validates a wire value and returns the Topic.
func ParseTopic(s string) (Topic, error) {
	switch Topic(s) {
	case TopicSlowQuery, TopicIndex, TopicSecurity, TopicInnoDB, TopicMetrics, TopicConfig, TopicAll:
		return Topic(s), nil
	default:
		return "", fmt.Errorf("unknown topic %q", s)
	}
}

// topicCategories maps a Topic to the phase-1 recommendation categories relevant
// to it. An empty slice (TopicAll) means "all categories".
var topicCategories = map[Topic][]string{
	TopicSlowQuery: {"slow_query", "missing_index"},
	TopicIndex:     {"unused_index", "write_only_index", "redundant_index", "missing_index"},
	TopicSecurity:  {"security_account"},
	TopicInnoDB:    {"innodb_log"},
	TopicMetrics:   {"growth", "fragmentation", "workload", "pmm_resource", "lock_deadlock", "lock_wait"},
	TopicConfig:    {"innodb_log", "workload", "pmm_resource"},
	TopicAll:       nil,
}

// topicWantsConfig reports whether the topic's prompt benefits from the server
// configuration snapshot.
func topicWantsConfig(t Topic) bool {
	switch t {
	case TopicConfig, TopicInnoDB, TopicMetrics, TopicAll:
		return true
	}
	return false
}

// topicWantsTrends reports whether the topic's prompt benefits from the
// trend/prediction evidence.
func topicWantsTrends(t Topic) bool {
	switch t {
	case TopicConfig, TopicMetrics, TopicSlowQuery, TopicAll:
		return true
	}
	return false
}

// EvidenceBundle is the assembled, pre-redaction evidence for one (cluster, node,
// topic). It reuses already-computed phase-1 artefacts (recommendations + host
// metrics) plus raw slow-query snapshots — the LLM layer adds reasoning, it does
// not re-collect from MySQL.
type EvidenceBundle struct {
	Cluster         string
	Node            string
	Topic           Topic
	Recommendations []domain.Recommendation
	SlowQueries     []*store.SlowQuerySnapshot
	HostMetricsJSON json.RawMessage // PMM enrichment blob (may be nil)
	// ServerConfigJSON is the ANALYZER's tuning-variables + usage snapshot
	// (may be nil — older deployments or analyzer not yet run).
	ServerConfigJSON json.RawMessage
	// Trends carries locally-computed growth/latency/score trajectories the
	// model uses for prediction (may be nil).
	Trends *TrendSummary
	// Anomalies are the active (and recently-resolved) Incident Radar findings —
	// statistical deviations from the node's own baseline. These lead the prompt:
	// they are the high-signal evidence the advice should explain.
	Anomalies []*store.AnomalyEvent
}

// SchemaFilter reports whether evidence about the given schema may be included.
// nil means unrestricted. The HTTP handler derives it from the caller's team
// schema ACL so a schema-restricted user cannot obtain AI advice built from
// schemas they are not allowed to see.
type SchemaFilter func(schema string) bool

// EvidenceSource gathers an EvidenceBundle. It is an interface so a future
// incident/evidence feature can supply richer bundles without changing the
// advisor — current implementation reads existing snapshots/recommendations.
type EvidenceSource interface {
	Gather(ctx context.Context, cluster, node string, topic Topic, schemaAllowed SchemaFilter) (*EvidenceBundle, error)
}

// Budget caps how much evidence is assembled, bounding prompt size and token cost.
type Budget struct {
	MaxRecommendations int           // default 40
	MaxSlowQueries     int           // default 10
	SlowQueryLookback  time.Duration // default 24h
	TrendLookback      time.Duration // default 7d
}

func (b Budget) withDefaults() Budget {
	if b.MaxRecommendations <= 0 {
		b.MaxRecommendations = 40
	}
	if b.MaxSlowQueries <= 0 {
		b.MaxSlowQueries = 10
	}
	if b.SlowQueryLookback <= 0 {
		b.SlowQueryLookback = 24 * time.Hour
	}
	if b.TrendLookback <= 0 {
		b.TrendLookback = 7 * 24 * time.Hour
	}
	return b
}

// repoEvidence is the default EvidenceSource backed by the cluster repo.
type repoEvidence struct {
	repo   store.ClusterRepo
	budget Budget
	log    *logger.Logger
}

// NewRepoEvidence builds the default evidence source over the cluster repo.
func NewRepoEvidence(repo store.ClusterRepo, budget Budget, log *logger.Logger) EvidenceSource {
	return &repoEvidence{repo: repo, budget: budget.withDefaults(), log: log}
}

// Gather reads recommendations (filtered to the topic's categories and, when a
// SchemaFilter is set, to the caller's allowed schemas), the PMM host metrics
// blob, and — for slow-query/all topics — recent slow-query snapshots. The
// cluster/node pair is validated first so a bad hostname returns ErrNotFound
// instead of burning LLM tokens on an empty bundle. Enrichment read failures
// degrade gracefully: a partial bundle is better than no advice.
func (e *repoEvidence) Gather(ctx context.Context, cluster, node string, topic Topic, schemaAllowed SchemaFilter) (*EvidenceBundle, error) {
	c, err := e.repo.Get(ctx, cluster)
	if err != nil {
		return nil, fmt.Errorf("ai evidence: get cluster: %w", err)
	}
	found := false
	for _, n := range c.Nodes {
		if n.Hostname == node {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("ai evidence: node %q: %w", node, store.ErrNotFound)
	}

	b := &EvidenceBundle{Cluster: cluster, Node: node, Topic: topic}

	recs, err := e.repo.ListRecommendations(ctx, cluster, node)
	if err != nil {
		return nil, fmt.Errorf("ai evidence: list recommendations: %w", err)
	}
	b.Recommendations = filterRecs(recs, topic, e.budget.MaxRecommendations, schemaAllowed)

	if hostMetrics, _, merr := e.repo.GetAdvisorMeta(ctx, cluster, node); merr == nil && len(hostMetrics) > 0 {
		b.HostMetricsJSON = json.RawMessage(hostMetrics)
	} else if merr != nil {
		e.log.Warn().Err(merr).Str("cluster", cluster).Str("node", node).
			Msg("ai evidence: host metrics unavailable (PMM not configured?), section omitted")
	}

	if topic == TopicSlowQuery || topic == TopicAll {
		since := time.Now().Add(-e.budget.SlowQueryLookback)
		if slow, serr := e.repo.ListSlowQuerySnapshots(ctx, cluster, node, since); serr == nil {
			b.SlowQueries = capSlow(filterSlowBySchema(slow, schemaAllowed), e.budget.MaxSlowQueries)
		} else {
			e.log.Warn().Err(serr).Str("cluster", cluster).Str("node", node).
				Msg("ai evidence: slow query snapshots unavailable, section omitted")
		}
	}

	if topicWantsConfig(topic) {
		if cfg, cerr := e.repo.GetServerConfig(ctx, cluster, node); cerr == nil && len(cfg) > 0 {
			b.ServerConfigJSON = json.RawMessage(cfg)
		} else if cerr != nil {
			e.log.Warn().Err(cerr).Str("cluster", cluster).Str("node", node).
				Msg("ai evidence: server config unavailable (analyzer not run?), section omitted")
		}
	}

	if topicWantsTrends(topic) {
		b.Trends = e.gatherTrends(ctx, cluster, node, schemaAllowed)
	}

	// Active anomalies lead every advice topic — they are the highest-signal
	// evidence (statistical deviations from the node's own baseline).
	if anomalies, aerr := e.repo.ListAnomalyEvents(ctx, cluster, node, time.Now().Add(-24*time.Hour), true); aerr == nil {
		b.Anomalies = anomalies
	} else {
		e.log.Warn().Err(aerr).Str("cluster", cluster).Str("node", node).
			Msg("ai evidence: anomaly events unavailable, section omitted")
	}

	return b, nil
}

// filterRecs keeps only the recommendations whose category is relevant to topic
// and whose schema (the part of Object before the first dot, when present) passes
// the SchemaFilter, truncated to max. TopicAll keeps all categories.
func filterRecs(recs []domain.Recommendation, topic Topic, max int, schemaAllowed SchemaFilter) []domain.Recommendation {
	cats := topicCategories[topic]
	allowed := map[string]bool{}
	for _, c := range cats {
		allowed[c] = true
	}

	out := make([]domain.Recommendation, 0, len(recs))
	for _, r := range recs {
		if len(allowed) > 0 && !allowed[r.Category] {
			continue
		}
		// Same convention as the phase-1 advisor handler: Object may be
		// "schema.table" — drop findings about schemas the caller cannot see.
		if schemaAllowed != nil {
			if dotIdx := strings.Index(r.Object, "."); dotIdx > 0 {
				if !schemaAllowed(r.Object[:dotIdx]) {
					continue
				}
			}
		}
		out = append(out, r)
		if len(out) >= max {
			break
		}
	}
	return out
}

// filterSlowBySchema drops slow-query snapshots from schemas the caller cannot
// see. Snapshots without a schema name are kept (they carry no schema identity).
func filterSlowBySchema(s []*store.SlowQuerySnapshot, schemaAllowed SchemaFilter) []*store.SlowQuerySnapshot {
	if schemaAllowed == nil {
		return s
	}
	out := make([]*store.SlowQuerySnapshot, 0, len(s))
	for _, q := range s {
		if q.SchemaName != nil && *q.SchemaName != "" && !schemaAllowed(*q.SchemaName) {
			continue
		}
		out = append(out, q)
	}
	return out
}

func capSlow(s []*store.SlowQuerySnapshot, max int) []*store.SlowQuerySnapshot {
	if len(s) > max {
		return s[:max]
	}
	return s
}
