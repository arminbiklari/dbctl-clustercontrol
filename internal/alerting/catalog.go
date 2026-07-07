package alerting

import (
	"fmt"
	"sort"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

type MetricDefinition struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
}

type RuleTypeDefinition struct {
	RuleType string             `json:"rule_type"`
	Label    string             `json:"label"`
	Metrics  []MetricDefinition `json:"metrics"`
}

var metricCatalog = map[string][]MetricDefinition{
	"metric_threshold": {
		{Key: "replica_lag", Label: "Replica lag", Description: "Maximum latest replica lag in seconds", Unit: "s"},
		{Key: "qps", Label: "QPS", Description: "Cluster aggregate queries per second", Unit: "qps"},
		{Key: "threads_running", Label: "Threads running", Description: "Cluster aggregate running threads", Unit: "threads"},
		{Key: "threads_connected", Label: "Threads connected", Description: "Cluster aggregate connected threads", Unit: "threads"},
		{Key: "health_percentage", Label: "Health percentage", Description: "Reachable nodes divided by total sampled nodes", Unit: "%"},
		{Key: "reachable_nodes", Label: "Reachable nodes", Description: "Count of nodes reachable in latest status samples", Unit: "nodes"},
		{Key: "buffer_pool_hit_ratio", Label: "Buffer pool hit ratio", Description: "Worst latest InnoDB buffer pool hit ratio", Unit: "%"},
	},
	"incident_threshold": {
		{Key: "active_incidents", Label: "Active incidents", Description: "Open anomaly-backed incidents", Unit: "events"},
		{Key: "critical_incidents", Label: "Critical incidents", Description: "Open critical incidents", Unit: "events"},
		{Key: "warning_incidents", Label: "Warning incidents", Description: "Open warning incidents", Unit: "events"},
	},
	"query_advisor": {
		{Key: "slow_query_count", Label: "Slow query count", Description: "Latest slow digest execution count aggregate", Unit: "queries"},
		{Key: "slow_query_avg_latency_ms", Label: "Slow query avg latency", Description: "Worst latest slow digest average latency", Unit: "ms"},
		{Key: "slow_query_max_latency_ms", Label: "Slow query max latency", Description: "Worst latest slow digest max latency", Unit: "ms"},
		{Key: "no_index_query_count", Label: "No-index query count", Description: "Latest slow digests using no or poor indexes", Unit: "queries"},
		{Key: "advisor_critical_count", Label: "Advisor critical findings", Description: "Latest critical advisor recommendations", Unit: "findings"},
		{Key: "advisor_warning_count", Label: "Advisor warning findings", Description: "Latest warning advisor recommendations", Unit: "findings"},
	},
	"report_delivery": {},
}

func Catalog() []RuleTypeDefinition {
	order := []string{"metric_threshold", "incident_threshold", "query_advisor", "report_delivery"}
	out := make([]RuleTypeDefinition, 0, len(order))
	for _, ruleType := range order {
		out = append(out, RuleTypeDefinition{
			RuleType: ruleType,
			Label:    ruleTypeLabel(ruleType),
			Metrics:  append([]MetricDefinition(nil), metricCatalog[ruleType]...),
		})
	}
	return out
}

func ValidateRule(rule *store.AlertRule) error {
	if rule.RuleType == "report_delivery" {
		return nil
	}
	defs, ok := metricCatalog[rule.RuleType]
	if !ok {
		return fmt.Errorf("invalid rule_type")
	}
	for _, def := range defs {
		if def.Key == rule.MetricKey {
			return nil
		}
	}
	valid := make([]string, 0, len(defs))
	for _, def := range defs {
		valid = append(valid, def.Key)
	}
	sort.Strings(valid)
	return fmt.Errorf("metric_key %q is not valid for %s; valid metrics: %v", rule.MetricKey, rule.RuleType, valid)
}

func ruleTypeLabel(ruleType string) string {
	switch ruleType {
	case "metric_threshold":
		return "Metric threshold"
	case "incident_threshold":
		return "Incident threshold"
	case "query_advisor":
		return "Query advisor"
	case "report_delivery":
		return "Report delivery"
	default:
		return ruleType
	}
}
