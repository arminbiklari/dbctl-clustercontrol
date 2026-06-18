package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Claims is the JWT payload for an access token. Field names follow the OIDC /
// RFC-7519 conventions so a future Keycloak issuer can be a drop-in: a verifier
// for Keycloak-issued tokens would populate the same struct.
type Claims struct {
	Subject  string   `json:"sub"` // username
	Role     Role     `json:"role"`
	Clusters []string `json:"clusters"`
	IssuedAt int64    `json:"iat"`
	Expiry   int64    `json:"exp"`
}

// jwtHeader is fixed: we only ever issue and accept HS256. Pinning the algorithm
// eliminates the "alg:none" and RS/HS confusion attack classes (CWE-347).
type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

var b64 = base64.RawURLEncoding

// signToken builds a signed HS256 JWT for the given claims.
func signToken(secret []byte, c Claims) (string, error) {
	hdr, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	signingInput := b64.EncodeToString(hdr) + "." + b64.EncodeToString(payload)
	sig := hmacSHA256(secret, signingInput)
	return signingInput + "." + b64.EncodeToString(sig), nil
}

// parseToken verifies the signature and expiry and returns the claims.
// It only accepts HS256; any other alg (including "none") is rejected.
func parseToken(secret []byte, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	hdrBytes, err := b64.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, ErrInvalidToken
	}
	if hdr.Alg != "HS256" {
		return nil, fmt.Errorf("%w: unexpected alg %q", ErrInvalidToken, hdr.Alg)
	}

	// Recompute and constant-time compare the signature before trusting payload.
	signingInput := parts[0] + "." + parts[1]
	expected := hmacSHA256(secret, signingInput)
	got, err := b64.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}
	if subtle.ConstantTimeCompare(expected, got) != 1 {
		return nil, ErrInvalidToken
	}

	payload, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, ErrInvalidToken
	}
	if time.Now().Unix() >= c.Expiry {
		return nil, ErrInvalidToken
	}
	return &c, nil
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}
