package middleware

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/team"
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
	Clusters []string // List of cluster names this user can access (from JWT)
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

// roleRank orders the RBAC tiers; an unknown role ranks below viewer so it
// satisfies no gate (fail closed).
func roleRank(r Role) int {
	switch r {
	case RoleViewer:
		return 0
	case RoleOperator:
		return 1
	case RoleDBA:
		return 2
	case RoleAdmin:
		return 3
	}
	return -1
}

// minRole returns the lower-privilege of two roles. Used to cap a user's global
// role by a team's per-cluster role ceiling.
func minRole(a, b Role) Role {
	if roleRank(a) <= roleRank(b) {
		return a
	}
	return b
}

// RBACMiddleware enforces role-based access control
func RBACMiddleware(allowedRoles ...Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := r.Context().Value("user").(*User)
			if !ok || user == nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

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

// TeamAccessProvider is the interface the middleware uses to check team-derived
// cluster access without importing the concrete team.Service type directly.
type TeamAccessProvider interface {
	EffectiveAccess(ctx context.Context, username string) (*team.EffectiveAccess, error)
	AllowedSchemas(ctx context.Context, username, clusterName string) ([]string, error)
}

// ClusterAccessMiddleware verifies cluster access via JWT claims and team grants.
// teamSvc may be nil (no team-based access configured).
func ClusterAccessMiddleware(log *logger.Logger, teamSvc TeamAccessProvider) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := r.Context().Value("user").(*User)
			if !ok || user == nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			clusterName := chi.URLParam(r, "cluster")
			if clusterName == "" {
				next.ServeHTTP(w, r)
				return
			}

			// 1. Direct cluster ACL from JWT claims — the user's global role applies
			//    unchanged.
			if user.CanAccessCluster(clusterName) {
				next.ServeHTTP(w, r)
				return
			}

			// 2. Team-derived cluster access — the effective role is capped at the
			//    team's per-cluster ceiling: min(globalRole, teamRole). This prevents
			//    a high-privilege global role from being exercised on a cluster the
			//    user only reaches through a lower-privilege team grant.
			if teamSvc != nil {
				ea, err := teamSvc.EffectiveAccess(r.Context(), user.Username)
				if err == nil {
					if teamRole, ok := ea.ClusterRoles[clusterName]; ok {
						eff := *user
						eff.Role = minRole(user.Role, Role(teamRole))
						next.ServeHTTP(w, WithUser(r, &eff))
						return
					}
				} else {
					// Fail closed: an access-lookup error must not grant access.
					log.Error().Err(err).
						Str("user", user.Username).
						Str("cluster", clusterName).
						Msg("team access lookup failed")
				}
			}

			log.Warn().
				Str("user", user.Username).
				Str("cluster", clusterName).
				Msg("cluster access denied")
			http.Error(w, "forbidden: no access to this cluster", http.StatusForbidden)
		})
	}
}

// schemaACL is the resolved schema restriction for a request, stored in context.
//   - absent (nil)        → unrestricted (user has no team schema rules).
//   - denyAll == true     → resolution failed; deny all schema-scoped data (fail closed).
//   - allowed non-empty   → only those schemas are visible.
type schemaACL struct {
	denyAll bool
	allowed []string
}

type schemaACLKey struct{}

// SchemaFilterMiddleware resolves the allowed-schema list for the current user
// on the requested cluster and stores it in the request context. Handlers call
// IsSchemaAllowed to filter responses. teamSvc may be nil (no filtering).
//
// On a lookup error it fails closed: the request is marked deny-all for
// schema-scoped data, so a transient team-store outage cannot leak schemas a
// restricted user should not see. Cluster-level (non-schema) endpoints are
// unaffected because they never consult the filter.
func SchemaFilterMiddleware(teamSvc TeamAccessProvider) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if teamSvc == nil {
				next.ServeHTTP(w, r)
				return
			}

			user, _ := r.Context().Value("user").(*User)
			clusterName := chi.URLParam(r, "cluster")

			if user != nil && clusterName != "" {
				schemas, err := teamSvc.AllowedSchemas(r.Context(), user.Username, clusterName)
				switch {
				case err != nil:
					r = r.WithContext(context.WithValue(r.Context(), schemaACLKey{}, &schemaACL{denyAll: true}))
				case len(schemas) > 0:
					r = r.WithContext(context.WithValue(r.Context(), schemaACLKey{}, &schemaACL{allowed: schemas}))
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func schemaACLFromCtx(r *http.Request) *schemaACL {
	v, _ := r.Context().Value(schemaACLKey{}).(*schemaACL)
	return v
}

// SchemaRestricted reports whether the current request is subject to any schema
// restriction (an explicit allow-list or a fail-closed deny-all).
func SchemaRestricted(r *http.Request) bool {
	acl := schemaACLFromCtx(r)
	return acl != nil && (acl.denyAll || len(acl.allowed) > 0)
}

// AllowedSchemas returns the explicit allow-list for the current request, or nil
// when unrestricted or deny-all. Prefer IsSchemaAllowed for access decisions.
func AllowedSchemas(r *http.Request) []string {
	acl := schemaACLFromCtx(r)
	if acl == nil || acl.denyAll {
		return nil
	}
	return acl.allowed
}

// IsSchemaAllowed reports whether schema is permitted for this request. Returns
// true when there is no restriction; false for every schema under deny-all.
func IsSchemaAllowed(r *http.Request, schema string) bool {
	acl := schemaACLFromCtx(r)
	if acl == nil {
		return true
	}
	if acl.denyAll {
		return false
	}
	for _, s := range acl.allowed {
		if s == schema || s == "*" {
			return true
		}
	}
	return false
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
