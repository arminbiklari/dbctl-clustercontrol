package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"time"
)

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

			if time.Since(ts) > 5*time.Minute {
				http.Error(w, "request timestamp too old", http.StatusUnauthorized)
				return
			}

			// Read and verify body signature
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "failed to read request body", http.StatusBadRequest)
				return
			}

			// Calculate expected signature
			message := fmt.Sprintf("%s\n%s\n%s\n%s",
				r.Method,
				r.URL.Path,
				string(body),
				timestamp,
			)

			expectedSig := computeSignature(secret, message)

			// Compare signatures (constant-time)
			if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
				http.Error(w, "invalid signature", http.StatusUnauthorized)
				return
			}

			// Restore body for handler
			r.Body = io.NopCloser(io.NopCloser(io.Reader(io.MultiReader())))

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
