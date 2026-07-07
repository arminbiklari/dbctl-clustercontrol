// Package vault wraps the HashiCorp Vault client for dbctld.
// It supports AppRole auth (preferred) with automatic fallback to a static token.
package vault

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"time"

	vault "github.com/hashicorp/vault-client-go"
	"github.com/hashicorp/vault-client-go/schema"
)

// AuthConfig controls how dbctld authenticates to Vault.
type AuthConfig struct {
	// AppRole auth (preferred): set RoleIDEnvVar + SecretIDEnvVar.
	RoleIDEnvVar   string // default: VAULT_ROLE_ID
	SecretIDEnvVar string // default: VAULT_SECRET_ID

	// Token auth (fallback): set TokenEnvVar.
	TokenEnvVar string // default: VAULT_TOKEN
}

// DBConfig configures the Vault Database Secret Engine mount.
type DBConfig struct {
	Mount string // default: database
}

// VaultConfig is the top-level Vault configuration block.
type VaultConfig struct {
	Address       string
	TLSSkipVerify bool
	Auth          AuthConfig
	Database      DBConfig
}

// Client wraps vault-client-go and provides higher-level operations for dbctld.
type Client struct {
	vc  *vault.Client
	cfg VaultConfig
}

// NewClient creates a Vault client and authenticates using AppRole → Token fallback.
func NewClient(cfg VaultConfig) (*Client, error) {
	tlsCfg := &tls.Config{
		InsecureSkipVerify: cfg.TLSSkipVerify, // #nosec G402 -- operator opt-in for private Vault endpoints.
	}
	transport := &http.Transport{TLSClientConfig: tlsCfg}

	vc, err := vault.New(
		vault.WithAddress(cfg.Address),
		vault.WithHTTPClient(&http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
		}),
		vault.WithRequestTimeout(10*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("creating vault client: %w", err)
	}

	c := &Client{vc: vc, cfg: cfg}
	if err := c.authenticate(context.Background()); err != nil {
		return nil, err
	}
	return c, nil
}

// authenticate tries AppRole first, then falls back to static token.
func (c *Client) authenticate(ctx context.Context) error {
	roleIDVar := c.cfg.Auth.RoleIDEnvVar
	if roleIDVar == "" {
		roleIDVar = "VAULT_ROLE_ID"
	}
	secretIDVar := c.cfg.Auth.SecretIDEnvVar
	if secretIDVar == "" {
		secretIDVar = "VAULT_SECRET_ID"
	}
	tokenVar := c.cfg.Auth.TokenEnvVar
	if tokenVar == "" {
		tokenVar = "VAULT_TOKEN"
	}

	roleID := os.Getenv(roleIDVar)
	secretID := os.Getenv(secretIDVar)

	// Try AppRole
	if roleID != "" && secretID != "" {
		resp, err := c.vc.Auth.AppRoleLogin(ctx, schema.AppRoleLoginRequest{
			RoleId:   roleID,
			SecretId: secretID,
		})
		if err != nil {
			return fmt.Errorf("vault AppRole login: %w", err)
		}
		if err := c.vc.SetToken(resp.Auth.ClientToken); err != nil {
			return fmt.Errorf("setting vault token from AppRole: %w", err)
		}
		return nil
	}

	// Fallback to static token
	token := os.Getenv(tokenVar)
	if token == "" {
		return fmt.Errorf(
			"vault authentication: neither AppRole (%s+%s) nor token (%s) env vars are set",
			roleIDVar, secretIDVar, tokenVar,
		)
	}
	if err := c.vc.SetToken(token); err != nil {
		return fmt.Errorf("setting vault token: %w", err)
	}
	return nil
}

// IsConfigured returns false when the client is nil (vault disabled).
func IsConfigured(c *Client) bool { return c != nil }

// Ping checks Vault connectivity by reading the health endpoint.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.vc.System.ReadHealthStatus(ctx)
	if err != nil {
		return fmt.Errorf("vault health check: %w", err)
	}
	return nil
}
