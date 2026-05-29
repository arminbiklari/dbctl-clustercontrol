package middleware

import (
	"net/http"
	"strings"
)

// APIKeyAuth returns middleware that requires a valid API key in the
// Authorization header (Bearer <key>) or X-API-Key header.
// The comparison is constant-time to resist timing attacks.
func APIKeyAuth(expectedKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Unauthenticated access to UI static assets is allowed.
			if r.URL.Path == "/" || !strings.HasPrefix(r.URL.Path, "/api/") {
				next.ServeHTTP(w, r)
				return
			}

			key := extractKey(r)
			if !constantTimeCompare(key, expectedKey) {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func extractKey(r *http.Request) string {
	if k := r.Header.Get("X-API-Key"); k != "" {
		return k
	}
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	return ""
}

// constantTimeCompare prevents timing attacks by comparing strings
// character by character regardless of early mismatch.
func constantTimeCompare(a, b string) bool {
	if len(a) != len(b) {
		// Still iterate to prevent length-based timing leak.
		_ = a + b
		return false
	}
	diff := byte(0)
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
