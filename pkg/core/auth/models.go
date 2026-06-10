// Package auth implements dbctl's local user authentication: username/password
// login, bcrypt password storage, short-lived HS256 JWT access tokens, and
// rotating opaque refresh tokens persisted in PostgreSQL.
//
// The design is deliberately OIDC-shaped so a future Keycloak/OAuth2 integration
// only needs to swap the token issuer/verifier — the rest of the API (Bearer
// header, role + cluster claims) stays identical.
package auth

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Role mirrors the RBAC tiers enforced by the API middleware.
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleDBA      Role = "dba"
	RoleAdmin    Role = "admin"
)

// ValidRole reports whether r is one of the four known roles.
func ValidRole(r Role) bool {
	switch r {
	case RoleViewer, RoleOperator, RoleDBA, RoleAdmin:
		return true
	}
	return false
}

// AuthProvider identifies how a dbctl account authenticates.
type AuthProvider string

const (
	ProviderLocal AuthProvider = "local"
	ProviderOIDC  AuthProvider = "oidc"
)

// User is a dbctl login principal. PasswordHash and ExternalID are never
// serialised to JSON.
type User struct {
	ID                 uuid.UUID    `json:"id"`
	Username           string       `json:"username"`
	PasswordHash       string       `json:"-"`
	Role               Role         `json:"role"`
	Clusters           []string     `json:"clusters"`
	MustChangePassword bool         `json:"must_change_password"`
	IsActive           bool         `json:"is_active"`
	LastLoginAt        *time.Time   `json:"last_login_at,omitempty"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
	Provider           AuthProvider `json:"provider,omitempty"`
	ExternalID         string       `json:"-"` // Keycloak sub; never in API responses
}

// Errors surfaced by the auth service. Handlers map these to HTTP statuses.
var (
	ErrInvalidCredentials         = errors.New("invalid username or password")
	ErrUserInactive               = errors.New("user account is disabled")
	ErrUserNotFound               = errors.New("user not found")
	ErrUserExists                 = errors.New("user already exists")
	ErrInvalidToken               = errors.New("invalid or expired token")
	ErrWeakPassword               = errors.New("password must be at least 12 characters")
	ErrLastAdmin                  = errors.New("cannot remove or demote the last active admin")
	ErrOIDCProvisioningDisabled   = errors.New("SSO user not found and auto-provisioning is disabled")
)

// MinPasswordLen is the minimum acceptable password length for local accounts.
const MinPasswordLen = 12

// Token lifetimes. Access tokens are short so a leaked token expires quickly.
// The refresh token TTL doubles as the session idle timeout: it is rotated on
// every use with a fresh TTL, so a session survives only while the user stays
// active within the window. DefaultRefreshTokenTTL is used when no idle timeout
// is configured (see server.session_idle_timeout).
const (
	AccessTokenTTL         = 15 * time.Minute
	DefaultRefreshTokenTTL = 8 * time.Hour
)
