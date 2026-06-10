package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// OIDCConfig holds Keycloak / OIDC provider configuration.
type OIDCConfig struct {
	Enabled bool

	// Issuer is the Keycloak realm URL, e.g. https://keycloak.example.com/realms/myrealm
	Issuer string

	// ClientID / ClientSecret identify this application in Keycloak.
	// ClientSecret may be a direct value or resolved from ClientSecretEnv.
	ClientID        string
	ClientSecret    string
	ClientSecretEnv string // env var name; fallback when ClientSecret is empty

	// RedirectURI must exactly match the URI registered in Keycloak.
	RedirectURI string

	// Scopes to request (default: openid email profile).
	Scopes []string

	// RoleMappings maps Keycloak role names to dbctl roles.
	// Realm roles and the client's resource roles are both checked.
	RoleMappings map[string]string

	// DefaultRole is assigned to OIDC users with no matching Keycloak role.
	DefaultRole string

	// AutoProvision creates a dbctl account on first OIDC login.
	AutoProvision bool
}

func (c OIDCConfig) resolveClientSecret() string {
	if c.ClientSecret != "" {
		return c.ClientSecret
	}
	if c.ClientSecretEnv != "" {
		return os.Getenv(c.ClientSecretEnv)
	}
	return ""
}

// OIDCUserInfo is the identity extracted from the Keycloak ID token, ready for
// find-or-provision by the auth service.
type OIDCUserInfo struct {
	ExternalID string   // Keycloak sub (stable, opaque)
	Username   string   // preferred_username or email
	Email      string
	Role       Role
	Clusters   []string
}

// oidcDiscovery is the well-known OpenID configuration document.
type oidcDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

// oidcTokenResponse is the JSON body returned by the token endpoint.
type oidcTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

// oidcIDTokenClaims is the subset of JWT claims we need from the Keycloak ID token.
type oidcIDTokenClaims struct {
	Subject           string          `json:"sub"`
	Issuer            string          `json:"iss"`
	Audience          json.RawMessage `json:"aud"` // string or []string
	Expiry            int64           `json:"exp"`
	IssuedAt          int64           `json:"iat"`
	Email             string          `json:"email"`
	PreferredUsername string          `json:"preferred_username"`
	RealmAccess       struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
	ResourceAccess map[string]struct {
		Roles []string `json:"roles"`
	} `json:"resource_access"`
}

func (c *oidcIDTokenClaims) hasAudience(clientID string) bool {
	// Keycloak may send aud as a plain string (single audience) or an array.
	var s string
	if json.Unmarshal(c.Audience, &s) == nil {
		return s == clientID
	}
	var arr []string
	if json.Unmarshal(c.Audience, &arr) == nil {
		for _, a := range arr {
			if a == clientID {
				return true
			}
		}
	}
	return false
}

// jwksDoc is the JSON Web Key Set returned by the JWKS endpoint.
type jwksDoc struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"` // "RSA"
	Use string `json:"use"` // "sig"
	Kid string `json:"kid"`
	Alg string `json:"alg"` // "RS256"
	N   string `json:"n"`   // base64url modulus
	E   string `json:"e"`   // base64url exponent
}

// OIDCProvider handles the OAuth2/OIDC authorization code flow with PKCE.
// It is safe for concurrent use after Initialize returns.
type OIDCProvider struct {
	cfg        OIDCConfig
	httpClient *http.Client

	mu              sync.RWMutex
	discovery       *oidcDiscovery
	keys            map[string]*rsa.PublicKey
	keysRefreshedAt time.Time

	refreshMu sync.Mutex // serialize concurrent JWKS refresh attempts
}

// NewOIDCProvider creates an OIDC provider. Call Initialize before using it.
func NewOIDCProvider(cfg OIDCConfig) *OIDCProvider {
	return &OIDCProvider{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		keys:       make(map[string]*rsa.PublicKey),
	}
}

// Initialize fetches the OIDC discovery document and JWKS. Must be called
// once at startup before BeginFlow or Exchange.
func (p *OIDCProvider) Initialize(ctx context.Context) error {
	if err := p.fetchDiscovery(ctx); err != nil {
		return fmt.Errorf("oidc discovery: %w", err)
	}
	if err := p.refreshJWKS(ctx); err != nil {
		return fmt.Errorf("oidc jwks: %w", err)
	}
	return nil
}

// BeginFlow generates PKCE parameters + state and returns the Keycloak
// authorization URL and a cookie value that encodes both (state:verifier).
// The caller must set this as a short-lived, HttpOnly, SameSite=Lax cookie
// scoped to the callback path.
// prompt=login is always sent so Keycloak re-authenticates the user on every SSO
// login. This guarantees credential entry after a dbctl logout (the Keycloak IdP
// session cookie may still be live, but Keycloak is forced to show its login form
// anyway), closing the "log out then log straight back in" hole.
func (p *OIDCProvider) BeginFlow() (authURL, stateCookieValue string, err error) {
	state, err := generateToken(16)
	if err != nil {
		return "", "", err
	}
	verifier, err := generateToken(32)
	if err != nil {
		return "", "", err
	}

	// PKCE S256: code_challenge = BASE64URL(SHA256(code_verifier))
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	scopes := p.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "email", "profile"}
	}

	p.mu.RLock()
	authEndpoint := p.discovery.AuthorizationEndpoint
	p.mu.RUnlock()

	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {p.cfg.ClientID},
		"redirect_uri":          {p.cfg.RedirectURI},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"prompt":                {"login"}, // always re-authenticate (see doc above)
	}

	return authEndpoint + "?" + params.Encode(), state + ":" + verifier, nil
}

// Exchange validates the CSRF state, performs the PKCE token exchange, verifies
// the ID token, and returns the user identity. cookieValue must be the value
// previously set by BeginFlow.
func (p *OIDCProvider) Exchange(ctx context.Context, code, callbackState, cookieValue string) (*OIDCUserInfo, error) {
	parts := strings.SplitN(cookieValue, ":", 2)
	if len(parts) != 2 {
		return nil, errors.New("invalid oidc state cookie")
	}
	expectedState, verifier := parts[0], parts[1]

	if subtle.ConstantTimeCompare([]byte(callbackState), []byte(expectedState)) != 1 {
		return nil, errors.New("oidc state mismatch — possible CSRF")
	}

	tr, err := p.exchangeCode(ctx, code, verifier)
	if err != nil {
		return nil, fmt.Errorf("code exchange: %w", err)
	}
	if tr.IDToken == "" {
		return nil, errors.New("provider returned no id_token")
	}

	claims, err := p.verifyIDToken(ctx, tr.IDToken)
	if err != nil {
		return nil, fmt.Errorf("id_token: %w", err)
	}

	username := claims.PreferredUsername
	if username == "" {
		username = claims.Email
	}
	if username == "" {
		username = claims.Subject
	}

	return &OIDCUserInfo{
		ExternalID: claims.Subject,
		Username:   username,
		Email:      claims.Email,
		Role:       p.mapRole(claims),
		Clusters:   []string{},
	}, nil
}

// ── Internal helpers ─────────────────────────────────────────────────────────

func (p *OIDCProvider) fetchDiscovery(ctx context.Context) error {
	discoveryURL := strings.TrimRight(p.cfg.Issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("discovery endpoint returned HTTP %d", resp.StatusCode)
	}
	var doc oidcDiscovery
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&doc); err != nil {
		return err
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return errors.New("incomplete oidc discovery document")
	}

	p.mu.Lock()
	p.discovery = &doc
	p.mu.Unlock()
	return nil
}

func (p *OIDCProvider) refreshJWKS(ctx context.Context) error {
	// Serialize refresh calls; skip if already refreshed within the last 30 seconds.
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	p.mu.RLock()
	recent := time.Since(p.keysRefreshedAt) < 30*time.Second
	p.mu.RUnlock()
	if recent {
		return nil
	}

	p.mu.RLock()
	jwksURI := ""
	if p.discovery != nil {
		jwksURI = p.discovery.JWKSURI
	}
	p.mu.RUnlock()

	if jwksURI == "" {
		if err := p.fetchDiscovery(ctx); err != nil {
			return err
		}
		p.mu.RLock()
		jwksURI = p.discovery.JWKSURI
		p.mu.RUnlock()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var doc jwksDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return err
	}

	newKeys := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		if k.Kty != "RSA" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		pub, err := parseRSAPublicKey(k)
		if err != nil {
			continue
		}
		newKeys[k.Kid] = pub
	}

	p.mu.Lock()
	p.keys = newKeys
	p.keysRefreshedAt = time.Now()
	p.mu.Unlock()
	return nil
}

func (p *OIDCProvider) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	p.mu.RLock()
	pub := p.keys[kid]
	p.mu.RUnlock()

	if pub != nil {
		return pub, nil
	}

	// kid not in cache — Keycloak may have rotated keys; refresh once and retry.
	if err := p.refreshJWKS(ctx); err != nil {
		return nil, fmt.Errorf("refreshing jwks: %w", err)
	}

	p.mu.RLock()
	pub = p.keys[kid]
	p.mu.RUnlock()

	if pub == nil {
		return nil, fmt.Errorf("%w: no key with kid=%q in jwks", ErrInvalidToken, kid)
	}
	return pub, nil
}

func (p *OIDCProvider) verifyIDToken(ctx context.Context, idToken string) (*oidcIDTokenClaims, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, ErrInvalidToken
	}
	if hdr.Alg != "RS256" {
		return nil, fmt.Errorf("%w: id_token alg %q, expected RS256", ErrInvalidToken, hdr.Alg)
	}

	pub, err := p.getKey(ctx, hdr.Kid)
	if err != nil {
		return nil, err
	}

	// Verify RS256 signature: sha256(header.payload) then rsa.VerifyPKCS1v15.
	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		return nil, fmt.Errorf("%w: RS256 signature invalid", ErrInvalidToken)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var claims oidcIDTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrInvalidToken
	}

	// Validate standard claims.
	if claims.Issuer != p.cfg.Issuer {
		return nil, fmt.Errorf("%w: issuer mismatch (got %q)", ErrInvalidToken, claims.Issuer)
	}
	if !claims.hasAudience(p.cfg.ClientID) {
		return nil, fmt.Errorf("%w: client_id %q not in aud", ErrInvalidToken, p.cfg.ClientID)
	}
	if time.Now().Unix() >= claims.Expiry {
		return nil, fmt.Errorf("%w: id_token expired", ErrInvalidToken)
	}

	return &claims, nil
}

func (p *OIDCProvider) exchangeCode(ctx context.Context, code, verifier string) (*oidcTokenResponse, error) {
	p.mu.RLock()
	tokenEndpoint := p.discovery.TokenEndpoint
	p.mu.RUnlock()

	body := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.cfg.RedirectURI},
		"client_id":     {p.cfg.ClientID},
		"client_secret": {p.cfg.resolveClientSecret()},
		"code_verifier": {verifier},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(body.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))

	if resp.StatusCode != http.StatusOK {
		var errBody struct {
			Error string `json:"error"`
			Desc  string `json:"error_description"`
		}
		_ = json.Unmarshal(raw, &errBody)
		if errBody.Error != "" {
			return nil, fmt.Errorf("token endpoint: %s: %s", errBody.Error, errBody.Desc)
		}
		return nil, fmt.Errorf("token endpoint returned HTTP %d", resp.StatusCode)
	}

	var tr oidcTokenResponse
	if err := json.Unmarshal(raw, &tr); err != nil {
		return nil, fmt.Errorf("parsing token response: %w", err)
	}
	return &tr, nil
}

func (p *OIDCProvider) mapRole(claims *oidcIDTokenClaims) Role {
	// Check realm roles first, then the client's resource roles.
	for _, r := range claims.RealmAccess.Roles {
		if mapped, ok := p.cfg.RoleMappings[r]; ok {
			return Role(mapped)
		}
	}
	if ra, ok := claims.ResourceAccess[p.cfg.ClientID]; ok {
		for _, r := range ra.Roles {
			if mapped, ok := p.cfg.RoleMappings[r]; ok {
				return Role(mapped)
			}
		}
	}
	if p.cfg.DefaultRole != "" {
		return Role(p.cfg.DefaultRole)
	}
	return RoleViewer
}

// parseRSAPublicKey builds an *rsa.PublicKey from the base64url-encoded n and e
// fields of a JWK. No external libraries needed — stdlib crypto/rsa + math/big.
func parseRSAPublicKey(k jwkKey) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, fmt.Errorf("decoding JWK n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil {
		return nil, fmt.Errorf("decoding JWK e: %w", err)
	}

	n := new(big.Int).SetBytes(nBytes)
	e := 0
	for _, b := range eBytes {
		e = (e << 8) | int(b)
	}
	if e == 0 {
		return nil, errors.New("invalid RSA exponent in JWK")
	}

	// Reject undersized moduli. A signing key below 2048 bits is factorable and
	// must never be trusted, even if the JWKS (served by Keycloak over TLS) is
	// otherwise authentic — this guards against an IdP misconfiguration.
	if n.BitLen() < 2048 {
		return nil, fmt.Errorf("RSA key too small: %d bits (minimum 2048)", n.BitLen())
	}

	return &rsa.PublicKey{N: n, E: e}, nil
}
