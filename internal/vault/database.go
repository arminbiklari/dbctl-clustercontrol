package vault

import (
	"context"
	"fmt"
	"strconv"

	vaultclient "github.com/hashicorp/vault-client-go"
	"github.com/hashicorp/vault-client-go/schema"
)

// MySQLCreds holds a dynamically issued set of MySQL credentials from the
// Vault Database Secret Engine. They are short-lived (governed by the role's TTL).
type MySQLCreds struct {
	Username string
	Password string
	LeaseID  string
}

// GetMySQLCreds requests dynamic MySQL credentials from the Vault Database
// Secret Engine for the given role.
//
// The caller is responsible for zeroing the Password field after use.
func (c *Client) GetMySQLCreds(ctx context.Context, role string) (*MySQLCreds, error) {
	if role == "" {
		return nil, fmt.Errorf("vault DB SE: role name must not be empty")
	}

	mount := c.cfg.Database.Mount
	if mount == "" {
		mount = "database"
	}

	resp, err := c.vc.Secrets.DatabaseGenerateCredentials(ctx, role,
		vaultclient.WithMountPath(mount),
	)
	if err != nil {
		return nil, fmt.Errorf("vault DB SE GenerateCredentials role=%q mount=%q: %w", role, mount, err)
	}

	username, ok := resp.Data["username"].(string)
	if !ok || username == "" {
		return nil, fmt.Errorf("vault DB SE: response missing username for role %q", role)
	}
	password, ok := resp.Data["password"].(string)
	if !ok || password == "" {
		return nil, fmt.Errorf("vault DB SE: response missing password for role %q", role)
	}

	return &MySQLCreds{
		Username: username,
		Password: password,
		LeaseID:  resp.LeaseID,
	}, nil
}

// RenewLease renews a Vault lease before it expires.
func (c *Client) RenewLease(ctx context.Context, leaseID string, incrementSeconds int) error {
	if leaseID == "" {
		return nil
	}
	_, err := c.vc.System.LeasesRenewLease(ctx, schema.LeasesRenewLeaseRequest{
		LeaseId:   leaseID,
		Increment: strconv.Itoa(incrementSeconds),
	})
	if err != nil {
		return fmt.Errorf("renewing vault lease %q: %w", leaseID, err)
	}
	return nil
}

// RevokeLease immediately revokes a Vault lease, dropping the dynamic MySQL user.
func (c *Client) RevokeLease(ctx context.Context, leaseID string) error {
	if leaseID == "" {
		return nil
	}
	_, err := c.vc.System.LeasesRevokeLease(ctx, schema.LeasesRevokeLeaseRequest{
		LeaseId: leaseID,
	})
	if err != nil {
		return fmt.Errorf("revoking vault lease %q: %w", leaseID, err)
	}
	return nil
}
