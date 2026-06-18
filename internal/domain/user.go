package domain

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

// User is a dbctl login principal. PasswordHash is never serialised to JSON.
type User struct {
	ID                 uuid.UUID
	Username           string
	PasswordHash       string
	Role               Role
	Clusters           []string
	MustChangePassword bool
	IsActive           bool
	LastLoginAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Auth-domain sentinel errors. Handlers map these to HTTP statuses.
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUserInactive       = errors.New("user account is disabled")
	ErrUserNotFound       = errors.New("user not found")
	ErrUserExists         = errors.New("user already exists")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrWeakPassword       = errors.New("password must be at least 12 characters")
	ErrLastAdmin          = errors.New("cannot remove or demote the last active admin")
)

// MinPasswordLen is the minimum acceptable password length for local accounts.
const MinPasswordLen = 12

// Token lifetimes.
const (
	AccessTokenTTL  = 15 * 60          // seconds
	RefreshTokenTTL = 7 * 24 * 60 * 60 // seconds
)
