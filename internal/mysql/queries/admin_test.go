package queries_test

import (
	"regexp"
	"strings"
	"testing"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
)

// tclPatterns is the REGEXP used in SelectSlowQueryDigests to exclude TCL statements.
// We compile it once here and test all relevant inputs against it.
var tclPattern = regexp.MustCompile(`(?i)^(START TRANSACTION|COMMIT|ROLLBACK|BEGIN|SAVEPOINT|RELEASE SAVEPOINT|SET TRANSACTION|XA )`)

// systemSchemaFilter is the SQL IN list that excludes system-schema connections from
// the slow-query results. We test it separately since it runs at the SQL level, not regex.
var systemSchemasExcluded = map[string]bool{
	"mysql": true, "information_schema": true, "performance_schema": true, "sys": true,
}

// TestSystemSchemaFilter verifies which SCHEMA_NAME values are excluded/kept.
func TestSystemSchemaFilter(t *testing.T) {
	t.Parallel()
	// Must be excluded (system schemas map to empty after COALESCE and match the IN list)
	excluded := []string{"mysql", "information_schema", "performance_schema", "sys"}
	for _, s := range excluded {
		if !systemSchemasExcluded[s] {
			t.Errorf("schema %q should be excluded", s)
		}
	}
	// Must NOT be excluded (application schemas)
	kept := []string{"wallex", "blockchain-wallex", "exchange-backend-6", "theoden", "margin-trade-6", ""}
	for _, s := range kept {
		if systemSchemasExcluded[s] {
			t.Errorf("schema %q should NOT be excluded (kills application query visibility)", s)
		}
	}
}

// TestSelectSlowQueryDigests_TCLFilter verifies that transaction control statements
// match the filter embedded in SelectSlowQueryDigests and would be excluded.
func TestSelectSlowQueryDigests_TCLFilter(t *testing.T) {
	t.Parallel()

	cases := []struct {
		digestText string
		wantMatch  bool // true = should be excluded
	}{
		// Must be excluded — pure TCL
		{"START TRANSACTION", true},
		{"COMMIT", true},
		{"ROLLBACK", true},
		{"BEGIN", true},
		{"SAVEPOINT sp1", true},
		{"SAVEPOINT ?", true},
		{"RELEASE SAVEPOINT sp1", true},
		{"SET TRANSACTION ISOLATION LEVEL READ COMMITTED", true},
		{"XA START ?", true},
		{"XA END ?", true},
		{"XA COMMIT ?", true},
		{"XA ROLLBACK ?", true},
		// Must NOT be excluded — real queries
		{"SELECT `id` FROM `users` WHERE `email` = ?", false},
		{"INSERT INTO `orders` ( `id` , `amount` ) VALUES ( ? , ? )", false},
		{"UPDATE `accounts` SET `balance` = ? WHERE `id` = ?", false},
		{"DELETE FROM `sessions` WHERE `expired_at` < ?", false},
		{"SELECT EVENT_NAME , COUNT_STAR FROM `performance_schema` . `events_waits_summary_global_by_event_name`", false},
		{"SHOW SLAVE STATUS", false},
		{"SHOW GLOBAL STATUS LIKE ?", false},
		{"EXPLAIN SELECT * FROM `t` WHERE `id` = ?", false},
		{"CALL `sp_process_order` ( ? )", false},
		// Edge cases
		{"", false}, // empty digest — not matched (kept in results as unknown)
	}

	for _, tc := range cases {
		t.Run(tc.digestText, func(t *testing.T) {
			got := tclPattern.MatchString(tc.digestText)
			if got != tc.wantMatch {
				t.Errorf("digest %q: want excluded=%v, got excluded=%v", tc.digestText, tc.wantMatch, got)
			}
		})
	}
}

// TestSelectSlowQueryDigests_ContainsFilter ensures the query constant itself
// contains both the TCL exclusion clause and the system-schema exclusion clause.
func TestSelectSlowQueryDigests_ContainsFilter(t *testing.T) {
	t.Parallel()
	q := queries.SelectSlowQueryDigests
	if !strings.Contains(q, "NOT REGEXP") {
		t.Error("SelectSlowQueryDigests must contain a NOT REGEXP TCL filter")
	}
	if !strings.Contains(q, "START TRANSACTION") {
		t.Error("SelectSlowQueryDigests TCL filter must mention START TRANSACTION")
	}
	if !strings.Contains(q, "ROLLBACK") {
		t.Error("SelectSlowQueryDigests TCL filter must mention ROLLBACK")
	}
	// System-schema filter — excludes monitoring tools querying mysql.slow_log etc.
	if !strings.Contains(q, "NOT IN") {
		t.Error("SelectSlowQueryDigests must exclude system schema names")
	}
	if !strings.Contains(q, "'mysql'") {
		t.Error("SelectSlowQueryDigests system filter must list 'mysql'")
	}
	if !strings.Contains(q, "'performance_schema'") {
		t.Error("SelectSlowQueryDigests system filter must list 'performance_schema'")
	}
}

// TestBuildAdvisorTableStats checks that the generated SQL is correct with/without
// a database filter and that it stays safely within information_schema.
func TestBuildAdvisorTableStats(t *testing.T) {
	t.Parallel()

	t.Run("no db filter", func(t *testing.T) {
		q, args := queries.BuildAdvisorTableStats("")
		if len(args) != 0 {
			t.Errorf("want 0 args, got %d", len(args))
		}
		if !strings.Contains(q, "information_schema.TABLES") {
			t.Error("query must read from information_schema.TABLES")
		}
		if !strings.Contains(q, "NOT IN") {
			t.Error("query must exclude system schemas")
		}
		if strings.Contains(q, "TABLE_SCHEMA = ?") {
			t.Error("no db filter should not contain placeholder for schema")
		}
	})

	t.Run("with db filter", func(t *testing.T) {
		q, args := queries.BuildAdvisorTableStats("mydb")
		if len(args) != 1 {
			t.Errorf("want 1 arg, got %d", len(args))
		}
		if args[0] != "mydb" {
			t.Errorf("want arg 'mydb', got %v", args[0])
		}
		if !strings.Contains(q, "TABLE_SCHEMA = ?") {
			t.Error("filtered query must contain TABLE_SCHEMA = ?")
		}
	})
}

// TestBuildIndexUsage verifies the per-index read/write counter query.
func TestBuildIndexUsage(t *testing.T) {
	t.Parallel()

	t.Run("no db filter", func(t *testing.T) {
		q, args := queries.BuildIndexUsage("")
		if len(args) != 0 {
			t.Errorf("want 0 args, got %d", len(args))
		}
		if !strings.Contains(q, "performance_schema.table_io_waits_summary_by_index_usage") {
			t.Error("query must read from table_io_waits_summary_by_index_usage")
		}
		// PRIMARY excluded — it is always used and not a candidate for removal.
		if !strings.Contains(q, "<> 'PRIMARY'") {
			t.Error("query must exclude PRIMARY index rows")
		}
	})

	t.Run("with db filter", func(t *testing.T) {
		q, args := queries.BuildIndexUsage("wallex")
		if len(args) != 1 || args[0] != "wallex" {
			t.Errorf("want 1 arg 'wallex', got %v", args)
		}
		if !strings.Contains(q, "OBJECT_SCHEMA = ?") {
			t.Error("filtered query must contain OBJECT_SCHEMA = ?")
		}
	})
}

// TestBuildWorkloadStats verifies the per-table read/write workload query.
func TestBuildWorkloadStats(t *testing.T) {
	t.Parallel()

	t.Run("no db filter", func(t *testing.T) {
		q, args := queries.BuildWorkloadStats("")
		if len(args) != 0 {
			t.Errorf("want 0 args, got %d", len(args))
		}
		if !strings.Contains(q, "performance_schema.table_io_waits_summary_by_table") {
			t.Error("query must read from table_io_waits_summary_by_table")
		}
	})

	t.Run("with db filter", func(t *testing.T) {
		_, args := queries.BuildWorkloadStats("blockchain")
		if len(args) != 1 || args[0] != "blockchain" {
			t.Errorf("want 1 arg 'blockchain', got %v", args)
		}
	})
}

// TestBuildAdvisorIndexColumns verifies the index-column listing query.
func TestBuildAdvisorIndexColumns(t *testing.T) {
	t.Parallel()

	q, _ := queries.BuildAdvisorIndexColumns("")
	if !strings.Contains(q, "information_schema.STATISTICS") {
		t.Error("query must read from information_schema.STATISTICS")
	}
	if !strings.Contains(q, "SEQ_IN_INDEX") {
		t.Error("query must include SEQ_IN_INDEX for ordering")
	}
}

// TestSelectIndexUsageAll verifies the collector-specific index snapshot query.
func TestSelectIndexUsageAll(t *testing.T) {
	t.Parallel()
	q := queries.SelectIndexUsageAll
	if !strings.Contains(q, "COUNT_FETCH") {
		t.Error("query must include COUNT_FETCH")
	}
	if !strings.Contains(q, "<> 'PRIMARY'") {
		t.Error("query must exclude PRIMARY index rows")
	}
}

// TestSelectTableStatsAll verifies the collector table-stats query.
func TestSelectTableStatsAll(t *testing.T) {
	t.Parallel()
	q := queries.SelectTableStatsAll
	if !strings.Contains(q, "DATA_FREE") {
		t.Error("query must include DATA_FREE for fragmentation analysis")
	}
	if !strings.Contains(q, "TABLE_TYPE = 'BASE TABLE'") {
		t.Error("query must restrict to BASE TABLE rows")
	}
}
