package query

import (
	"testing"
)

func TestValidateSelect(t *testing.T) {
	executor := NewExecutor()

	tests := []struct {
		query string
		valid bool
		desc  string
	}{
		{"SELECT * FROM users", true, "simple select"},
		{"SELECT * FROM users LIMIT 100", true, "select with limit"},
		{"SHOW DATABASES", true, "show databases"},
		{"SHOW STATUS LIKE 'max%'", true, "show with filter"},
		{"EXPLAIN SELECT * FROM users", true, "explain"},
		{"DESCRIBE users", true, "describe"},
		{"DESC users", true, "desc alias"},
		{"DROP TABLE users", false, "drop table"},
		{"TRUNCATE TABLE users", false, "truncate"},
		{"DELETE FROM users", false, "delete"},
		{"ALTER TABLE users ADD COLUMN x INT", false, "alter table"},
		{"CREATE USER 'test'@'%'", false, "create user"},
		{"GRANT ALL ON *.* TO 'test'@'%'", false, "grant"},
		{"SELECT * /* comment */ FROM users", false, "comment in query"},
		{"SELECT 1; DELETE FROM users", false, "multiple statements"},
	}

	for _, tt := range tests {
		valid, _ := executor.Validate(tt.query)
		if valid != tt.valid {
			t.Errorf("%s: expected valid=%v, got %v", tt.desc, tt.valid, valid)
		}
	}
}

func TestValidateDangerousPatterns(t *testing.T) {
	executor := NewExecutor()

	dangerous := []string{
		"DROP DATABASE mydb",
		"TRUNCATE TABLE users",
		"DELETE FROM users WHERE id = 1",
		"ALTER USER root@localhost",
		"CREATE USER attacker@'%'",
	}

	for _, query := range dangerous {
		valid, msg := executor.Validate(query)
		if valid {
			t.Errorf("expected %q to be invalid, but was valid", query)
		}
		if msg == "" {
			t.Errorf("expected error message for %q", query)
		}
	}
}

func TestValidateComments(t *testing.T) {
	executor := NewExecutor()

	// Block comments
	queries := []string{
		"SELECT * FROM users /* hidden: DROP TABLE users */",
		"SELECT 1; -- DROP TABLE users",
		"SELECT * FROM /* comment */ users",
		"SELECT * FROM users # hidden mysql comment",
	}

	for _, q := range queries {
		valid, _ := executor.Validate(q)
		if valid {
			t.Errorf("expected %q to be invalid (contains comment)", q)
		}
	}
}

func TestValidateMultipleStatements(t *testing.T) {
	executor := NewExecutor()

	valid, _ := executor.Validate("SELECT 1; SELECT 2")
	if valid {
		t.Error("expected multiple statements to be invalid")
	}

	valid, _ = executor.Validate("SELECT 1; ")
	if !valid {
		t.Error("expected trailing semicolon to be valid")
	}
}

func TestGetWhitelist(t *testing.T) {
	executor := NewExecutor()
	whitelist := executor.GetWhitelist()

	if len(whitelist) == 0 {
		t.Fatal("expected non-empty whitelist")
	}

	// Check required safe queries are present
	queries := make(map[string]bool)
	for _, q := range whitelist {
		queries[q.Name] = true
	}

	required := []string{"server_status", "process_list", "database_list"}
	for _, name := range required {
		if !queries[name] {
			t.Errorf("expected whitelist to contain %s", name)
		}
	}
}

func TestValidateAllowsReadOnlyQueries(t *testing.T) {
	executor := NewExecutor()

	readOnly := []string{
		"SELECT * FROM table",
		"SHOW PROCESSLIST",
		"SHOW TABLES",
		"SHOW VARIABLES",
		"EXPLAIN SELECT * FROM users",
	}

	for _, q := range readOnly {
		valid, _ := executor.Validate(q)
		if !valid {
			t.Errorf("expected %q to be valid", q)
		}
	}
}

func TestValidateAutoLimitAddition(t *testing.T) {
	executor := NewExecutor()

	// Validate should not modify query in place,
	// but in Execute method, LIMIT should be added
	query := "SELECT * FROM users"
	valid, _ := executor.Validate(query)
	if !valid {
		t.Errorf("expected %q to be valid", query)
	}
}
