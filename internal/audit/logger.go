package audit

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Entry represents an audit log entry
type Entry struct {
	ID        string                 `json:"id"`
	Timestamp time.Time              `json:"timestamp"`
	User      string                 `json:"user"`
	Action    string                 `json:"action"`
	Cluster   string                 `json:"cluster"`
	Node      string                 `json:"node,omitempty"`
	Details   map[string]interface{} `json:"details,omitempty"`
	Result    string                 `json:"result"`
	Error     string                 `json:"error,omitempty"`
}

// Logger is responsible for logging audit events
type Logger struct {
	mu      sync.RWMutex
	entries []Entry
	maxSize int // Maximum number of entries to keep in memory
}

// NewLogger creates a new audit logger
func NewLogger(maxSize int) *Logger {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &Logger{
		entries: make([]Entry, 0, maxSize),
		maxSize: maxSize,
	}
}

// LogQuery logs a query execution request
func (l *Logger) LogQuery(cluster, node, query string, isWhitelist bool) string {
	id := uuid.New().String()

	entry := Entry{
		ID:        id,
		Timestamp: time.Now(),
		User:      "system", // Should come from request context
		Action:    "query",
		Cluster:   cluster,
		Node:      node,
		Details: map[string]interface{}{
			"query":        query,
			"is_whitelist": isWhitelist,
		},
		Result: "pending",
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = append(l.entries, entry)

	// Trim to max size
	if len(l.entries) > l.maxSize {
		l.entries = l.entries[len(l.entries)-l.maxSize:]
	}

	return id
}

// LogQueryResult logs the result of a query execution
func (l *Logger) LogQueryResult(id, result, errMsg string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i := len(l.entries) - 1; i >= 0; i-- {
		if l.entries[i].ID == id {
			l.entries[i].Result = result
			l.entries[i].Error = errMsg
			break
		}
	}
}

// LogAction logs a cluster action (promote, failover, user creation, etc.)
func (l *Logger) LogAction(action, cluster, node string, details map[string]interface{}) string {
	id := uuid.New().String()

	entry := Entry{
		ID:        id,
		Timestamp: time.Now(),
		User:      "system",
		Action:    action,
		Cluster:   cluster,
		Node:      node,
		Details:   details,
		Result:    "pending",
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = append(l.entries, entry)

	if len(l.entries) > l.maxSize {
		l.entries = l.entries[len(l.entries)-l.maxSize:]
	}

	return id
}

// MarkActionComplete marks an action as complete
func (l *Logger) MarkActionComplete(id, result, errMsg string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i := len(l.entries) - 1; i >= 0; i-- {
		if l.entries[i].ID == id {
			l.entries[i].Result = result
			l.entries[i].Error = errMsg
			break
		}
	}
}

// List returns audit log entries matching the filters
func (l *Logger) List(cluster, actionType string, limit, offset int) []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var filtered []Entry

	for _, e := range l.entries {
		if cluster != "" && e.Cluster != cluster {
			continue
		}
		if actionType != "" && e.Action != actionType {
			continue
		}
		filtered = append(filtered, e)
	}

	// Apply offset and limit
	if offset > len(filtered) {
		return []Entry{}
	}

	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}

	return filtered[offset:end]
}

// String implements Stringer interface. User-influenced fields (cluster/node
// names originate from request paths) are sanitized so embedded newlines cannot
// forge additional log lines (CWE-117).
func (e Entry) String() string {
	return fmt.Sprintf(
		"[%s] %s:%s@%s - %s (result: %s)",
		e.Timestamp.Format(time.RFC3339),
		sanitizeLogField(e.User),
		sanitizeLogField(e.Action),
		sanitizeLogField(e.Cluster),
		sanitizeLogField(e.Node),
		sanitizeLogField(e.Result),
	)
}

// sanitizeLogField neutralizes CR/LF and other control characters that could be
// used for log-injection / log-forging.
func sanitizeLogField(s string) string {
	repl := strings.NewReplacer("\n", "\\n", "\r", "\\r", "\t", "\\t")
	return repl.Replace(s)
}
