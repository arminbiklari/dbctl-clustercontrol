package middleware

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
)

// Role represents user authorization level
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
	RoleDBA      Role = "dba"
)

// ClusterWildcard in a user's Clusters list grants access to every cluster.
const ClusterWildcard = "*"

// User holds authentication and authorization info
type User struct {
	Username string
	Role     Role
	Clusters []string // List of cluster names this user can access
}

// CanAccessCluster reports whether the user's ACL grants access to the named
// cluster. A "*" entry (ClusterWildcard) grants access to every cluster.
func (u *User) CanAccessCluster(name string) bool {
	for _, c := range u.Clusters {
		if c == ClusterWildcard || c == name {
			return true
		}
	}
	return false
}

// RBACMiddleware enforces role-based access control
func RBACMiddleware(allowedRoles ...Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Get user from context (set by auth middleware)
			user, ok := r.Context().Value("user").(*User)
			if !ok || user == nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			// Check if user role is allowed
			allowed := false
			for _, role := range allowedRoles {
				if user.Role == role {
					allowed = true
					break
				}
			}

			if !allowed {
				http.Error(w, "forbidden: insufficient permissions", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// ClusterAccessMiddleware verifies cluster access
func ClusterAccessMiddleware(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := r.Context().Value("user").(*User)
			if !ok || user == nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			// Get cluster name from the chi route param (pattern /clusters/{cluster}/...).
			// chi populates its own RouteContext, not the stdlib r.PathValue, so the
			// param must be read via chi.URLParam.
			clusterName := chi.URLParam(r, "cluster")
			if clusterName == "" {
				// If no cluster in path, allow
				next.ServeHTTP(w, r)
				return
			}

			if !user.CanAccessCluster(clusterName) {
				log.Warn().
					Str("user", user.Username).
					Str("cluster", clusterName).
					Msg("cluster access denied")
				http.Error(w, "forbidden: no access to this cluster", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// WithUser adds user to request context
func WithUser(r *http.Request, user *User) *http.Request {
	ctx := context.WithValue(r.Context(), "user", user)
	return r.WithContext(ctx)
}

// GetUser retrieves user from request context
func GetUser(r *http.Request) *User {
	user, ok := r.Context().Value("user").(*User)
	if !ok {
		return nil
	}
	return user
}
