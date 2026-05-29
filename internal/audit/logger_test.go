package audit

import (
	"testing"
	"time"
)

func TestLogQuery(t *testing.T) {
	logger := NewLogger(100)

	id := logger.LogQuery("prod", "db-01", "SELECT * FROM users", false)
	if id == "" {
		t.Fatal("expected non-empty audit ID")
	}

	entries := logger.List("prod", "query", 10, 0)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.ID != id {
		t.Errorf("expected ID %s, got %s", id, entry.ID)
	}
	if entry.Action != "query" {
		t.Errorf("expected action 'query', got %s", entry.Action)
	}
	if entry.Cluster != "prod" {
		t.Errorf("expected cluster 'prod', got %s", entry.Cluster)
	}
}

func TestLogQueryResult(t *testing.T) {
	logger := NewLogger(100)

	id := logger.LogQuery("prod", "db-01", "SELECT 1", false)
	logger.LogQueryResult(id, "success", "")

	entries := logger.List("", "", 10, 0)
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
	logger := NewLogger(100)

	details := map[string]interface{}{
		"new_master": "db-02",
		"dry_run":    false,
	}

	id := logger.LogAction("failover", "prod", "db-01", details)
	logger.MarkActionComplete(id, "success", "")

	entries := logger.List("", "failover", 10, 0)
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
	logger := NewLogger(100)

	logger.LogQuery("prod", "db-01", "SELECT 1", false)
	logger.LogQuery("staging", "db-01", "SELECT 2", false)
	logger.LogQuery("prod", "db-02", "SELECT 3", false)

	prodEntries := logger.List("prod", "", 10, 0)
	if len(prodEntries) != 2 {
		t.Fatalf("expected 2 prod entries, got %d", len(prodEntries))
	}

	stagingEntries := logger.List("staging", "", 10, 0)
	if len(stagingEntries) != 1 {
		t.Fatalf("expected 1 staging entry, got %d", len(stagingEntries))
	}
}

func TestMaxSize(t *testing.T) {
	logger := NewLogger(5)

	// Add 10 entries, should only keep last 5
	for i := 0; i < 10; i++ {
		logger.LogQuery("prod", "db-01", "SELECT", false)
		time.Sleep(time.Millisecond)
	}

	entries := logger.List("", "", 100, 0)
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries (max size), got %d", len(entries))
	}
}

func TestPagination(t *testing.T) {
	logger := NewLogger(1000)

	// Add 15 entries
	for i := 0; i < 15; i++ {
		logger.LogQuery("prod", "db-01", "SELECT", false)
	}

	// Test limit
	entries := logger.List("", "", 5, 0)
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries with limit 5, got %d", len(entries))
	}

	// Test offset
	entries = logger.List("", "", 5, 10)
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries at offset 10, got %d", len(entries))
	}

	// Test offset beyond range
	entries = logger.List("", "", 5, 100)
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries at offset 100, got %d", len(entries))
	}
}
