package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists dbctl users and their refresh tokens in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore wraps a pgx pool for user/refresh-token persistence.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func scanUser(row pgx.Row) (*User, error) {
	var u User
	var lastLogin *time.Time
	var pwdHash *string  // NULL for OIDC-provisioned users
	var externalID *string
	if err := row.Scan(
		&u.ID, &u.Username, &pwdHash, &u.Role, &u.Clusters,
		&u.MustChangePassword, &u.IsActive, &lastLogin, &u.CreatedAt, &u.UpdatedAt,
		&u.Provider, &externalID,
	); err != nil {
		return nil, err
	}
	if pwdHash != nil {
		u.PasswordHash = *pwdHash
	}
	if externalID != nil {
		u.ExternalID = *externalID
	}
	u.LastLoginAt = lastLogin
	return &u, nil
}

const userCols = `id, username, password_hash, role, clusters, must_change_password, is_active, last_login_at, created_at, updated_at, provider, external_id`

// GetByUsername returns the user with the given username, or ErrUserNotFound.
func (s *Store) GetByUsername(ctx context.Context, username string) (*User, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM dbctl_users WHERE username = $1`, username)
	u, err := scanUser(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

// GetByID returns the user with the given id, or ErrUserNotFound.
func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM dbctl_users WHERE id = $1`, id)
	u, err := scanUser(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

// List returns all users ordered by username.
func (s *Store) List(ctx context.Context) ([]*User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userCols+` FROM dbctl_users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountActiveAdmins returns how many enabled admin users exist. Used to prevent
// locking everyone out by deleting/demoting the final admin.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM dbctl_users WHERE role = 'admin' AND is_active = TRUE`).Scan(&n)
	return n, err
}

// CountUsers returns the total number of users (used for bootstrap detection).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM dbctl_users`).Scan(&n)
	return n, err
}

// Insert creates a new user. Returns ErrUserExists on a username collision.
// PasswordHash may be empty for OIDC-provisioned users (stored as NULL).
// Provider defaults to ProviderLocal when not set.
func (s *Store) Insert(ctx context.Context, u *User) (*User, error) {
	provider := u.Provider
	if provider == "" {
		provider = ProviderLocal
	}
	var pwdHashArg interface{}
	if u.PasswordHash != "" {
		pwdHashArg = u.PasswordHash
	}
	var externalIDArg interface{}
	if u.ExternalID != "" {
		externalIDArg = u.ExternalID
	}
	row := s.pool.QueryRow(ctx,
		`INSERT INTO dbctl_users (username, password_hash, role, clusters, must_change_password, is_active, provider, external_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING `+userCols,
		u.Username, pwdHashArg, u.Role, u.Clusters, u.MustChangePassword, u.IsActive, provider, externalIDArg)
	created, err := scanUser(row)
	if isUniqueViolation(err) {
		return nil, ErrUserExists
	}
	return created, err
}

// GetByOIDCID finds a user by their OIDC provider and external subject ID.
func (s *Store) GetByOIDCID(ctx context.Context, externalID, provider string) (*User, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+userCols+` FROM dbctl_users WHERE external_id = $1 AND provider = $2`,
		externalID, provider)
	u, err := scanUser(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

// LinkOIDCAccount claims a local user account for an OIDC identity by setting
// provider and external_id. Also clears password_hash and must_change_password
// since OIDC users have no local password. Used on first SSO login when a
// matching local account exists (pre-created by admin with the same username).
func (s *Store) LinkOIDCAccount(ctx context.Context, userID uuid.UUID, externalID, provider string) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE dbctl_users SET provider=$1, external_id=$2, password_hash=NULL, must_change_password=FALSE, updated_at=NOW() WHERE id=$3`,
		provider, externalID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// UpdateRoleAndClusters changes a user's role, cluster ACL, and active flag.
func (s *Store) UpdateRoleAndClusters(ctx context.Context, id uuid.UUID, role Role, clusters []string, isActive bool) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE dbctl_users SET role = $2, clusters = $3, is_active = $4, updated_at = NOW() WHERE id = $1`,
		id, role, clusters, isActive)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// SetPassword updates the password hash and clears the must-change flag.
func (s *Store) SetPassword(ctx context.Context, id uuid.UUID, hash string) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE dbctl_users SET password_hash = $2, must_change_password = FALSE, updated_at = NOW() WHERE id = $1`,
		id, hash)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// ResetPassword sets a new password hash and forces a change on next login.
func (s *Store) ResetPassword(ctx context.Context, id uuid.UUID, hash string) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE dbctl_users SET password_hash = $2, must_change_password = TRUE, updated_at = NOW() WHERE id = $1`,
		id, hash)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// TouchLogin records the most recent successful login.
func (s *Store) TouchLogin(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE dbctl_users SET last_login_at = NOW() WHERE id = $1`, id)
	return err
}

// Delete removes a user (cascades to refresh tokens).
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM dbctl_users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// ── Refresh tokens ──────────────────────────────────────────────────────────

// InsertRefreshToken stores a hashed refresh token for a session.
func (s *Store) InsertRefreshToken(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO dbctl_refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		userID, tokenHash, expiresAt)
	return err
}

// LookupRefreshToken returns the owning user id and expiry for a token hash.
func (s *Store) LookupRefreshToken(ctx context.Context, tokenHash []byte) (uuid.UUID, time.Time, error) {
	var userID uuid.UUID
	var expiresAt time.Time
	err := s.pool.QueryRow(ctx,
		`SELECT user_id, expires_at FROM dbctl_refresh_tokens WHERE token_hash = $1`, tokenHash).
		Scan(&userID, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, time.Time{}, ErrInvalidToken
	}
	return userID, expiresAt, err
}

// DeleteRefreshToken removes a single refresh token (logout / rotation).
func (s *Store) DeleteRefreshToken(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM dbctl_refresh_tokens WHERE token_hash = $1`, tokenHash)
	return err
}

// DeleteUserRefreshTokens revokes every session for a user.
func (s *Store) DeleteUserRefreshTokens(ctx context.Context, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM dbctl_refresh_tokens WHERE user_id = $1`, userID)
	return err
}

// DeleteExpiredRefreshTokens purges tokens past their expiry.
func (s *Store) DeleteExpiredRefreshTokens(ctx context.Context) (int64, error) {
	ct, err := s.pool.Exec(ctx, `DELETE FROM dbctl_refresh_tokens WHERE expires_at < NOW()`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// isUniqueViolation reports whether err is a PostgreSQL unique-constraint error.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	// pgconn.PgError code 23505 = unique_violation. Match on the string to avoid
	// importing pgconn here; the code is stable.
	return errors.Is(err, errUniqueSentinel) || containsCode(err, "23505")
}

var errUniqueSentinel = errors.New("unique violation")

func containsCode(err error, code string) bool {
	type coder interface{ SQLState() string }
	var c coder
	if errors.As(err, &c) {
		return c.SQLState() == code
	}
	return false
}
