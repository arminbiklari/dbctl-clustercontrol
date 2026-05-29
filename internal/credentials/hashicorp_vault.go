package credentials

import (
	"context"
	"fmt"
	"os"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/inventory"
)

// HashicorpVaultProvider fetches secrets from HashiCorp Vault KV v2.
// Phase 1: stub — returns a clear error directing the operator to configure Vault.
// Phase 2: full implementation with vault/api client.
//
// Secret path convention:
//
//	<mount_path>/data/<path_prefix>/<cluster_name>/<secret_name>
//
// Example: secret/data/dbctl/prod/wallex_db/replication_password
type HashicorpVaultProvider struct {
	address    string
	mountPath  string
	pathPrefix string
	token      []byte // zeroed on Close
}

// newHashicorpVaultProvider initialises the HashiCorp Vault provider.
// In Phase 1 this validates config but does not open a connection.
func newHashicorpVaultProvider(cfg *config.HashicorpVaultConfig) (*HashicorpVaultProvider, error) {
	if cfg.Address == "" {
		return nil, fmt.Errorf(
			"hashicorp vault address is not configured; " +
				"set credentials.hashicorp_vault.address in config or DBCTL_CREDENTIALS_HASHICORP_VAULT_ADDRESS env var",
		)
	}

	tokenEnvVar := cfg.TokenEnvVar
	if tokenEnvVar == "" {
		tokenEnvVar = "VAULT_TOKEN"
	}

	token := os.Getenv(tokenEnvVar)
	if token == "" {
		return nil, fmt.Errorf(
			"vault token not found in env var %q; set %s before running dbctl",
			tokenEnvVar, tokenEnvVar,
		)
	}

	mountPath := cfg.MountPath
	if mountPath == "" {
		mountPath = "secret"
	}

	return &HashicorpVaultProvider{
		address:    cfg.Address,
		mountPath:  mountPath,
		pathPrefix: cfg.PathPrefix,
		token:      []byte(token),
	}, nil
}

// DecryptVaultSecret is not the primary path for the HashiCorp Vault provider.
// Ansible vault blocks can still be decrypted if needed during a migration period —
// but in full Phase 2 operation, secrets are stored directly in Vault and
// fetched by GetSecret. This method returns an error to make the gap visible.
func (p *HashicorpVaultProvider) DecryptVaultSecret(_ context.Context, secret inventory.VaultSecret) ([]byte, error) {
	if secret.IsEmpty() {
		return nil, fmt.Errorf("vault secret is empty")
	}
	// TODO(phase2): optionally support inline vault decryption during migration
	return nil, fmt.Errorf(
		"hashicorp_vault provider does not decrypt inline Ansible vault blocks; " +
			"migrate secrets to HashiCorp Vault and use GetSecret instead",
	)
}

// GetSecret fetches a secret from HashiCorp Vault KV v2 by logical key.
//
// The key format is: <cluster_name>/<secret_name>
// Example: "wallex_db/replication_password"
//
// Full vault path: <mount>/data/<prefix>/<key>
func (p *HashicorpVaultProvider) GetSecret(_ context.Context, key string) ([]byte, error) {
	// TODO(phase2): implement using vault/api client
	// path := p.buildPath(key)
	// client.Logical().Read(path) ...
	return nil, fmt.Errorf(
		"HashiCorp Vault GetSecret not yet implemented (Phase 2); " +
			"key=%q, vault=%s", key, p.address,
	)
}

// Close zeros the Vault token from memory.
func (p *HashicorpVaultProvider) Close() error {
	ZeroBytes(p.token)
	return nil
}

func (p *HashicorpVaultProvider) buildPath(key string) string {
	if p.pathPrefix != "" {
		return fmt.Sprintf("%s/data/%s/%s", p.mountPath, p.pathPrefix, key)
	}
	return fmt.Sprintf("%s/data/%s", p.mountPath, key)
}
