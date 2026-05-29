package credentials

// encryptVaultBlock is a test-only helper that produces an Ansible Vault 1.1 AES256
// compatible block from plaintext + password. It mirrors the algorithm in decryptVaultBlock
// so we can run round-trip tests without needing ansible-vault installed.
//
// NOT for production use — only compiled when running tests.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

func encryptVaultBlock(plaintext, password []byte) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating salt: %w", err)
	}

	derived := pbkdf2.Key(password, salt, pbkdf2Iterations, pbkdf2KeyLen, sha256.New)
	defer ZeroBytes(derived)

	aesKey := derived[0:32]
	hmacKey := derived[32:64]
	iv := derived[64:80]

	aesBlock, err := aes.NewCipher(aesKey)
	if err != nil {
		return "", err
	}

	ciphertext := make([]byte, len(plaintext))
	stream := cipher.NewCTR(aesBlock, iv)
	stream.XORKeyStream(ciphertext, plaintext)

	// HMAC over hex-encoded ciphertext (same as ansible-vault)
	mac := hmac.New(sha256.New, hmacKey)
	mac.Write([]byte(hex.EncodeToString(ciphertext)))
	sig := mac.Sum(nil)

	// blob = salt || hmac || ciphertext
	blob := append(salt, sig...)
	blob = append(blob, ciphertext...)

	hexBlob := hex.EncodeToString(blob)

	// Split into 36-character lines (ansible-vault convention)
	var lines []string
	lines = append(lines, "$ANSIBLE_VAULT;1.1;AES256")
	for i := 0; i < len(hexBlob); i += 36 {
		end := i + 36
		if end > len(hexBlob) {
			end = len(hexBlob)
		}
		lines = append(lines, hexBlob[i:end])
	}
	return strings.Join(lines, "\n"), nil
}
