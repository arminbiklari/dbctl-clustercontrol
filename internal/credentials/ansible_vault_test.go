package credentials

import (
	"context"
	"os"
	"testing"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/inventory"
)

// TestDecryptVaultBlock verifies round-trip encrypt→decrypt using the
// Ansible Vault 1.1 AES256 algorithm implemented in this package.
// This test requires no external tooling (no ansible-vault binary needed).
func TestDecryptVaultBlock(t *testing.T) {
	t.Run("round_trip", func(t *testing.T) {
		password := []byte("testpassword")
		plaintext := []byte("supersecretpassword")

		block, err := encryptVaultBlock(plaintext, password)
		if err != nil {
			t.Fatalf("encryptVaultBlock: %v", err)
		}

		got, err := decryptVaultBlock([]byte(block), password)
		if err != nil {
			t.Fatalf("decryptVaultBlock: %v", err)
		}
		if string(got) != string(plaintext) {
			t.Errorf("round-trip: got %q, want %q", got, plaintext)
		}
	})

	t.Run("round_trip_unicode", func(t *testing.T) {
		password := []byte("پسورد-فارسی")
		plaintext := []byte("رمز-عبور-پایگاه-داده")

		block, err := encryptVaultBlock(plaintext, password)
		if err != nil {
			t.Fatalf("encryptVaultBlock: %v", err)
		}
		got, err := decryptVaultBlock([]byte(block), password)
		if err != nil {
			t.Fatalf("decryptVaultBlock: %v", err)
		}
		if string(got) != string(plaintext) {
			t.Errorf("round-trip unicode: got %q, want %q", got, plaintext)
		}
	})

	t.Run("wrong_password", func(t *testing.T) {
		block, err := encryptVaultBlock([]byte("secret"), []byte("rightpassword"))
		if err != nil {
			t.Fatalf("encryptVaultBlock: %v", err)
		}
		_, err = decryptVaultBlock([]byte(block), []byte("wrongpassword"))
		if err == nil {
			t.Fatal("expected HMAC error with wrong password")
		}
	})

	t.Run("empty_block", func(t *testing.T) {
		_, err := decryptVaultBlock([]byte(""), []byte("pw"))
		if err == nil {
			t.Fatal("expected error for empty block")
		}
	})

	t.Run("unsupported_version", func(t *testing.T) {
		_, err := decryptVaultBlock([]byte("$ANSIBLE_VAULT;2.0;AES256\naabbcc"), []byte("pw"))
		if err == nil {
			t.Fatal("expected error for unsupported version")
		}
	})
}

func TestAnsibleVaultProvider_MissingEnvVar(t *testing.T) {
	os.Unsetenv("TEST_VAULT_KEY_MISSING")
	cfg := &config.AnsibleVaultConfig{PasswordEnvVar: "TEST_VAULT_KEY_MISSING"}
	_, err := newAnsibleVaultProvider(cfg)
	if err == nil {
		t.Fatal("expected error when env var is not set")
	}
}

func TestAnsibleVaultProvider_DecryptEmpty(t *testing.T) {
	os.Setenv("TEST_VAULT_KEY", "testpassword")
	defer os.Unsetenv("TEST_VAULT_KEY")

	cfg := &config.AnsibleVaultConfig{PasswordEnvVar: "TEST_VAULT_KEY"}
	prov, err := newAnsibleVaultProvider(cfg)
	if err != nil {
		t.Fatalf("creating provider: %v", err)
	}
	defer prov.Close()

	_, err = prov.DecryptVaultSecret(context.Background(), inventory.EmptyVaultSecret)
	if err == nil {
		t.Fatal("expected error for empty vault secret")
	}
}

func TestZeroBytes(t *testing.T) {
	b := []byte("secret-password-do-not-log")
	ZeroBytes(b)
	for i, v := range b {
		if v != 0 {
			t.Errorf("byte at index %d not zeroed: got %d", i, v)
		}
	}
}
