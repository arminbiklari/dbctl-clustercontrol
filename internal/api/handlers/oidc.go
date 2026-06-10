package handlers

import (
	"errors"
	"net/http"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

const (
	oidcStateCookieName   = "dbctl_oidc_state"
	oidcStateCookiePath   = "/api/v1/auth/oidc"
	oidcStateCookieMaxAge = 300 // 5 minutes for the user to complete Keycloak login

	// SSO error codes passed as ?sso_error=<code> to the login page.
	ssoErrNotProvisioned = "not_provisioned"
	ssoErrInvalidToken   = "invalid_token"
	ssoErrInternal       = "internal"
)

// OIDCHandler serves the OIDC authorization code flow:
//
//	GET /auth/oidc/begin → redirect to Keycloak (sets state cookie)
//	GET /auth/oidc       → callback from Keycloak (exchanges code, issues session)
type OIDCHandler struct {
	provider      *auth.OIDCProvider
	svc           *auth.Service
	log           *logger.Logger
	autoProvision bool
}

// NewOIDCHandler constructs an OIDCHandler.
func NewOIDCHandler(provider *auth.OIDCProvider, svc *auth.Service, autoProvision bool, log *logger.Logger) *OIDCHandler {
	return &OIDCHandler{
		provider:      provider,
		svc:           svc,
		log:           log,
		autoProvision: autoProvision,
	}
}

// Begin initiates the OIDC flow: generates PKCE + state, stores them in a
// short-lived cookie, and redirects the browser to Keycloak.
func (h *OIDCHandler) Begin(w http.ResponseWriter, r *http.Request) {
	// Whitelist the prompt param: only "login" is forwarded to Keycloak (forces a
	// fresh login form on retry). Any other value is ignored to prevent OIDC
	// authorize-parameter injection via the query string.
	prompt := ""
	if r.URL.Query().Get("prompt") == "login" {
		prompt = "login"
	}
	authURL, cookieVal, err := h.provider.BeginFlow(prompt)
	if err != nil {
		h.log.Error().Err(err).Msg("oidc begin flow failed")
		http.Error(w, "SSO temporarily unavailable", http.StatusServiceUnavailable)
		return
	}

	// SameSite=Lax is required: the browser must include this cookie when
	// Keycloak redirects back to the callback URL (a cross-site top-level GET).
	// SameSite=Strict would strip the cookie on that redirect and break the flow.
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    cookieVal,
		Path:     oidcStateCookiePath,
		MaxAge:   oidcStateCookieMaxAge,
		HttpOnly: true,
		Secure:   requestIsTLS(r),
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, authURL, http.StatusFound)
}

// Callback handles the redirect from Keycloak after authentication.
// It validates state (CSRF), exchanges the code (PKCE), verifies the ID token,
// finds-or-provisions the dbctl user, sets the refresh cookie, and redirects
// to the SPA. Errors redirect to /?sso_error=1 so the login page can surface them.
func (h *OIDCHandler) Callback(w http.ResponseWriter, r *http.Request) {
	clearStateCookie := func() {
		http.SetCookie(w, &http.Cookie{
			Name:     oidcStateCookieName,
			Value:    "",
			Path:     oidcStateCookiePath,
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   requestIsTLS(r),
			SameSite: http.SameSiteLaxMode,
		})
	}

	fail := func(reason, code string) {
		h.log.Warn().Str("reason", reason).Msg("oidc callback rejected")
		clearStateCookie()
		http.Redirect(w, r, "/login?sso_error="+code, http.StatusFound)
	}

	// OAuth2 error sent by Keycloak (e.g. user cancelled).
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		fail("keycloak error: "+errParam+": "+r.URL.Query().Get("error_description"), ssoErrInvalidToken)
		return
	}

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		fail("missing code or state query parameters", ssoErrInvalidToken)
		return
	}

	stateCookie, err := r.Cookie(oidcStateCookieName)
	if err != nil || stateCookie.Value == "" {
		fail("missing or empty state cookie", ssoErrInvalidToken)
		return
	}

	userInfo, err := h.provider.Exchange(r.Context(), code, state, stateCookie.Value)
	if err != nil {
		h.log.Warn().Err(err).Msg("oidc token exchange failed")
		fail("token exchange failed", ssoErrInvalidToken)
		return
	}

	toks, err := h.svc.LoginOIDC(r.Context(), *userInfo, h.autoProvision)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrUserInactive):
			fail("account disabled", ssoErrNotProvisioned)
		case errors.Is(err, auth.ErrOIDCProvisioningDisabled):
			fail("user not provisioned — contact an admin", ssoErrNotProvisioned)
		default:
			h.log.Error().Err(err).Str("subject", userInfo.ExternalID).Msg("oidc login failed")
			fail("internal login error", ssoErrInternal)
		}
		return
	}

	h.log.Info().Str("user", toks.User.Username).Str("provider", "oidc").Msg("login")

	// Set refresh cookie (same settings as the local-login path).
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    toks.RefreshToken,
		Path:     refreshCookiePath,
		Expires:  toks.RefreshExpiresAt,
		MaxAge:   int(time.Until(toks.RefreshExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   requestIsTLS(r),
		SameSite: http.SameSiteStrictMode,
	})

	// Clear the state cookie after a successful exchange.
	clearStateCookie()

	// Redirect to the SPA root; the app's initialize() will silent-refresh and
	// pick up the session from the new refresh cookie.
	http.Redirect(w, r, "/", http.StatusFound)
}
