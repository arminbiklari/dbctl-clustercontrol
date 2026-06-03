package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// TokenVerifier validates an access token and returns its identity claims.
// Implemented by *auth.Service. Kept as an interface so the middleware does not
// hard-depend on the auth package's concrete type and so a future OIDC verifier
// can be swapped in.
type TokenVerifier interface {
	VerifyAccessToken(token string) (role string, clusters []string, subject string, err error)
}

// Authenticator returns middleware that authenticates every /api request via
// either:
//   - Authorization: Bearer <jwt>  — a logged-in dbctl user (role + clusters
//     come from the verified token claims); or
//   - X-API-Key: <key>             — a machine/automation principal that acts
//     as admin over all clusters.
//
// Authentication is mandatory and fails closed: the daemon refuses to start
// without an API key (see cmd/dbctld/app), and unknown credentials get 401.
func Authenticator(apiKey string, verifier TokenVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Public paths: UI static assets, the health probe, and the auth
			// endpoints needed to obtain a token in the first place.
			if isPublicPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// 1) Bearer JWT (interactive users).
			if tok := bearerToken(r); tok != "" && verifier != nil {
				role, clusters, subject, err := verifier.VerifyAccessToken(tok)
				if err != nil {
					unauthorized(w)
					return
				}
				r = WithUser(r, &User{
					Username: subject,
					Role:     Role(role),
					Clusters: clusters,
				})
				next.ServeHTTP(w, r)
				return
			}

			// 2) Static API key (machine clients) → admin over all clusters.
			if key := apiKeyHeader(r); key != "" && apiKey != "" && constantTimeCompare(key, apiKey) {
				r = WithUser(r, &User{
					Username: "api-key",
					Role:     RoleAdmin,
					Clusters: []string{ClusterWildcard},
				})
				next.ServeHTTP(w, r)
				return
			}

			unauthorized(w)
		})
	}
}

// isPublicPath reports whether a path may be reached without authentication.
func isPublicPath(p string) bool {
	switch p {
	case "/",
		"/api/v1/health",
		"/api/v1/auth/login",
		"/api/v1/auth/refresh",
		"/api/v1/auth/logout":
		return true
	}
	// Non-API paths are UI static assets served by the SPA handler.
	return !strings.HasPrefix(p, "/api/")
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

func bearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

func apiKeyHeader(r *http.Request) string {
	return r.Header.Get("X-API-Key")
}

// constantTimeCompare reports whether a and b are equal using the audited
// stdlib constant-time comparison to resist timing attacks (CWE-208).
func constantTimeCompare(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
