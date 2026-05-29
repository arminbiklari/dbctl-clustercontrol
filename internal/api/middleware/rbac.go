package middleware

import (
	"context"
	"net/http"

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

// User holds authentication and authorization info
type User struct {
	Username string
	Role     Role
	Clusters []string // List of cluster names this user can access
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

			// Get cluster name from URL (assuming pattern /clusters/{cluster}/...)
			clusterName := r.PathValue("cluster")
			if clusterName == "" {
				// If no cluster in path, allow
				next.ServeHTTP(w, r)
				return
			}

			// Check if user has access to this cluster
			hasAccess := false
			for _, c := range user.Clusters {
				if c == clusterName {
					hasAccess = true
					break
				}
			}

			if !hasAccess {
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
