package credentials

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/pbkdf2"

	"github.com/wallex/dbctl/config"
	"github.com/wallex/dbctl/internal/inventory"
)

const (
	// vaultHeader is the first line of every Ansible Vault block.
	vaultHeader = "$ANSIBLE_VAULT"

	// Ansible vault uses PBKDF2-HMAC-SHA256 with these parameters.
	pbkdf2Iterations = 10000
	pbkdf2KeyLen     = 80 // 32 (key) + 32 (hmac key) + 16 (IV) = 80 bytes
	pbkdf2SaltLen    = 32

	// Ciphertext layout within the decrypted hex blob:
	// [32 bytes salt][32 bytes HMAC][rest = ciphertext (AES-256-CTR)]
	saltLen    = 32
	hmacLen    = 32
)

// AnsibleVaultProvider decrypts secrets that are embedded in the Ansible inventory
// as !vault blocks. It reads the vault password once from an environment variable
// at construction time, derives keys, and zeros the password bytes on Close().
type AnsibleVaultProvider struct {
	// vaultPassword holds the raw vault password bytes.
	// It is zeroed by Close().
	vaultPassword []byte
}

// newAnsibleVaultProvider reads the vault password from the configured env var.
func newAnsibleVaultProvider(cfg *config.AnsibleVaultConfig) (*AnsibleVaultProvider, error) {
	envVar := cfg.PasswordEnvVar
	if envVar == "" {
		envVar = "ANSIBLE_VAULT_PASSWORD"
	}

	pw := os.Getenv(envVar)
	if pw == "" {
		return nil, fmt.Errorf(
			"ansible vault password not found in env var %q; "+
				"set it before running dbctl or configure credentials.ansible_vault.password_env_var",
			envVar,
		)
	}

	return &AnsibleVaultProvider{
		vaultPassword: []byte(pw),
	}, nil
}

// DecryptVaultSecret decrypts an Ansible Vault-encrypted VaultSecret and returns the plaintext.
// The caller must zero the returned slice after use with credentials.ZeroBytes().
func (p *AnsibleVaultProvider) DecryptVaultSecret(_ context.Context, secret inventory.VaultSecret) ([]byte, error) {
	if secret.IsEmpty() {
		return nil, fmt.Errorf("vault secret is empty")
	}
	return decryptVaultBlock([]byte(secret.Raw), p.vaultPassword)
}

// GetSecret is not supported for AnsibleVaultProvider.
// Named secrets are resolved by decrypting inline vault blocks in the inventory.
func (p *AnsibleVaultProvider) GetSecret(_ context.Context, key string) ([]byte, error) {
	return nil, fmt.Errorf("GetSecret(%q): not supported by ansible_vault provider; use DecryptVaultSecret with an inventory.VaultSecret", key)
}

// Close zeros the vault password from memory.
func (p *AnsibleVaultProvider) Close() error {
	ZeroBytes(p.vaultPassword)
	return nil
}

// decryptVaultBlock decrypts a full vault block string using the given password.
//
// Vault block format:
//
//	$ANSIBLE_VAULT;1.1;AES256[;VAULT_ID]
//	<hex-encoded ciphertext blob>
//
// The ciphertext blob (after hex-decode) is:
//
//	[32 bytes salt][32 bytes HMAC-SHA256][N bytes AES-256-CTR ciphertext]
//
// Key derivation: PBKDF2-HMAC-SHA256(password, salt, 10000 iterations, 80 bytes)
//
//	derived[0:32]  = AES key
//	derived[32:64] = HMAC key
//	derived[64:80] = IV (counter)
func decryptVaultBlock(block, password []byte) ([]byte, error) {
	lines := strings.Split(strings.TrimSpace(string(block)), "\n")
	if len(lines) < 2 {
		return nil, fmt.Errorf("invalid vault block: too short")
	}

	// Validate and parse header
	header := strings.TrimSpace(lines[0])
	if !strings.HasPrefix(header, vaultHeader) {
		return nil, fmt.Errorf("invalid vault header: %q", header)
	}
	parts := strings.Split(header, ";")
	if len(parts) < 3 {
		return nil, fmt.Errorf("invalid vault header format: %q", header)
	}
	if parts[1] != "1.1" {
		return nil, fmt.Errorf("unsupported vault version %q (only 1.1 supported)", parts[1])
	}
	if parts[2] != "AES256" {
		return nil, fmt.Errorf("unsupported vault cipher %q (only AES256 supported)", parts[2])
	}

	// Join the remaining lines (the hex ciphertext blob), removing all whitespace
	hexBlob := strings.Join(lines[1:], "")
	hexBlob = strings.ReplaceAll(hexBlob, " ", "")
	hexBlob = strings.ReplaceAll(hexBlob, "\t", "")

	blob, err := hex.DecodeString(hexBlob)
	if err != nil {
		return nil, fmt.Errorf("decoding vault hex: %w", err)
	}

	if len(blob) < saltLen+hmacLen+1 {
		return nil, fmt.Errorf("vault blob too short (%d bytes)", len(blob))
	}

	salt := blob[:saltLen]
	storedHMAC := blob[saltLen : saltLen+hmacLen]
	ciphertext := blob[saltLen+hmacLen:]

	// Key derivation
	derived := pbkdf2.Key(password, salt, pbkdf2Iterations, pbkdf2KeyLen, sha256.New)
	defer ZeroBytes(derived)

	aesKey := derived[0:32]
	hmacKey := derived[32:64]
	iv := derived[64:80]

	// Verify HMAC before decrypting (authenticate-then-decrypt)
	mac := hmac.New(sha256.New, hmacKey)
	mac.Write([]byte(hex.EncodeToString(ciphertext)))
	expectedHMAC := mac.Sum(nil)

	if !hmac.Equal(storedHMAC, expectedHMAC) {
		return nil, fmt.Errorf("vault HMAC verification failed: wrong vault password or corrupted data")
	}

	// Decrypt AES-256-CTR
	aesBlock, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, fmt.Errorf("creating AES cipher: %w", err)
	}

	plaintext := make([]byte, len(ciphertext))
	stream := cipher.NewCTR(aesBlock, iv)
	stream.XORKeyStream(plaintext, ciphertext)

	// Strip trailing newline / null padding
	plaintext = []byte(strings.TrimRight(string(plaintext), "\x00\n\r"))

	return plaintext, nil
}
