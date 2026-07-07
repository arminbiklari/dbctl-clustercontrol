package observability

import "testing"

func TestCatalogDefinitionsAreStable(t *testing.T) {
	catalog := Catalog()
	if len(catalog) < 10 {
		t.Fatalf("catalog too small: %d", len(catalog))
	}

	seen := map[string]bool{}
	allowedUnits := map[string]bool{
		"boolean": true, "seconds": true, "connections": true, "threads": true,
		"queries_per_second": true, "queries": true, "ratio": true, "locks": true,
		"deadlocks": true, "milliseconds": true, "rows": true, "bytes": true,
	}
	allowedSources := map[string]bool{
		"cluster_poll": true, "innodb_health": true, "lock_monitor": true,
		"query_analytics": true, "table_stat": true, "index_usage": true,
		"binlog_checkpoint": true,
	}
	for _, m := range catalog {
		if m.Name == "" {
			t.Fatal("metric name is required")
		}
		if seen[m.Name] {
			t.Fatalf("duplicate metric name %q", m.Name)
		}
		seen[m.Name] = true
		if m.DisplayName == "" || m.Unit == "" || m.Source == "" || m.Table == "" || m.Description == "" {
			t.Fatalf("metric %q has incomplete metadata: %+v", m.Name, m)
		}
		if !allowedUnits[m.Unit] {
			t.Fatalf("metric %q has unknown unit %q", m.Name, m.Unit)
		}
		if !allowedSources[m.Source] {
			t.Fatalf("metric %q has unknown source %q", m.Name, m.Source)
		}
		if len(m.Dimensions) == 0 {
			t.Fatalf("metric %q has no dimensions", m.Name)
		}
		if m.Dimensions[0] != "cluster" {
			t.Fatalf("metric %q must include cluster as first dimension: %#v", m.Name, m.Dimensions)
		}
	}
}
