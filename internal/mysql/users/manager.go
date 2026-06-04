package users

import (
	"context"
	"fmt"
	"strings"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// Account represents a MySQL user account.
type Account struct {
	Username           string `json:"username"`
	Host               string `json:"host"`
	AccountLocked      bool   `json:"account_locked"`
	PasswordExpired    bool   `json:"password_expired"`
	MaxUserConnections int    `json:"max_user_connections"`
}

// Grant represents a single GRANT statement for an account.
type Grant struct {
	Username string `json:"username"`
	Host     string `json:"host"`
	GrantSQL string `json:"grant_sql"`
}

// CreateUserRequest holds input for user creation.
type CreateUserRequest struct {
	Username           string          `json:"username"`
	Host               string          `json:"host"`
	Password           []byte          `json:"-"` // never serialised
	Privileges         []PrivilegeSpec `json:"privileges"`
	MaxUserConnections int             `json:"max_user_connections"`
}

// PrivilegeSpec defines a set of privileges on a db.table.
type PrivilegeSpec struct {
	DB         string   `json:"db"`
	Table      string   `json:"table"`
	Privileges []string `json:"privileges"`
}

// Manager handles MySQL user management operations on a single node.
type Manager struct {
	client *mysqlclient.NodeClient
}

// NewManager creates a user Manager for the given connected node.
func NewManager(client *mysqlclient.NodeClient) *Manager {
	return &Manager{client: client}
}

// ListAccounts returns all MySQL user accounts on this node.
func (m *Manager) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := m.client.QueryContext(ctx, QueryShowUsers)
	if err != nil {
		return nil, fmt.Errorf("listing accounts: %w", err)
	}
	defer rows.Close()

	var accounts []Account
	for rows.Next() {
		var a Account
		var locked, expired string
		if err := rows.Scan(&a.Username, &a.Host, &locked, &expired, &a.MaxUserConnections); err != nil {
			return nil, fmt.Errorf("scanning account row: %w", err)
		}
		a.AccountLocked = locked == "Y"
		a.PasswordExpired = expired == "Y"
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

// ShowGrants returns the GRANT statements for a specific user@host.
func (m *Manager) ShowGrants(ctx context.Context, username, host string) ([]Grant, error) {
	query := fmt.Sprintf(QueryShowGrantsFmt, username, host)
	rows, err := m.client.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("show grants for %s@%s: %w", username, host, err)
	}
	defer rows.Close()

	var grants []Grant
	for rows.Next() {
		var grantSQL string
		if err := rows.Scan(&grantSQL); err != nil {
			return nil, err
		}
		grants = append(grants, Grant{
			Username: username,
			Host:     host,
			GrantSQL: grantSQL,
		})
	}
	return grants, rows.Err()
}

// CreateUser creates a MySQL user and applies the given privilege specs.
// The password is zeroed from memory before the function returns.
func (m *Manager) CreateUser(ctx context.Context, req CreateUserRequest) error {
	defer zeroSlice(req.Password)

	if err := ValidateUserHost(req.Username, req.Host); err != nil {
		return err
	}

	// CREATE USER
	createSQL := BuildCreateUserFull(req.Username, req.Host, req.Password, req.MaxUserConnections)
	if _, err := m.client.ExecContext(ctx, createSQL); err != nil {
		return fmt.Errorf("create user %s@%s: %w", req.Username, req.Host, err)
	}

	// Apply grants
	for _, priv := range req.Privileges {
		if err := ValidatePrivileges(priv.Privileges); err != nil {
			return err
		}
		grantSQL := BuildGrant(priv.Privileges, priv.DB, priv.Table, req.Username, req.Host)
		if _, err := m.client.ExecContext(ctx, grantSQL); err != nil {
			return fmt.Errorf("grant on %s.%s: %w", priv.DB, priv.Table, err)
		}
	}

	if _, err := m.client.ExecContext(ctx, QueryFlushPrivileges); err != nil {
		return fmt.Errorf("flush privileges: %w", err)
	}
	return nil
}

// DropUser removes a MySQL user account.
func (m *Manager) DropUser(ctx context.Context, username, host string) error {
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	sql := BuildDropUser(username, host)
	if _, err := m.client.ExecContext(ctx, sql); err != nil {
		return fmt.Errorf("drop user %s@%s: %w", username, host, err)
	}
	_, err := m.client.ExecContext(ctx, QueryFlushPrivileges)
	return err
}

// GrantPrivileges applies additional grants to an existing user.
func (m *Manager) GrantPrivileges(ctx context.Context, username, host string, privs []PrivilegeSpec) error {
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	for _, p := range privs {
		if err := ValidatePrivileges(p.Privileges); err != nil {
			return err
		}
		grantSQL := BuildGrant(p.Privileges, p.DB, p.Table, username, host)
		if _, err := m.client.ExecContext(ctx, grantSQL); err != nil {
			return fmt.Errorf("grant %v on %s.%s to %s@%s: %w",
				strings.Join(p.Privileges, ","), p.DB, p.Table, username, host, err)
		}
	}
	_, err := m.client.ExecContext(ctx, QueryFlushPrivileges)
	return err
}

// RevokePrivileges removes grants from a user.
func (m *Manager) RevokePrivileges(ctx context.Context, username, host string, privs []PrivilegeSpec) error {
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	for _, p := range privs {
		if err := ValidatePrivileges(p.Privileges); err != nil {
			return err
		}
		revokeSQL := BuildRevoke(p.Privileges, p.DB, p.Table, username, host)
		if _, err := m.client.ExecContext(ctx, revokeSQL); err != nil {
			return fmt.Errorf("revoke %v on %s.%s from %s@%s: %w",
				strings.Join(p.Privileges, ","), p.DB, p.Table, username, host, err)
		}
	}
	_, err := m.client.ExecContext(ctx, QueryFlushPrivileges)
	return err
}

// ChangePassword updates the password for an existing user.
func (m *Manager) ChangePassword(ctx context.Context, username, host string, newPassword []byte) error {
	defer zeroSlice(newPassword)
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	sql := BuildAlterUserPassword(username, host, newPassword)
	_, err := m.client.ExecContext(ctx, sql)
	return err
}

// LockUser locks or unlocks a MySQL user account.
func (m *Manager) LockUser(ctx context.Context, username, host string, lock bool) error {
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	_, err := m.client.ExecContext(ctx, BuildLockUnlockUser(username, host, lock))
	return err
}

// SetResourceLimits updates the MAX_USER_CONNECTIONS limit for a user.
func (m *Manager) SetResourceLimits(ctx context.Context, username, host string, maxConn int) error {
	if err := ValidateUserHost(username, host); err != nil {
		return err
	}
	if maxConn < 0 {
		return fmt.Errorf("max_user_connections must be >= 0")
	}
	_, err := m.client.ExecContext(ctx, BuildSetMaxConnections(username, host, maxConn))
	return err
}

// RenameUser renames a MySQL user (can change username, host, or both).
// All existing grants are preserved by MySQL.
func (m *Manager) RenameUser(ctx context.Context, oldUser, oldHost, newUser, newHost string) error {
	if err := ValidateUserHost(oldUser, oldHost); err != nil {
		return fmt.Errorf("old account: %w", err)
	}
	if err := ValidateUserHost(newUser, newHost); err != nil {
		return fmt.Errorf("new account: %w", err)
	}
	if _, err := m.client.ExecContext(ctx, BuildRenameUser(oldUser, oldHost, newUser, newHost)); err != nil {
		return fmt.Errorf("rename user %s@%s to %s@%s: %w", oldUser, oldHost, newUser, newHost, err)
	}
	_, err := m.client.ExecContext(ctx, QueryFlushPrivileges)
	return err
}

func zeroSlice(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
