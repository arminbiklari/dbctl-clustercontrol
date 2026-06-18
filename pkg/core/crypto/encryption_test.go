package crypto

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestNewCipherKeyLength(t *testing.T) {
	// Test invalid key lengths
	tests := []struct {
		keyLen int
		valid  bool
	}{
		{16, false},
		{24, false},
		{32, true},
		{64, false},
	}

	for _, tt := range tests {
		key := make([]byte, tt.keyLen)
		_, err := NewCipher(key)
		if (err == nil) != tt.valid {
			t.Errorf("key length %d: expected valid=%v, got error=%v", tt.keyLen, tt.valid, err)
		}
	}
}

func TestEncryptDecrypt(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	plaintext := []byte("secret message")
	encrypted, err := cipher.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}

	if encrypted == "" {
		t.Fatal("expected non-empty encrypted value")
	}

	decrypted, err := cipher.Decrypt(encrypted)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}

	if !bytes.Equal(plaintext, decrypted) {
		t.Errorf("expected %q, got %q", plaintext, decrypted)
	}
}

func TestEncryptDecryptString(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	plaintext := "secret password"
	encrypted, err := cipher.EncryptString(plaintext)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}

	decrypted, err := cipher.DecryptString(encrypted)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}

	if plaintext != decrypted {
		t.Errorf("expected %q, got %q", plaintext, decrypted)
	}
}

func TestDifferentEncryptionsProduceDifferentResults(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	plaintext := "same message"
	encrypted1, _ := cipher.Encrypt([]byte(plaintext))
	encrypted2, _ := cipher.Encrypt([]byte(plaintext))

	// Due to random nonce, same plaintext should encrypt differently
	if encrypted1 == encrypted2 {
		t.Error("expected different ciphertexts for same plaintext (due to random nonce)")
	}

	// But both should decrypt to the same plaintext
	decrypted1, _ := cipher.Decrypt(encrypted1)
	decrypted2, _ := cipher.Decrypt(encrypted2)

	if string(decrypted1) != string(decrypted2) {
		t.Error("expected decryptions to match")
	}
}

func TestDecryptWithWrongKey(t *testing.T) {
	key1 := make([]byte, 32)
	rand.Read(key1)
	key2 := make([]byte, 32)
	rand.Read(key2)

	cipher1, _ := NewCipher(key1)
	cipher2, _ := NewCipher(key2)

	plaintext := "secret"
	encrypted, _ := cipher1.Encrypt([]byte(plaintext))

	// Try to decrypt with wrong key
	_, err := cipher2.Decrypt(encrypted)
	if err == nil {
		t.Error("expected decrypt with wrong key to fail")
	}
}

func TestDecryptInvalidBase64(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	// Invalid base64
	_, err := cipher.Decrypt("not-valid-base64!!!***")
	if err == nil {
		t.Error("expected decrypt of invalid base64 to fail")
	}
}

func TestDecryptTooShort(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	// Encrypt something to understand nonce size
	plaintext := "test"
	encrypted, _ := cipher.Encrypt([]byte(plaintext))

	// Decrypt a truncated version
	decrypted, _ := cipher.Decrypt(encrypted)
	truncated, _ := cipher.Encrypt(decrypted[:len(decrypted)/2])

	_, err := cipher.Decrypt(truncated[:4])
	if err == nil {
		t.Error("expected decrypt of too-short ciphertext to fail")
	}
}

func TestLargeMessages(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)

	cipher, _ := NewCipher(key)

	// Test with large plaintext (1MB)
	plaintext := make([]byte, 1024*1024)
	rand.Read(plaintext)

	encrypted, err := cipher.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("encrypt large message failed: %v", err)
	}

	decrypted, err := cipher.Decrypt(encrypted)
	if err != nil {
		t.Fatalf("decrypt large message failed: %v", err)
	}

	if !bytes.Equal(plaintext, decrypted) {
		t.Error("decrypted large message doesn't match original")
	}
}

func BenchmarkEncrypt(b *testing.B) {
	key := make([]byte, 32)
	rand.Read(key)
	cipher, _ := NewCipher(key)
	plaintext := []byte("this is a test message for benchmarking")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cipher.Encrypt(plaintext)
	}
}

func BenchmarkDecrypt(b *testing.B) {
	key := make([]byte, 32)
	rand.Read(key)
	cipher, _ := NewCipher(key)
	plaintext := []byte("this is a test message for benchmarking")

	encrypted, _ := cipher.Encrypt(plaintext)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cipher.Decrypt(encrypted)
	}
}
