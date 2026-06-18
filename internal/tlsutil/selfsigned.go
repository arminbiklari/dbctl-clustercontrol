package tlsutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	certName    = "server.crt"
	keyName     = "server.key"
	certTTL     = 365 * 24 * time.Hour
	renewBefore = 30 * 24 * time.Hour // regenerate when fewer than 30 days remain
)

// EnsureSelfSigned returns paths to a self-signed ECDSA P-256 TLS cert+key
// inside dir. Existing files are reused when still valid; a fresh pair is
// generated otherwise. generated=true means new files were written to disk.
func EnsureSelfSigned(dir string) (certFile, keyFile string, generated bool, err error) {
	certFile = filepath.Join(dir, certName)
	keyFile = filepath.Join(dir, keyName)

	if isCertValid(certFile) {
		return certFile, keyFile, false, nil
	}

	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", "", false, fmt.Errorf("create TLS dir %q: %w", dir, err)
	}

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", false, fmt.Errorf("generate key: %w", err)
	}

	hostname, _ := os.Hostname()
	now := time.Now()

	tmpl := &x509.Certificate{
		SerialNumber: mustRandomSerial(),
		Subject: pkix.Name{
			Organization: []string{"dbctld"},
			CommonName:   hostname,
		},
		DNSNames:              []string{"localhost", hostname},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore:             now.Add(-time.Minute), // 1-min clock-skew buffer
		NotAfter:              now.Add(certTTL),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &privKey.PublicKey, privKey)
	if err != nil {
		return "", "", false, fmt.Errorf("sign certificate: %w", err)
	}
	if err = writePEM(certFile, "CERTIFICATE", certDER, 0644); err != nil {
		return "", "", false, err
	}

	keyDER, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return "", "", false, fmt.Errorf("marshal private key: %w", err)
	}
	if err = writePEM(keyFile, "EC PRIVATE KEY", keyDER, 0600); err != nil {
		return "", "", false, err
	}

	return certFile, keyFile, true, nil
}

// isCertValid reports whether the PEM file at path exists and will not expire
// within renewBefore.
func isCertValid(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	return time.Until(cert.NotAfter) > renewBefore
}

func writePEM(path, pemType string, der []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: pemType, Bytes: der})
}

func mustRandomSerial() *big.Int {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		panic("tlsutil: crypto/rand unavailable: " + err.Error())
	}
	return n
}
