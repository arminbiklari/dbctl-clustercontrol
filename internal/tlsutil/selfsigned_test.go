package tlsutil

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureSelfSigned_GeneratesValidCert(t *testing.T) {
	dir := t.TempDir()

	certFile, keyFile, generated, err := EnsureSelfSigned(dir)
	if err != nil {
		t.Fatalf("EnsureSelfSigned: %v", err)
	}
	if !generated {
		t.Error("expected generated=true on first call")
	}
	if certFile == "" || keyFile == "" {
		t.Error("expected non-empty file paths")
	}

	// Files must exist.
	if _, err := os.Stat(certFile); err != nil {
		t.Errorf("cert file missing: %v", err)
	}
	if _, err := os.Stat(keyFile); err != nil {
		t.Errorf("key file missing: %v", err)
	}

	// Must load as a valid TLS pair.
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatalf("LoadX509KeyPair: %v", err)
	}
	if len(pair.Certificate) == 0 {
		t.Error("certificate chain is empty")
	}

	// Key file must be mode 0600.
	info, _ := os.Stat(keyFile)
	if info.Mode().Perm() != 0600 {
		t.Errorf("key file perm: want 0600, got %o", info.Mode().Perm())
	}
}

func TestEnsureSelfSigned_ReusesExisting(t *testing.T) {
	dir := t.TempDir()

	if _, _, _, err := EnsureSelfSigned(dir); err != nil {
		t.Fatal(err)
	}

	// Second call must reuse and report generated=false.
	certFile, keyFile, generated, err := EnsureSelfSigned(dir)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if generated {
		t.Error("expected generated=false on second call")
	}
	if certFile == "" || keyFile == "" {
		t.Error("expected non-empty paths on reuse")
	}
}

func TestEnsureSelfSigned_RegeneratesInvalidCert(t *testing.T) {
	dir := t.TempDir()

	// Write a corrupt/invalid PEM so isCertValid returns false.
	certPath := filepath.Join(dir, certName)
	if err := os.WriteFile(certPath, []byte("not a valid pem"), 0644); err != nil {
		t.Fatal(err)
	}

	_, _, generated, err := EnsureSelfSigned(dir)
	if err != nil {
		t.Fatalf("EnsureSelfSigned with invalid cert: %v", err)
	}
	if !generated {
		t.Error("expected generated=true when existing cert is invalid")
	}
}
