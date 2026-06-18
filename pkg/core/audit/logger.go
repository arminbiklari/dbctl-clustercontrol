package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Entry represents an audit log entry.
type Entry struct {
	ID         string                 `json:"id"`
	Timestamp  time.Time              `json:"timestamp"`
	Username   string                 `json:"user"`
	IPAddress  string                 `json:"ip_address"`
	HTTPMethod string                 `json:"http_method"`
	APIPath    string                 `json:"api_path"`
	Action     string                 `json:"action"`
	Cluster    string                 `json:"cluster"`
	Node       string                 `json:"node,omitempty"`
	Details    map[string]interface{} `json:"details,omitempty"`
	Result     string                 `json:"result"`
	Error      string                 `json:"error,omitempty"`
	StatusCode int                    `json:"status_code"`
	DurationMS int64                  `json:"duration_ms"`
	RequestID  string                 `json:"request_id"`
}

// ListFilters holds parameters for querying audit entries.
type ListFilters struct {
	Cluster   string
	Action    string
	Username  string
	Result    string
	IPAddress string
	Since     *time.Time
	Until     *time.Time
	Limit     int
	Offset    int
}

// Logger persists audit entries to PostgreSQL (primary) with an in-memory
// fallback ring buffer for the memory-only mode (db == nil).
type Logger struct {
	mu      sync.RWMutex
	entries []Entry
	maxSize int
	db      *pgxpool.Pool  // nil = memory-only mode
	log     *logger.Logger // nil = errors silently dropped (tests)
}

// NewLogger creates a new audit logger. Pass a non-nil pool to enable
// PostgreSQL persistence; pass nil to run in memory-only mode (entries are
// lost on restart). lg routes DB-write failures to the structured app log so
// they are visible — pass nil only in tests.
func NewLogger(maxSize int, db *pgxpool.Pool, lg *logger.Logger) *Logger {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &Logger{
		entries: make([]Entry, 0, min(maxSize, 1000)),
		maxSize: maxSize,
		db:      db,
		log:     lg,
	}
}

// logErr reports an audit persistence failure to the structured log when one is
// configured. Audit failures are never fatal to the request path.
func (l *Logger) logErr(err error, msg string, id, action string) {
	if l.log == nil {
		return
	}
	l.log.Error().Err(err).Str("audit_id", id).Str("action", action).Msg(msg)
}

// Log writes a complete entry. This is the primary write path used by the
// audit middleware. For backward-compat use LogQuery / LogAction instead.
func (l *Logger) Log(entry Entry) {
	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now()
	}

	l.appendMemory(entry)

	if l.db != nil {
		go l.writeToDB(entry)
	}
}

func (l *Logger) appendMemory(entry Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
	if len(l.entries) > l.maxSize {
		l.entries = l.entries[len(l.entries)-l.maxSize:]
	}
}

func (l *Logger) writeToDB(entry Entry) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// The id column is PostgreSQL uuid. pgx's default UUIDCodec encodes a
	// uuid.UUID/[16]byte but NOT a plain Go string, so pass the parsed value.
	idVal, perr := uuid.Parse(entry.ID)
	if perr != nil {
		l.logErr(perr, "audit DB write skipped: invalid uuid", entry.ID, entry.Action)
		return
	}

	// Encode details as a JSON string and cast to JSONB in SQL.
	// Passing []byte to pgx would be treated as bytea — use string + explicit cast instead.
	detailsJSON, err := json.Marshal(entry.Details)
	if err != nil {
		detailsJSON = []byte("null")
	}
	detailsStr := string(detailsJSON)

	_, err = l.db.Exec(ctx, `
		INSERT INTO audit_log
			(id, timestamp, username, ip_address, http_method, api_path, action,
			 cluster, node, details, result, error, status_code, duration_ms, request_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15)
		ON CONFLICT (id) DO UPDATE SET
			result      = EXCLUDED.result,
			error       = EXCLUDED.error,
			status_code = EXCLUDED.status_code,
			duration_ms = EXCLUDED.duration_ms`,
		idVal, entry.Timestamp, entry.Username, entry.IPAddress,
		entry.HTTPMethod, entry.APIPath, entry.Action,
		entry.Cluster, entry.Node, detailsStr,
		entry.Result, entry.Error, entry.StatusCode,
		entry.DurationMS, entry.RequestID,
	)
	if err != nil {
		l.logErr(err, "audit DB write failed", entry.ID, entry.Action)
	}
}

// LogQuery logs a query execution start and returns an audit ID.
// Deprecated: prefer injecting details via AuditContext in middleware.
func (l *Logger) LogQuery(username, cluster, node, query string, isWhitelist bool) string {
	id := uuid.New().String()
	entry := Entry{
		ID:        id,
		Timestamp: time.Now(),
		Username:  username,
		Action:    "query.execute",
		Cluster:   cluster,
		Node:      node,
		Details: map[string]interface{}{
			"query":        query,
			"is_whitelist": isWhitelist,
		},
		Result: "pending",
	}
	l.appendMemory(entry)
	if l.db != nil {
		go l.writeToDB(entry)
	}
	return id
}

// LogQueryResult finalises a query audit entry with its result.
func (l *Logger) LogQueryResult(id, result, errMsg string) {
	l.updateResult(id, result, errMsg)
	if l.db != nil {
		go l.updateResultInDB(id, result, errMsg)
	}
}

// LogAction logs a cluster action and returns an audit ID.
// Deprecated: prefer injecting details via AuditContext in middleware.
func (l *Logger) LogAction(action, username, cluster, node string, details map[string]interface{}) string {
	id := uuid.New().String()
	entry := Entry{
		ID:        id,
		Timestamp: time.Now(),
		Username:  username,
		Action:    action,
		Cluster:   cluster,
		Node:      node,
		Details:   details,
		Result:    "pending",
	}
	l.appendMemory(entry)
	if l.db != nil {
		go l.writeToDB(entry)
	}
	return id
}

// MarkActionComplete finalises an action audit entry.
func (l *Logger) MarkActionComplete(id, result, errMsg string) {
	l.updateResult(id, result, errMsg)
	if l.db != nil {
		go l.updateResultInDB(id, result, errMsg)
	}
}

func (l *Logger) updateResult(id, result, errMsg string) {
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

func (l *Logger) updateResultInDB(id, result, errMsg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	idVal, perr := uuid.Parse(id)
	if perr != nil {
		l.logErr(perr, "audit DB update skipped: invalid uuid", id, "")
		return
	}
	if _, err := l.db.Exec(ctx,
		`UPDATE audit_log SET result=$1, error=$2 WHERE id=$3`,
		result, errMsg, idVal); err != nil {
		l.logErr(err, "audit DB update failed", id, "")
	}
}

// List returns audit entries matching filters along with the total count.
// When a db pool is available it queries PostgreSQL; on DB error it falls back
// to the in-memory ring buffer so the UI always shows something.
func (l *Logger) List(filters ListFilters) ([]Entry, int, error) {
	if l.db != nil {
		entries, total, err := l.listFromDB(filters)
		if err != nil {
			l.logErr(err, "audit DB list failed, falling back to memory", "", "")
			return l.listFromMemory(filters)
		}
		return entries, total, nil
	}
	return l.listFromMemory(filters)
}

func (l *Logger) listFromMemory(f ListFilters) ([]Entry, int, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	l.mu.RLock()
	defer l.mu.RUnlock()

	var filtered []Entry
	for i := len(l.entries) - 1; i >= 0; i-- {
		e := l.entries[i]
		if f.Cluster != "" && e.Cluster != f.Cluster {
			continue
		}
		if f.Action != "" && e.Action != f.Action {
			continue
		}
		if f.Username != "" && !strings.Contains(strings.ToLower(e.Username), strings.ToLower(f.Username)) {
			continue
		}
		if f.Result != "" && e.Result != f.Result {
			continue
		}
		if f.IPAddress != "" && !strings.Contains(e.IPAddress, f.IPAddress) {
			continue
		}
		if f.Since != nil && e.Timestamp.Before(*f.Since) {
			continue
		}
		if f.Until != nil && e.Timestamp.After(*f.Until) {
			continue
		}
		filtered = append(filtered, e)
	}

	total := len(filtered)
	if f.Offset >= total {
		return []Entry{}, total, nil
	}
	end := f.Offset + f.Limit
	if end > total {
		end = total
	}
	return filtered[f.Offset:end], total, nil
}

func (l *Logger) listFromDB(f ListFilters) ([]Entry, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}

	// Build WHERE clauses dynamically.
	var conds []string
	var args []interface{}
	argN := 1

	if f.Cluster != "" {
		conds = append(conds, fmt.Sprintf("cluster = $%d", argN))
		args = append(args, f.Cluster)
		argN++
	}
	if f.Action != "" {
		conds = append(conds, fmt.Sprintf("action ILIKE $%d", argN))
		args = append(args, "%"+f.Action+"%")
		argN++
	}
	if f.Username != "" {
		conds = append(conds, fmt.Sprintf("username ILIKE $%d", argN))
		args = append(args, "%"+f.Username+"%")
		argN++
	}
	if f.Result != "" {
		conds = append(conds, fmt.Sprintf("result = $%d", argN))
		args = append(args, f.Result)
		argN++
	}
	if f.IPAddress != "" {
		conds = append(conds, fmt.Sprintf("ip_address LIKE $%d", argN))
		args = append(args, "%"+f.IPAddress+"%")
		argN++
	}
	if f.Since != nil {
		conds = append(conds, fmt.Sprintf("timestamp >= $%d", argN))
		args = append(args, *f.Since)
		argN++
	}
	if f.Until != nil {
		conds = append(conds, fmt.Sprintf("timestamp <= $%d", argN))
		args = append(args, *f.Until)
		argN++
	}

	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	// Total count.
	var total int
	countQ := "SELECT COUNT(*) FROM audit_log " + where
	if err := l.db.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("audit count: %w", err)
	}

	// Paginated rows. id::text so the uuid column scans cleanly into a Go string.
	dataQ := fmt.Sprintf(`
		SELECT id::text, timestamp, username, ip_address, http_method, api_path, action,
		       cluster, node, details, result, error, status_code, duration_ms, request_id
		FROM audit_log %s
		ORDER BY timestamp DESC
		LIMIT $%d OFFSET $%d`, where, argN, argN+1)
	args = append(args, limit, f.Offset)

	rows, err := l.db.Query(ctx, dataQ, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("audit query: %w", err)
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var e Entry
		var detailsRaw []byte
		if err := rows.Scan(
			&e.ID, &e.Timestamp, &e.Username, &e.IPAddress, &e.HTTPMethod,
			&e.APIPath, &e.Action, &e.Cluster, &e.Node, &detailsRaw,
			&e.Result, &e.Error, &e.StatusCode, &e.DurationMS, &e.RequestID,
		); err != nil {
			return nil, 0, fmt.Errorf("audit scan: %w", err)
		}
		if len(detailsRaw) > 0 {
			_ = json.Unmarshal(detailsRaw, &e.Details)
		}
		entries = append(entries, e)
	}
	return entries, total, rows.Err()
}

// Cleanup deletes audit entries older than retentionDays days.
func (l *Logger) Cleanup(retentionDays int) error {
	if l.db == nil || retentionDays <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	_, err := l.db.Exec(ctx, `DELETE FROM audit_log WHERE timestamp < $1`, cutoff)
	return err
}

// String implements Stringer. User-influenced fields are sanitized against
// log-injection (CWE-117).
func (e Entry) String() string {
	return fmt.Sprintf(
		"[%s] %s %s@%s - %s %s (result: %s)",
		e.Timestamp.Format(time.RFC3339),
		sanitize(e.HTTPMethod),
		sanitize(e.Username),
		sanitize(e.Cluster),
		sanitize(e.Action),
		sanitize(e.APIPath),
		sanitize(e.Result),
	)
}

func sanitize(s string) string {
	r := strings.NewReplacer("\n", "\\n", "\r", "\\r", "\t", "\\t")
	return r.Replace(s)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
