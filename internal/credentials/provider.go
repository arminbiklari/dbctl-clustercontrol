package credentials

import (
	"context"
	"fmt"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/inventory"
)

// Provider is the credential abstraction layer.
// Phase 1 uses AnsibleVaultProvider; Phase 2 swaps in HashicorpVaultProvider.
// All code outside this package calls only this interface — the backend is transparent.
type Provider interface {
	// DecryptVaultSecret decrypts an Ansible Vault-encrypted secret captured from inventory.
	// Returns the plaintext as []byte. The caller MUST zero the slice after use.
	DecryptVaultSecret(ctx context.Context, secret inventory.VaultSecret) ([]byte, error)

	// GetSecret fetches a named secret by logical key.
	// Used by HashiCorp Vault backend where secrets are stored by path, not inline.
	// For AnsibleVault backend this returns an error if the key is not a vault block.
	GetSecret(ctx context.Context, key string) ([]byte, error)

	// Close releases any resources held by the provider (connections, cached keys).
	Close() error
}

// New constructs the appropriate Provider based on configuration.
func New(cfg *config.CredentialsConfig) (Provider, error) {
	switch cfg.Provider {
	case "ansible_vault":
		return newAnsibleVaultProvider(&cfg.AnsibleVault)
	case "hashicorp_vault":
		return newHashicorpVaultProvider(&cfg.HashicorpVault)
	default:
		return nil, fmt.Errorf("unknown credentials provider %q", cfg.Provider)
	}
}

// ZeroBytes overwrites a byte slice with zeros to clear a secret from memory.
// Call this immediately after the plaintext is no longer needed.
func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
