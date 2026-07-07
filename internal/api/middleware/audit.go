package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/audit"
)

// auditCtxKey is the unexported context key for the per-request AuditContext.
type auditCtxKey struct{}

// AuditContext allows handlers to enrich the audit entry that the middleware
// will finalise and write when the handler returns.
type AuditContext struct {
	mu       sync.Mutex
	action   string
	username string // handler override (e.g. Login sets attempted username)
	details  map[string]interface{}
}

// Set adds a key/value pair to the audit Details map.
func (a *AuditContext) Set(key string, val interface{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.details == nil {
		a.details = make(map[string]interface{})
	}
	a.details[key] = val
}

// SetAction overrides the action label derived by the middleware.
func (a *AuditContext) SetAction(action string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.action = action
}

// SetUsername lets a handler (e.g. Login) set the username for the audit
// entry when the request is unauthenticated (no user in context yet).
func (a *AuditContext) SetUsername(username string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.username = username
}

// GetAuditCtx retrieves the AuditContext from the request context.
// Returns nil when the audit middleware is not in the chain.
func GetAuditCtx(ctx context.Context) *AuditContext {
	v, _ := ctx.Value(auditCtxKey{}).(*AuditContext)
	return v
}

func withAuditCtx(r *http.Request, ac *AuditContext) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), auditCtxKey{}, ac))
}

// statusCaptureWriter wraps http.ResponseWriter to record the response status code.
type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusCaptureWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// AuditMiddleware captures every request passing through the /api/v1 subrouter
// and writes a structured audit entry to the logger. It runs AFTER the
// Authenticator middleware so the user is available in context.
//
// Handlers may enrich the entry via GetAuditCtx(r.Context()).
func AuditMiddleware(logger *audit.Logger, logReads bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip GET/HEAD/OPTIONS when logReads is disabled.
			if !logReads && isReadMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			ac := &AuditContext{}
			r = withAuditCtx(r, ac)

			scw := &statusCaptureWriter{ResponseWriter: w, status: 0}
			next.ServeHTTP(scw, r)

			status := scw.status
			if status == 0 {
				status = http.StatusOK
			}

			// Derive username: prefer the authenticated user, fall back to the
			// handler-set override (login attempts, etc.).
			username := ""
			if u := GetUser(r); u != nil {
				username = u.Username
			}
			ac.mu.Lock()
			if username == "" && ac.username != "" {
				username = ac.username
			}
			action := deriveAction(r, ac.action)
			details := ac.details
			ac.mu.Unlock()

			cluster := chi.URLParam(r, "cluster")
			node := chi.URLParam(r, "hostname")
			reqID := chimiddleware.GetReqID(r.Context())

			result := "success"
			if status >= 400 {
				result = "error"
			}

			logger.Log(audit.Entry{
				Timestamp:  start,
				Username:   username,
				IPAddress:  realIP(r),
				HTTPMethod: r.Method,
				APIPath:    r.URL.Path,
				Action:     action,
				Cluster:    cluster,
				Node:       node,
				Details:    details,
				Result:     result,
				StatusCode: status,
				DurationMS: time.Since(start).Milliseconds(),
				RequestID:  reqID,
			})
		})
	}
}

// deriveAction maps method+path to a human-readable action label.
// If the handler set an explicit action via SetAction, that wins.
func deriveAction(r *http.Request, override string) string {
	if override != "" {
		return override
	}
	path := r.URL.Path
	method := r.Method

	// Auth endpoints.
	switch {
	case method == http.MethodPost && strings.HasSuffix(path, "/auth/login"):
		return "auth.login"
	case method == http.MethodPost && strings.HasSuffix(path, "/auth/logout"):
		return "auth.logout"
	case method == http.MethodPost && strings.HasSuffix(path, "/auth/refresh"):
		return "auth.refresh"
	case method == http.MethodPut && strings.HasSuffix(path, "/me/password"):
		return "auth.change_password"
	}

	// Admin user accounts.
	switch {
	case method == http.MethodGet && strings.Contains(path, "/admin/users"):
		return "account.list"
	case method == http.MethodPost && strings.Contains(path, "/admin/users"):
		return "account.create"
	case method == http.MethodPut && strings.Contains(path, "/admin/users/"):
		return "account.update"
	case method == http.MethodDelete && strings.Contains(path, "/admin/users/"):
		return "account.delete"
	case method == http.MethodPost && strings.Contains(path, "/reset-password"):
		return "account.reset_password"
	}

	// Cluster admin.
	switch {
	case method == http.MethodPost && strings.HasSuffix(path, "/clusters"):
		return "cluster.create"
	case method == http.MethodPut && strings.Contains(path, "/clusters/") && !strings.Contains(path, "/nodes") && !strings.Contains(path, "/replication") && !strings.Contains(path, "/credentials"):
		return "cluster.update"
	case method == http.MethodDelete && strings.Contains(path, "/clusters/") && !strings.Contains(path, "/nodes") && !strings.Contains(path, "/users"):
		return "cluster.delete"
	}

	// Nodes.
	switch {
	case method == http.MethodPost && strings.HasSuffix(path, "/nodes"):
		return "node.add"
	case method == http.MethodPut && strings.Contains(path, "/nodes/") && !strings.Contains(path, "/variables") && !strings.Contains(path, "/action") && !strings.Contains(path, "/query"):
		return "node.update"
	case method == http.MethodDelete && strings.Contains(path, "/nodes/"):
		return "node.delete"
	case method == http.MethodPost && strings.HasSuffix(path, "/action"):
		return "node.action"
	case method == http.MethodPost && strings.Contains(path, "/variables"):
		return "node.set_variable"
	}

	// Credentials.
	if strings.HasSuffix(path, "/credentials") {
		return "cluster.set_credentials"
	}

	// Query execution.
	if strings.HasSuffix(path, "/query") {
		return "query.execute"
	}

	// Replication.
	switch {
	case strings.HasSuffix(path, "/change-master"):
		return "replication.change_master"
	case strings.HasSuffix(path, "/change-master/dry-run"):
		return "replication.change_master_dry_run"
	case strings.HasSuffix(path, "/replication/delay"):
		return "replication.set_delay"
	case strings.HasSuffix(path, "/replication/stop"):
		return "replication.stop"
	case strings.HasSuffix(path, "/replication/start"):
		return "replication.start"
	}

	// MySQL users.
	switch {
	case method == http.MethodPost && strings.Contains(path, "/clusters/") && strings.HasSuffix(path, "/users"):
		return "mysql_user.create"
	case method == http.MethodDelete && strings.Contains(path, "/users/") && !strings.Contains(path, "/grants"):
		return "mysql_user.drop"
	case method == http.MethodPost && strings.HasSuffix(path, "/grants"):
		return "mysql_user.grant"
	case method == http.MethodDelete && strings.HasSuffix(path, "/grants"):
		return "mysql_user.revoke"
	case method == http.MethodPut && strings.HasSuffix(path, "/password") && strings.Contains(path, "/users/"):
		return "mysql_user.change_password"
	case method == http.MethodPut && strings.HasSuffix(path, "/lock"):
		return "mysql_user.lock"
	case method == http.MethodPut && strings.HasSuffix(path, "/limits"):
		return "mysql_user.set_limits"
	case method == http.MethodPut && strings.Contains(path, "/users/") && !strings.Contains(path, "/password") && !strings.Contains(path, "/lock") && !strings.Contains(path, "/limits"):
		return "mysql_user.rename"
	}

	// Process.
	if strings.HasSuffix(path, "/kill") {
		return "process.kill"
	}

	// Schema snapshots.
	if strings.HasSuffix(path, "/snapshot") {
		return "schema.snapshot"
	}

	// Slow-query snapshot.
	if method == http.MethodPost && strings.HasSuffix(path, "/slow-queries/snapshot") {
		return "slow_query.snapshot"
	}

	// Settings.
	switch {
	case method == http.MethodPut && strings.Contains(path, "/settings/pmm"):
		return "settings.update_pmm"
	case method == http.MethodPut && strings.Contains(path, "/settings/advisor"):
		return "settings.update_advisor"
	case method == http.MethodPut && strings.Contains(path, "/settings/modules"):
		return "settings.update_modules"
	case method == http.MethodPost && strings.Contains(path, "/settings/pmm/test"):
		return "settings.test_pmm"
	}

	// Jobs.
	switch {
	case method == http.MethodPost && strings.HasSuffix(path, "/run"):
		return "job.trigger"
	case method == http.MethodDelete && strings.Contains(path, "/jobs/"):
		return "job.delete"
	case method == http.MethodDelete && strings.HasSuffix(path, "/jobs"):
		return "job.purge"
	case method == http.MethodPut && strings.Contains(path, "/tasks/"):
		return "job.update_task"
	}

	// Fallback: METHOD path
	return strings.ToLower(method) + "." + pathSummary(path)
}

// pathSummary reduces a path like /api/v1/clusters/foo/nodes/bar to "clusters.nodes".
func pathSummary(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var segments []string
	for _, p := range parts {
		// Skip empty, version prefix, and likely ID-like segments.
		if p == "" || p == "api" || p == "v1" {
			continue
		}
		// Skip UUIDs and segments that look like identifiers (contain dots, dashes in middle).
		if len(p) > 16 && strings.ContainsAny(p, "-") {
			continue
		}
		segments = append(segments, p)
	}
	if len(segments) == 0 {
		return "unknown"
	}
	if len(segments) > 3 {
		segments = segments[:3]
	}
	return strings.Join(segments, ".")
}

// normalizeLoopback converts the IPv6 loopback ::1 to its IPv4 equivalent
// so audit logs show 127.0.0.1 for local connections on dual-stack hosts.
func normalizeLoopback(ip string) string {
	if ip == "::1" {
		return "127.0.0.1"
	}
	return ip
}

// realIP returns the best-guess client IP, honouring standard proxy headers.
func realIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the leftmost (original client) address.
		if idx := strings.Index(xff, ","); idx != -1 {
			return normalizeLoopback(strings.TrimSpace(xff[:idx]))
		}
		return normalizeLoopback(strings.TrimSpace(xff))
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return normalizeLoopback(strings.TrimSpace(xri))
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return normalizeLoopback(r.RemoteAddr)
	}
	return normalizeLoopback(host)
}

func isReadMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}
