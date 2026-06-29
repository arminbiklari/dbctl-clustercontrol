package middleware

import (
	"encoding/json"
	"net/http"
	"strings"
)

// WriteModeGate returns a middleware that rejects non-GET/HEAD requests with 403
// when write mode is disabled. Auth and panel-admin paths are always allowed.
// Mount once on the /api/v1 router group.
func WriteModeGate(enabled bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if enabled {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			p := r.URL.Path
			// Auth operations and panel-user/team management are not MySQL write ops.
			if strings.Contains(p, "/auth/") || strings.Contains(p, "/admin/") {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
				"error":      "server is running in read-only mode; write operations are disabled",
				"write_mode": false,
			})
		})
	}
}
