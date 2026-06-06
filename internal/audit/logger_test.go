package audit

import (
	"testing"
	"time"
)

func TestLogQuery(t *testing.T) {
	logger := NewLogger(100, nil, nil)

	id := logger.LogQuery("testuser", "prod", "db-01", "SELECT * FROM users", false)
	if id == "" {
		t.Fatal("expected non-empty audit ID")
	}

	entries, _, err := logger.List(ListFilters{Cluster: "prod", Action: "query.execute", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.ID != id {
		t.Errorf("expected ID %s, got %s", id, entry.ID)
	}
	if entry.Action != "query.execute" {
		t.Errorf("expected action 'query.execute', got %s", entry.Action)
	}
	if entry.Cluster != "prod" {
		t.Errorf("expected cluster 'prod', got %s", entry.Cluster)
	}
	if entry.Username != "testuser" {
		t.Errorf("expected username 'testuser', got %s", entry.Username)
	}
}

func TestLogQueryResult(t *testing.T) {
	logger := NewLogger(100, nil, nil)

	id := logger.LogQuery("testuser", "prod", "db-01", "SELECT 1", false)
	logger.LogQueryResult(id, "success", "")

	entries, _, err := logger.List(ListFilters{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	if entries[0].Result != "success" {
		t.Errorf("expected result 'success', got %s", entries[0].Result)
	}
	if entries[0].Error != "" {
		t.Errorf("expected empty error, got %s", entries[0].Error)
	}
}

func TestLogAction(t *testing.T) {
	logger := NewLogger(100, nil, nil)

	details := map[string]interface{}{
		"new_master": "db-02",
		"dry_run":    false,
	}

	id := logger.LogAction("failover", "testuser", "prod", "db-01", details)
	logger.MarkActionComplete(id, "success", "")

	entries, _, err := logger.List(ListFilters{Action: "failover", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.Action != "failover" {
		t.Errorf("expected action 'failover', got %s", entry.Action)
	}
	if entry.Details["new_master"] != "db-02" {
		t.Errorf("expected new_master in details")
	}
}

func TestFilterByCluster(t *testing.T) {
	logger := NewLogger(100, nil, nil)

	logger.LogQuery("u", "prod", "db-01", "SELECT 1", false)
	logger.LogQuery("u", "staging", "db-01", "SELECT 2", false)
	logger.LogQuery("u", "prod", "db-02", "SELECT 3", false)

	prodEntries, _, err := logger.List(ListFilters{Cluster: "prod", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(prodEntries) != 2 {
		t.Fatalf("expected 2 prod entries, got %d", len(prodEntries))
	}

	stagingEntries, _, err := logger.List(ListFilters{Cluster: "staging", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(stagingEntries) != 1 {
		t.Fatalf("expected 1 staging entry, got %d", len(stagingEntries))
	}
}

func TestMaxSize(t *testing.T) {
	logger := NewLogger(5, nil, nil)

	for i := 0; i < 10; i++ {
		logger.LogQuery("u", "prod", "db-01", "SELECT", false)
		time.Sleep(time.Millisecond)
	}

	entries, _, err := logger.List(ListFilters{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries (max size), got %d", len(entries))
	}
}

func TestPagination(t *testing.T) {
	logger := NewLogger(1000, nil, nil)

	for i := 0; i < 15; i++ {
		logger.LogQuery("u", "prod", "db-01", "SELECT", false)
	}

	entries, total, err := logger.List(ListFilters{Limit: 5, Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries with limit 5, got %d", len(entries))
	}
	if total != 15 {
		t.Fatalf("expected total 15, got %d", total)
	}

	entries, _, err = logger.List(ListFilters{Limit: 5, Offset: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries at offset 10, got %d", len(entries))
	}

	entries, _, err = logger.List(ListFilters{Limit: 5, Offset: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries at offset 100, got %d", len(entries))
	}
}

func TestFilterByResult(t *testing.T) {
	logger := NewLogger(100, nil, nil)

	id := logger.LogQuery("u", "prod", "db-01", "SELECT 1", false)
	logger.LogQueryResult(id, "success", "")
	id2 := logger.LogQuery("u", "prod", "db-01", "BAD QUERY", false)
	logger.LogQueryResult(id2, "error", "syntax error")

	successEntries, _, _ := logger.List(ListFilters{Result: "success", Limit: 10})
	if len(successEntries) != 1 {
		t.Fatalf("expected 1 success entry, got %d", len(successEntries))
	}
	errEntries, _, _ := logger.List(ListFilters{Result: "error", Limit: 10})
	if len(errEntries) != 1 {
		t.Fatalf("expected 1 error entry, got %d", len(errEntries))
	}
}
