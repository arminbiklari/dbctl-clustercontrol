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
	envVar := cfg.EncryptionKeyEnv
	if envVar == "" {
		envVar = "DBCTL_ENCRYPTION_KEY"
	}
	raw := os.Getenv(envVar)
	if raw == "" {
		return nil, fmt.Errorf(
			"store credential backend: %q env var is not set\n"+
				"Generate one with: openssl rand -base64 32\n"+
				"Then: export %s=\"<value>\"",
			envVar, envVar,
		)
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		// Try raw bytes if not valid base64
		key = []byte(raw)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf(
			"store credential backend: encryption key must be 32 bytes; got %d (base64-decode from %q)",
			len(key), envVar,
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
	mgmtUser := c.ManagementUser
	if mgmtUser == "" {
		mgmtUser = c.ReplicationUser
	}
	if len(mgmtEnc) == 0 {
		// No management password stored — fall back to replication password.
		replEnc, _, _ := p.repo.GetEncryptedPasswords(ctx, c.ID)
		if len(replEnc) == 0 {
			return mgmtUser, []byte{}, nil
		}
		pwd, err := decrypt(p.key, replEnc)
		if err != nil {
			return "", nil, fmt.Errorf("store backend: decrypt fallback password: %w", err)
		}
		return mgmtUser, pwd, nil
	}
	pwd, err := decrypt(p.key, mgmtEnc)
	if err != nil {
		return "", nil, fmt.Errorf("store backend: decrypt management password: %w", err)
	}
	return mgmtUser, pwd, nil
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
