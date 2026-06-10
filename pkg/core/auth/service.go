package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Service is the authentication façade used by the HTTP handlers. It owns the
// user store and the JWT signing secret.
type Service struct {
	store      *Store
	jwtSecret  []byte
	refreshTTL time.Duration // session idle timeout; refresh tokens rotate with this TTL
}

// NewService builds an auth service. jwtSecret signs and verifies access tokens;
// it must be at least 32 bytes (enforced by the caller). refreshTTL is the
// session idle timeout; values <= 0 fall back to DefaultRefreshTokenTTL.
func NewService(store *Store, jwtSecret []byte, refreshTTL time.Duration) *Service {
	if refreshTTL <= 0 {
		refreshTTL = DefaultRefreshTokenTTL
	}
	return &Service{store: store, jwtSecret: jwtSecret, refreshTTL: refreshTTL}
}

// Tokens is the result of a successful login or refresh.
type Tokens struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string // raw; caller sets it as an httpOnly cookie
	RefreshExpiresAt time.Time
	User             *User
}

// Login verifies credentials and issues an access + refresh token pair.
// It returns ErrInvalidCredentials for both unknown users and wrong passwords
// (no user enumeration) and ErrUserInactive for disabled accounts.
func (s *Service) Login(ctx context.Context, username, password string) (*Tokens, error) {
	u, err := s.store.GetByUsername(ctx, username)
	if err != nil {
		if err == ErrUserNotFound {
			// Spend a hash to keep timing similar whether or not the user exists.
			_ = verifyPassword("$2a$10$invalidinvalidinvalidinvalidinvalidinvalidinvalidinva", password)
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	// OIDC-provisioned users, and password-less accounts (created for SSO-only
	// access), have no usable local password; block local login. Spend a hash
	// to keep timing similar to a wrong-password failure (no enumeration).
	if (u.Provider != "" && u.Provider != ProviderLocal) || u.PasswordHash == "" {
		_ = verifyPassword("$2a$10$invalidinvalidinvalidinvalidinvalidinvalidinvalidinva", password)
		return nil, ErrInvalidCredentials
	}
	if !verifyPassword(u.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	if !u.IsActive {
		return nil, ErrUserInactive
	}

	_ = s.store.TouchLogin(ctx, u.ID)
	return s.issueTokens(ctx, u)
}

// LoginOIDC finds or provisions an OIDC-authenticated user and issues tokens.
// When autoProvision is false and no matching dbctl account exists, it returns
// ErrOIDCProvisioningDisabled.
func (s *Service) LoginOIDC(ctx context.Context, info OIDCUserInfo, autoProvision bool) (*Tokens, error) {
	u, err := s.store.GetByOIDCID(ctx, info.ExternalID, string(ProviderOIDC))
	if err != nil && !errors.Is(err, ErrUserNotFound) {
		return nil, err
	}

	if errors.Is(err, ErrUserNotFound) {
		// Username fallback: claim a pre-created account on first SSO login.
		//
		// SECURITY: only link accounts that are explicitly password-less
		// (PasswordHash == ""), i.e. created by an admin *for* SSO. A local
		// account that has a real password is never auto-claimed — otherwise an
		// attacker who can pick their Keycloak username (self-registration)
		// could match an existing admin's username and hijack that account.
		localUser, lookupErr := s.store.GetByUsername(ctx, info.Username)
		if lookupErr == nil && localUser.Provider == ProviderLocal && localUser.PasswordHash == "" {
			if linkErr := s.store.LinkOIDCAccount(ctx, localUser.ID, info.ExternalID, string(ProviderOIDC)); linkErr != nil {
				return nil, fmt.Errorf("linking oidc account: %w", linkErr)
			}
			localUser.Provider = ProviderOIDC
			localUser.ExternalID = info.ExternalID
			if info.Role != "" && info.Role != localUser.Role {
				if syncErr := s.store.UpdateRoleAndClusters(ctx, localUser.ID, info.Role, localUser.Clusters, localUser.IsActive); syncErr != nil {
					return nil, fmt.Errorf("syncing oidc role on link: %w", syncErr)
				}
				localUser.Role = info.Role
			}
			u = localUser
		} else if lookupErr != nil && !errors.Is(lookupErr, ErrUserNotFound) {
			return nil, lookupErr
		} else {
			if !autoProvision {
				return nil, ErrOIDCProvisioningDisabled
			}
			clusters := info.Clusters
			if clusters == nil {
				clusters = []string{}
			}
			u, err = s.store.Insert(ctx, &User{
				Username:   info.Username,
				Provider:   ProviderOIDC,
				ExternalID: info.ExternalID,
				Role:       info.Role,
				Clusters:   clusters,
				IsActive:   true,
			})
			if errors.Is(err, ErrUserExists) {
				// Username taken by a different local user; append suffix to avoid collision.
				u, err = s.store.Insert(ctx, &User{
					Username:   info.Username + "_sso",
					Provider:   ProviderOIDC,
					ExternalID: info.ExternalID,
					Role:       info.Role,
					Clusters:   clusters,
					IsActive:   true,
				})
			}
			if err != nil {
				return nil, fmt.Errorf("provisioning oidc user: %w", err)
			}
		}
	} else if info.Role != "" && info.Role != u.Role {
		// Existing OIDC user: re-apply the role mapped from the freshly-verified
		// ID token so an IdP-side role downgrade (or upgrade) propagates on the
		// next login instead of being frozen at provisioning time. Clusters are
		// managed in dbctl (the IdP supplies none), so the stored ACL is kept.
		if err := s.store.UpdateRoleAndClusters(ctx, u.ID, info.Role, u.Clusters, u.IsActive); err != nil {
			return nil, fmt.Errorf("syncing oidc role: %w", err)
		}
		u.Role = info.Role
	}

	if !u.IsActive {
		return nil, ErrUserInactive
	}
	_ = s.store.TouchLogin(ctx, u.ID)
	return s.issueTokens(ctx, u)
}

// Refresh rotates a refresh token: the presented token is validated and deleted,
// and a fresh access + refresh pair is issued. A reused or expired token yields
// ErrInvalidToken.
func (s *Service) Refresh(ctx context.Context, rawRefresh string) (*Tokens, error) {
	hash := hashRefresh(rawRefresh)
	userID, expiresAt, err := s.store.LookupRefreshToken(ctx, hash)
	if err != nil {
		return nil, ErrInvalidToken
	}
	// Single-use: always remove the presented token.
	_ = s.store.DeleteRefreshToken(ctx, hash)
	if time.Now().After(expiresAt) {
		return nil, ErrInvalidToken
	}

	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return nil, ErrInvalidToken
	}
	if !u.IsActive {
		return nil, ErrUserInactive
	}
	return s.issueTokens(ctx, u)
}

// Logout deletes the presented refresh token (best effort; never errors on a
// missing token, so logout is idempotent).
func (s *Service) Logout(ctx context.Context, rawRefresh string) {
	if rawRefresh == "" {
		return
	}
	_ = s.store.DeleteRefreshToken(ctx, hashRefresh(rawRefresh))
}

// VerifyAccessToken parses and validates an access token, returning its claims.
func (s *Service) VerifyAccessToken(token string) (*Claims, error) {
	return parseToken(s.jwtSecret, token)
}

// ── Password management ─────────────────────────────────────────────────────

// ChangePassword verifies the current password and sets a new one. All existing
// refresh tokens for the user are revoked so other sessions must re-authenticate.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, current, next string) error {
	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if !verifyPassword(u.PasswordHash, current) {
		return ErrInvalidCredentials
	}
	if err := validatePassword(next); err != nil {
		return err
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := s.store.SetPassword(ctx, userID, hash); err != nil {
		return err
	}
	return s.store.DeleteUserRefreshTokens(ctx, userID)
}

// ── User administration ─────────────────────────────────────────────────────

// CreateUserInput describes a new local account.
type CreateUserInput struct {
	Username           string
	Password           string
	Role               Role
	Clusters           []string
	MustChangePassword bool
}

// CreateUser provisions a new login account. An empty password creates an
// SSO-only account: it has no local password (stored as NULL), so local login
// always fails and the user can only authenticate via OIDC, which links the
// account on first sign-in. A non-empty password is validated and hashed.
func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (*User, error) {
	if in.Username == "" {
		return nil, fmt.Errorf("username is required")
	}
	if !ValidRole(in.Role) {
		return nil, fmt.Errorf("invalid role %q", in.Role)
	}
	var hash string
	mustChange := in.MustChangePassword
	if in.Password == "" {
		// SSO-only account: no local password, nothing to change on first login.
		mustChange = false
	} else {
		if err := validatePassword(in.Password); err != nil {
			return nil, err
		}
		h, err := hashPassword(in.Password)
		if err != nil {
			return nil, err
		}
		hash = h
	}
	clusters := in.Clusters
	if clusters == nil {
		clusters = []string{}
	}
	return s.store.Insert(ctx, &User{
		Username:           in.Username,
		PasswordHash:       hash,
		Role:               in.Role,
		Clusters:           clusters,
		MustChangePassword: mustChange,
		IsActive:           true,
	})
}

// ListUsers returns all accounts.
func (s *Service) ListUsers(ctx context.Context) ([]*User, error) {
	return s.store.List(ctx)
}

// GetUserByUsername returns a single account by username.
func (s *Service) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return s.store.GetByUsername(ctx, username)
}

// UpdateUser changes role, cluster ACL, and active state. It refuses to demote
// or disable the final active admin so the system can never be locked out.
func (s *Service) UpdateUser(ctx context.Context, id uuid.UUID, role Role, clusters []string, isActive bool) error {
	if !ValidRole(role) {
		return fmt.Errorf("invalid role %q", role)
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	demotingLastAdmin := target.Role == RoleAdmin && target.IsActive &&
		(role != RoleAdmin || !isActive)
	if demotingLastAdmin {
		if n, err := s.store.CountActiveAdmins(ctx); err == nil && n <= 1 {
			return ErrLastAdmin
		}
	}
	if clusters == nil {
		clusters = []string{}
	}
	if err := s.store.UpdateRoleAndClusters(ctx, id, role, clusters, isActive); err != nil {
		return err
	}
	// Revoke sessions when an account is disabled.
	if !isActive {
		_ = s.store.DeleteUserRefreshTokens(ctx, id)
	}
	return nil
}

// ResetPassword sets a new password for another user and forces a change on
// their next login, revoking their existing sessions.
func (s *Service) ResetPassword(ctx context.Context, id uuid.UUID, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.store.ResetPassword(ctx, id, hash); err != nil {
		return err
	}
	return s.store.DeleteUserRefreshTokens(ctx, id)
}

// DeleteUser removes an account, refusing to delete the last active admin.
func (s *Service) DeleteUser(ctx context.Context, id uuid.UUID) error {
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if target.Role == RoleAdmin && target.IsActive {
		if n, err := s.store.CountActiveAdmins(ctx); err == nil && n <= 1 {
			return ErrLastAdmin
		}
	}
	return s.store.Delete(ctx, id)
}

// ── Bootstrap ───────────────────────────────────────────────────────────────

// BootstrapAdmin creates an initial admin account when no users exist. It
// returns the generated one-time password, which the caller must surface to the
// operator (logged once). The account is flagged must_change_password.
// Returns ("", nil) when users already exist (no-op).
func (s *Service) BootstrapAdmin(ctx context.Context, username string) (string, error) {
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		return "", err
	}
	if n > 0 {
		return "", nil
	}
	pwd, err := generatePassword()
	if err != nil {
		return "", err
	}
	hash, err := hashPassword(pwd)
	if err != nil {
		return "", err
	}
	if _, err := s.store.Insert(ctx, &User{
		Username:           username,
		PasswordHash:       hash,
		Role:               RoleAdmin,
		Clusters:           []string{"*"},
		MustChangePassword: true,
		IsActive:           true,
	}); err != nil {
		return "", err
	}
	return pwd, nil
}

// PurgeExpiredTokens removes expired refresh tokens; call periodically.
func (s *Service) PurgeExpiredTokens(ctx context.Context) (int64, error) {
	return s.store.DeleteExpiredRefreshTokens(ctx)
}

// ── internals ───────────────────────────────────────────────────────────────

func (s *Service) issueTokens(ctx context.Context, u *User) (*Tokens, error) {
	now := time.Now()
	accessExp := now.Add(AccessTokenTTL)
	access, err := signToken(s.jwtSecret, Claims{
		Subject:  u.Username,
		Role:     u.Role,
		Clusters: u.Clusters,
		IssuedAt: now.Unix(),
		Expiry:   accessExp.Unix(),
	})
	if err != nil {
		return nil, err
	}

	rawRefresh, err := generateToken(32)
	if err != nil {
		return nil, err
	}
	refreshExp := now.Add(s.refreshTTL)
	if err := s.store.InsertRefreshToken(ctx, u.ID, hashRefresh(rawRefresh), refreshExp); err != nil {
		return nil, err
	}

	return &Tokens{
		AccessToken:      access,
		AccessExpiresAt:  accessExp,
		RefreshToken:     rawRefresh,
		RefreshExpiresAt: refreshExp,
		User:             u,
	}, nil
}

func hashRefresh(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func generateToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// generatePassword returns a 24-char URL-safe random password for bootstrap.
func generatePassword() (string, error) {
	return generateToken(18) // 18 bytes → 24 base64 chars
}
