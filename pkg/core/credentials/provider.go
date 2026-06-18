// Package credentials provides the pluggable secret backend for MySQL cluster credentials.
// Two backends are supported per cluster:
//   - store: AES-256-GCM encrypted passwords stored in PostgreSQL
//   - vault_db_engine: Vault Database Secret Engine generates dynamic MySQL credentials
//
// The routing provider dispatches each call based on the cluster's cred_backend field,
// so different clusters can use different backends simultaneously.
package credentials

import (
	"context"
	"errors"
	"fmt"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	vaultpkg "gitlab.ecoex.ir/a.biklari/dbctl/internal/vault"
)

// ErrNotSupported is returned when an operation is not supported by the current backend.
var ErrNotSupported = errors.New("operation not supported by this credential backend")

// ErrMonitorUserNotConfigured is returned by the store backend when a cluster has
// no monitor user (or no monitor password) configured. Monitoring runs under a
// dedicated least-privilege account; there is no silent fallback to management or
// replication credentials. Callers should surface this so the operator configures
// a monitor user in Settings → Credentials.
var ErrMonitorUserNotConfigured = errors.New("monitor user not configured")

// Provider resolves MySQL credentials for a given cluster.
// Safe for concurrent use.
type Provider interface {
	GetReplicationPassword(ctx context.Context, c *store.Cluster) (username string, password []byte, err error)
	GetManagementPassword(ctx context.Context, c *store.Cluster) (username string, password []byte, err error)
	// GetMonitorPassword returns the monitoring user credentials (read-only, minimum-privilege).
	// The store backend returns ErrMonitorUserNotConfigured when no monitor user/password
	// is set — there is no fallback to management or replication credentials.
	GetMonitorPassword(ctx context.Context, c *store.Cluster) (username string, password []byte, err error)
	// SetXxx writes credentials. Only works for store backend; returns ErrNotSupported on vault.
	SetReplicationPassword(ctx context.Context, c *store.Cluster, pwd []byte) error
	SetManagementPassword(ctx context.Context, c *store.Cluster, pwd []byte) error
	SetMonitorPassword(ctx context.Context, c *store.Cluster, pwd []byte) error
}

// Config selects the default credential backend and encryption settings.
type Config struct {
	// Backend is the default provider: "store" | "vault_db_engine".
	// Each cluster can override this with its own cred_backend field.
	Backend string
	// EncryptionKey is the 32-byte base64-encoded AES key as a direct value.
	// When set, EncryptionKeyEnv is ignored.
	EncryptionKey string
	// EncryptionKeyEnv is the env var name holding the 32-byte base64 AES key.
	// Used when EncryptionKey is empty. Default: DBCTL_ENCRYPTION_KEY
	EncryptionKeyEnv string
}

// New creates a routing Provider that dispatches per-cluster based on cred_backend.
// Both store and vault providers are initialized when possible; errors are deferred
// to request time so a missing encryption key doesn't block vault-only deployments.
func New(cfg Config, repo store.ClusterRepo, vc *vaultpkg.Client) (Provider, error) {
	// Store provider — initialized lazily; if encryption key is absent, store backend
	// returns a clear error at request time rather than failing at startup.
	var sp Provider
	storeProv, storeErr := newStoreProvider(cfg, repo)
	if storeErr != nil {
		sp = &errProvider{reason: fmt.Sprintf("store backend unavailable: %v", storeErr)}
	} else {
		sp = storeProv
	}

	// Vault provider — only available when vault client is initialized.
	var vp Provider
	if vc != nil {
		vp = &vaultDBProvider{vc: vc}
	} else {
		vp = &errProvider{reason: "vault backend unavailable: vault is not configured (vault.enabled = false)"}
	}

	// Validate that the configured default backend is actually usable.
	switch cfg.Backend {
	case "vault_db_engine":
		if vc == nil {
			return nil, fmt.Errorf(
				"credentials.backend is vault_db_engine but vault.enabled = false — " +
					"set vault.enabled: true or change credentials.backend to store",
			)
		}
	default: // "store"
		if storeErr != nil {
			return nil, fmt.Errorf("credentials.backend is store but encryption key unavailable: %w", storeErr)
		}
	}

	return &routingProvider{storeProv: sp, vaultProv: vp}, nil
}

// routingProvider dispatches to the correct backend for each cluster.
type routingProvider struct {
	storeProv Provider
	vaultProv Provider
}

func (p *routingProvider) GetReplicationPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return p.backendFor(c).GetReplicationPassword(ctx, c)
}

func (p *routingProvider) GetManagementPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return p.backendFor(c).GetManagementPassword(ctx, c)
}

func (p *routingProvider) GetMonitorPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	return p.backendFor(c).GetMonitorPassword(ctx, c)
}

func (p *routingProvider) SetReplicationPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return p.backendFor(c).SetReplicationPassword(ctx, c, pwd)
}

func (p *routingProvider) SetManagementPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return p.backendFor(c).SetManagementPassword(ctx, c, pwd)
}

func (p *routingProvider) SetMonitorPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	return p.backendFor(c).SetMonitorPassword(ctx, c, pwd)
}

func (p *routingProvider) backendFor(c *store.Cluster) Provider {
	if c.CredBackend == store.CredBackendVaultDB {
		return p.vaultProv
	}
	return p.storeProv
}

// errProvider returns a clear error for every call — used when a backend is misconfigured.
type errProvider struct{ reason string }

func (e *errProvider) GetReplicationPassword(_ context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}
func (e *errProvider) GetManagementPassword(_ context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}
func (e *errProvider) GetMonitorPassword(_ context.Context, c *store.Cluster) (string, []byte, error) {
	return "", nil, fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}
func (e *errProvider) SetReplicationPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}
func (e *errProvider) SetManagementPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}
func (e *errProvider) SetMonitorPassword(_ context.Context, c *store.Cluster, _ []byte) error {
	return fmt.Errorf("cluster %q: %s", c.Name, e.reason)
}

// ZeroBytes overwrites a byte slice with zeros to clear a secret from memory.
func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
