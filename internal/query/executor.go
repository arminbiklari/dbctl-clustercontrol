package query

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// WhitelistQuery represents a predefined safe query
type WhitelistQuery struct {
	Name        string `json:"name"`
	Query       string `json:"query"`
	Description string `json:"description,omitempty"`
}

// Executor handles remote query execution with safety checks
type Executor struct {
	whitelist        []WhitelistQuery
	dangerousPatterns []*regexp.Regexp
}

// NewExecutor creates a new query executor
func NewExecutor() *Executor {
	exec := &Executor{
		whitelist: getDefaultWhitelist(),
		dangerousPatterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bDROP\b`),
			regexp.MustCompile(`(?i)\bTRUNCATE\b`),
			regexp.MustCompile(`(?i)\bDELETE\s+FROM`),
			regexp.MustCompile(`(?i)\bCREATE\s+USER\b`),
			regexp.MustCompile(`(?i)\bDROP\s+USER\b`),
			regexp.MustCompile(`(?i)\bGRANT\b`),
			regexp.MustCompile(`(?i)\bREVOKE\b`),
			regexp.MustCompile(`(?i)\bALTER\s+(TABLE|DATABASE|USER)\b`),
		},
	}
	return exec
}

// Validate checks if a query is safe to execute
func (e *Executor) Validate(query string) (bool, string) {
	query = strings.TrimSpace(query)

	// Check for dangerous patterns
	for _, pattern := range e.dangerousPatterns {
		if pattern.MatchString(query) {
			return false, "query contains dangerous operations (DROP, TRUNCATE, DELETE, ALTER, etc.)"
		}
	}

	// Check for comment-based bypasses. MySQL supports "--", "/* */" and "#"
	// line comments, all of which can be used to smuggle past prefix checks.
	if strings.Contains(query, "/*") || strings.Contains(query, "--") || strings.Contains(query, "#") {
		return false, "queries with comments are not allowed"
	}

	// Check for multiple statements
	stmts := strings.Split(query, ";")
	validStmts := 0
	for _, stmt := range stmts {
		if strings.TrimSpace(stmt) != "" {
			validStmts++
		}
	}
	if validStmts > 1 {
		return false, "only single statements are allowed"
	}

	// Must be a SELECT, SHOW, or EXPLAIN query for safety
	upperQuery := strings.ToUpper(strings.TrimSpace(query))
	allowedStarters := []string{"SELECT", "SHOW", "EXPLAIN", "DESCRIBE", "DESC"}
	isAllowed := false
	for _, starter := range allowedStarters {
		if strings.HasPrefix(upperQuery, starter) {
			isAllowed = true
			break
		}
	}

	if !isAllowed {
		return false, "only SELECT, SHOW, EXPLAIN, DESCRIBE queries are allowed"
	}

	return true, ""
}

// Execute runs a query on the given connection. Validation is always enforced
// server-side: there is intentionally no caller-supplied flag to bypass the
// safety checks (CWE-284 — that would let any client run DROP/DELETE/etc.).
func (e *Executor) Execute(
	ctx context.Context,
	client *mysqlclient.NodeClient,
	query string,
) ([]map[string]interface{}, []string, error) {
	if query == "" {
		return nil, nil, fmt.Errorf("query cannot be empty")
	}

	// Validate query — mandatory for every execution path.
	if valid, msg := e.Validate(query); !valid {
		return nil, nil, fmt.Errorf("query validation failed: %s", msg)
	}

	// Add LIMIT if not present for SELECT queries
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(query)), "SELECT") {
		if !strings.Contains(strings.ToUpper(query), "LIMIT") {
			query += " LIMIT 1000"
		}
	}

	// Execute with timeout
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		return nil, nil, fmt.Errorf("query execution failed: %w", err)
	}
	defer rows.Close()

	// Get column names
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get columns: %w", err)
	}

	// Fetch all rows
	var results []map[string]interface{}
	for rows.Next() {
		// Create a slice of interface{} to hold column values
		values := make([]interface{}, len(cols))
		valuePtrs := make([]interface{}, len(cols))
		for i := range cols {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return nil, nil, fmt.Errorf("failed to scan row: %w", err)
		}

		// Build map
		entry := make(map[string]interface{})
		for i, col := range cols {
			var v interface{}
			val := values[i]
			b, ok := val.([]byte)
			if ok {
				v = string(b)
			} else {
				v = val
			}
			entry[col] = v
		}
		results = append(results, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("error iterating rows: %w", err)
	}

	return results, cols, nil
}

// GetWhitelist returns the list of predefined safe queries
func (e *Executor) GetWhitelist() []WhitelistQuery {
	return e.whitelist
}

// IsWhitelisted reports whether query exactly matches a predefined whitelist
// entry (after trimming surrounding whitespace). Used to enforce whitelist-only
// execution for schema-restricted principals, where freeform SQL cannot be
// reliably scoped to allowed schemas.
func (e *Executor) IsWhitelisted(query string) bool {
	q := strings.TrimSpace(query)
	for _, w := range e.whitelist {
		if strings.TrimSpace(w.Query) == q {
			return true
		}
	}
	return false
}

// getDefaultWhitelist returns default safe queries
func getDefaultWhitelist() []WhitelistQuery {
	return []WhitelistQuery{
		{
			Name:        "server_status",
			Query:       "SHOW STATUS LIKE '%'",
			Description: "Show all server status variables",
		},
		{
			Name:        "process_list",
			Query:       "SHOW PROCESSLIST",
			Description: "Show current running processes",
		},
		{
			Name:        "slave_status",
			Query:       "SHOW SLAVE STATUS\\G",
			Description: "Show replication slave status",
		},
		{
			Name:        "master_status",
			Query:       "SHOW MASTER STATUS",
			Description: "Show binary log status",
		},
		{
			Name:        "table_size",
			Query:       "SELECT TABLE_SCHEMA, TABLE_NAME, ROUND(DATA_LENGTH/1024/1024, 2) AS size_mb FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA NOT IN ('mysql', 'information_schema', 'performance_schema') ORDER BY DATA_LENGTH DESC LIMIT 20",
			Description: "Show largest tables by size",
		},
		{
			Name:        "slow_queries",
			Query:       "SELECT * FROM mysql.slow_log LIMIT 100",
			Description: "View recent slow queries",
		},
		{
			Name:        "database_list",
			Query:       "SHOW DATABASES",
			Description: "List all databases",
		},
		{
			Name:        "user_privileges",
			Query:       "SELECT user, host FROM mysql.user",
			Description: "List database users",
		},
	}
}
