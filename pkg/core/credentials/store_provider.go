package credentials

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"os"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// storeProvider reads and writes AES-256-GCM encrypted credentials from PostgreSQL.
// Encrypted format: nonce (12 bytes) || ciphertext.
type storeProvider struct {
	repo store.ClusterRepo
	key  []byte // 32-byte AES key
}

func newStoreProvider(cfg Config, repo store.ClusterRepo) (*storeProvider, error) {
	// Direct value takes precedence; fall back to env-var indirection.
	raw := cfg.EncryptionKey
	if raw == "" {
		envVar := cfg.EncryptionKeyEnv
		if envVar == "" {
			envVar = "DBCTL_ENCRYPTION_KEY"
		}
		raw = os.Getenv(envVar)
		if raw == "" {
			return nil, fmt.Errorf(
				"store credential backend: encryption key not set\n"+
					"Set credentials.encryption_key in config.yaml or export %s\n"+
					"Generate one with: openssl rand -base64 32",
				envVar,
			)
		}
	}
	// Require a valid base64-encoded key. Accepting the raw string as a fallback
	// would let short/weak values masquerade as a 32-byte AES-256 key (CWE-321).
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf(
			"store credential backend: encryption key must be base64-encoded (generate with: openssl rand -base64 32): %w",
			err,
		)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf(
			"store credential backend: encryption key must be 32 bytes after base64-decode; got %d",
			len(key),
		)
	}
	return &storeProvider{repo: repo, key: key}, nil
}

func (p *storeProvider) GetReplicationPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	replEnc, _, err := p.repo.GetEncryptedPasswords(ctx, c.ID)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: get encrypted replication password: %w", err)
	}
	if len(replEnc) == 0 {
		// No password stored yet — return empty (allows passwordless local MySQL).
		return c.ReplicationUser, []byte{}, nil
	}
	pwd, err := decrypt(p.key, replEnc)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: decrypt replication password: %w", err)
	}
	return c.ReplicationUser, pwd, nil
}

func (p *storeProvider) GetManagementPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	_, mgmtEnc, err := p.repo.GetEncryptedPasswords(ctx, c.ID)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: get encrypted management password: %w", err)
	}
	// When no distinct management user is configured, management operations run
	// as the replication account and legitimately reuse its credential.
	if c.ManagementUser == "" || c.ManagementUser == c.ReplicationUser {
		return p.GetReplicationPassword(ctx, c)
	}

	// A distinct management user MUST have its own password. Silently reusing the
	// replication password for a different account violates least privilege
	// (CWE-272) and can grant the replication user management-level access.
	if len(mgmtEnc) == 0 {
		return "", nil, fmt.Errorf(
			"store backend: management password not configured for cluster %q "+
				"(distinct management user %q requires its own password)",
			c.Name, c.ManagementUser,
		)
	}
	pwd, err := decrypt(p.key, mgmtEnc)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: decrypt management password: %w", err)
	}
	return c.ManagementUser, pwd, nil
}

func (p *storeProvider) SetReplicationPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	enc, err := encrypt(p.key, pwd)
	if err != nil {
		return fmt.Errorf("store backend: encrypt replication password: %w", err)
	}
	return p.repo.SetEncryptedReplicationPassword(ctx, c.ID, enc)
}

func (p *storeProvider) SetManagementPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	enc, err := encrypt(p.key, pwd)
	if err != nil {
		return fmt.Errorf("store backend: encrypt management password: %w", err)
	}
	return p.repo.SetEncryptedManagementPassword(ctx, c.ID, enc)
}

func (p *storeProvider) GetMonitorPassword(ctx context.Context, c *store.Cluster) (string, []byte, error) {
	// No fallback to management/replication credentials: monitoring must run under a
	// dedicated least-privilege account. Unmigrated clusters fail closed so the
	// operator configures a monitor user (Settings → Credentials).
	if c.MonitorUser == "" {
		return "", nil, fmt.Errorf("store backend: cluster %q: %w", c.Name, ErrMonitorUserNotConfigured)
	}
	enc, err := p.repo.GetEncryptedMonitorPassword(ctx, c.ID)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: get encrypted monitor password: %w", err)
	}
	if len(enc) == 0 {
		// monitor_user set but no password stored yet — fail closed, no fallback.
		return "", nil, fmt.Errorf("store backend: cluster %q monitor password missing: %w", c.Name, ErrMonitorUserNotConfigured)
	}
	pwd, err := decrypt(p.key, enc)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: decrypt monitor password: %w", err)
	}
	return c.MonitorUser, pwd, nil
}

func (p *storeProvider) SetMonitorPassword(ctx context.Context, c *store.Cluster, pwd []byte) error {
	enc, err := encrypt(p.key, pwd)
	if err != nil {
		return fmt.Errorf("store backend: encrypt monitor password: %w", err)
	}
	return p.repo.SetEncryptedMonitorPassword(ctx, c.ID, enc)
}

// encrypt encrypts plaintext with AES-256-GCM.
// Output format: nonce (12 bytes) || ciphertext.
func encrypt(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generating nonce: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	return append(nonce, ciphertext...), nil
}

// decrypt decrypts an AES-256-GCM blob produced by encrypt.
func decrypt(key, blob []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(blob) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, ciphertext := blob[:nonceSize], blob[nonceSize:]

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("AES-GCM decrypt failed: %w", err)
	}
	return plaintext, nil
}
