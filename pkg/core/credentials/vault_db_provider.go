package credentials

import (
	"context"
	"fmt"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
)

// vaultDBProvider issues dynamic MySQL credentials via the Vault Database Secret Engine.
// Each call to GetXxxPassword requests fresh short-lived credentials from Vault.
// The caller must zero the returned password after use.
type vaultDBProvider struct {
	vc *vaultpkg.Client
}

func (p *vaultDBProvider) GetReplicationPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	role := c.VaultDBReplRole
	if role == "" {
		return "", nil, fmt.Errorf("vault_db_engine backend: vault_db_repl_role is not configured for cluster %q", c.Name)
	}

	creds, err := p.vc.GetMySQLCreds(ctx, role)
	if err != nil {
		return "", nil, fmt.Errorf("vault_db_engine: get replication creds for cluster %q: %w", c.Name, err)
	}

	// Schedule lease revocation after this request? No — leases are short-lived (1h TTL).
	// The Vault DB SE automatically revokes them at expiry. For single-request use we rely
	// on TTL; we don't manage lease renewal here since the connection is used and closed
	// within a single request lifecycle.
	return creds.Username, []byte(creds.Password), nil
}

func (p *vaultDBProvider) GetManagementPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	// Prefer a dedicated management role; fall back to replication role.
	role := c.VaultDBMgmtRole
	if role == "" {
		role = c.VaultDBReplRole
	}
	if role == "" {
		return "", nil, fmt.Errorf("vault_db_engine backend: no vault DB role configured for cluster %q", c.Name)
	}

	creds, err := p.vc.GetMySQLCreds(ctx, role)
	if err != nil {
		return "", nil, fmt.Errorf("vault_db_engine: get management creds for cluster %q: %w", c.Name, err)
	}
	return creds.Username, []byte(creds.Password), nil
}

// SetReplicationPassword is not supported for the vault_db_engine backend.
// Credentials are managed entirely within Vault via roles and creation_statements.
func (p *vaultDBProvider) SetReplicationPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q uses vault_db_engine backend: %w — manage credentials in Vault directly",
		c.Name, ErrNotSupported)
}

// SetManagementPassword is not supported for the vault_db_engine backend.
func (p *vaultDBProvider) SetManagementPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q uses vault_db_engine backend: %w — manage credentials in Vault directly",
		c.Name, ErrNotSupported)
}

// GetMonitorPassword for vault_db_engine falls back to management credentials
// (Vault roles don't have a separate monitor tier today).
func (p *vaultDBProvider) GetMonitorPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return p.GetManagementPassword(ctx, c)
}

// SetMonitorPassword is not supported for the vault_db_engine backend.
func (p *vaultDBProvider) SetMonitorPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q uses vault_db_engine backend: %w — manage credentials in Vault directly",
		c.Name, ErrNotSupported)
}
