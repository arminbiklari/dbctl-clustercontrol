package middleware

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"time"
)

// maxSignedBody caps the request body read during signature verification to
// guard against memory-exhaustion DoS (CWE-770).
const maxSignedBody = 10 << 20 // 10 MiB

// signatureWindow is the maximum age of a signed request. A short window limits
// the replay surface (CWE-294).
const signatureWindow = 30 * time.Second

// RequestSignerMiddleware validates HMAC-SHA256 request signatures
// Expects headers: X-API-Key, X-Signature, X-Timestamp
func RequestSignerMiddleware(secret string) func(http.Handler) http.Handler {
	if secret == "" {
		// If no secret configured, skip signature validation
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip signature check for GET requests (no body to sign)
			if r.Method == http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}

			// Extract headers
			signature := r.Header.Get("X-Signature")
			timestamp := r.Header.Get("X-Timestamp")

			if signature == "" || timestamp == "" {
				http.Error(w, "missing signature or timestamp", http.StatusBadRequest)
				return
			}

			// Validate timestamp (must be within 5 minutes)
			ts, err := time.Parse(time.RFC3339, timestamp)
			if err != nil {
				http.Error(w, "invalid timestamp format", http.StatusBadRequest)
				return
			}

			// Reject both future-dated and stale timestamps; the absolute value
			// keeps the replay window symmetric around server time.
			if age := time.Since(ts); age > signatureWindow || age < -signatureWindow {
				http.Error(w, "request timestamp outside allowed window", http.StatusUnauthorized)
				return
			}

			// Read and verify body signature, bounding the read to avoid OOM.
			body, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody))
			if err != nil {
				http.Error(w, "failed to read request body", http.StatusBadRequest)
				return
			}

			// Calculate expected signature. The canonical path includes the raw
			// query string so query parameters cannot be tampered with in transit.
			path := r.URL.Path
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			message := fmt.Sprintf("%s\n%s\n%s\n%s",
				r.Method,
				path,
				string(body),
				timestamp,
			)

			expectedSig := computeSignature(secret, message)

			// Compare signatures (constant-time)
			if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
				http.Error(w, "invalid signature", http.StatusUnauthorized)
				return
			}

			// Restore body so downstream handlers can read it.
			r.Body = io.NopCloser(bytes.NewReader(body))

			next.ServeHTTP(w, r)
		})
	}
}

// computeSignature generates HMAC-SHA256 signature
func computeSignature(secret, message string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(message))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// VerifySignature validates a signature
func VerifySignature(secret, message, signature string) bool {
	expected := computeSignature(secret, message)
	return hmac.Equal([]byte(signature), []byte(expected))
}
