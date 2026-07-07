package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// enrichAuditCtx is a convenience helper that adds key/value details when the
// audit middleware is in the chain (no-op otherwise).
func enrichAuditCtx(r *http.Request, key string, val interface{}) {
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set(key, val)
	}
}

// refreshCookieName is the httpOnly cookie carrying the rotating refresh token.
// Its Path scopes it to the auth endpoints so it is never sent with ordinary
// API calls (which authenticate via the Bearer access token instead).
const refreshCookieName = "dbctl_refresh"
const refreshCookiePath = "/api/v1/auth"

// AuthHandler serves /api/v1/auth/* (login, refresh, logout, me, password).
type AuthHandler struct {
	svc *auth.Service
	log *logger.Logger
}

func NewAuthHandler(svc *auth.Service, log *logger.Logger) *AuthHandler {
	return &AuthHandler{svc: svc, log: log}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// tokenResponse is returned by login and refresh. The refresh token itself is
// NOT in the body — it lives only in the httpOnly cookie.
type tokenResponse struct {
	AccessToken        string      `json:"access_token"`
	TokenType          string      `json:"token_type"`
	ExpiresIn          int         `json:"expires_in"` // seconds until access token expiry
	MustChangePassword bool        `json:"must_change_password"`
	User               *publicUser `json:"user"`
}

type publicUser struct {
	Username string   `json:"username"`
	Role     string   `json:"role"`
	Clusters []string `json:"clusters"`
}

// Login authenticates a username/password and issues tokens.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		respondError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	// Tell audit middleware the attempted username before auth resolves.
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.SetUsername(req.Username)
		ac.Set("username_attempted", req.Username)
	}

	toks, err := h.svc.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		enrichAuditCtx(r, "success", false)
		h.writeAuthError(w, r, err)
		return
	}

	enrichAuditCtx(r, "success", true)
	h.setRefreshCookie(w, r, toks.RefreshToken, toks.RefreshExpiresAt)
	h.log.Info().Str("user", toks.User.Username).Msg("login")
	respondOK(w, h.tokenResponse(toks))
}

// Refresh rotates the refresh cookie and issues a new access token.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(refreshCookieName)
	if err != nil || c.Value == "" {
		respondError(w, http.StatusUnauthorized, "no active session")
		return
	}
	toks, err := h.svc.Refresh(r.Context(), c.Value)
	if err != nil {
		h.clearRefreshCookie(w, r)
		h.writeAuthError(w, r, err)
		return
	}
	h.setRefreshCookie(w, r, toks.RefreshToken, toks.RefreshExpiresAt)
	respondOK(w, h.tokenResponse(toks))
}

// Logout revokes the refresh token and clears the cookie.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(refreshCookieName); err == nil {
		h.svc.Logout(r.Context(), c.Value)
	}
	h.clearRefreshCookie(w, r)
	respondOK(w, map[string]string{"message": "logged out"})
}

// Me returns the authenticated user's identity (from the verified token plus
// the must-change-password flag from the store).
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	u := apimiddleware.GetUser(r)
	if u == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	resp := map[string]any{
		"username":             u.Username,
		"role":                 string(u.Role),
		"clusters":             u.Clusters,
		"must_change_password": false,
	}
	if stored, err := h.svc.GetUserByUsername(r.Context(), u.Username); err == nil {
		resp["must_change_password"] = stored.MustChangePassword
	}
	respondOK(w, resp)
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// ChangePassword updates the authenticated user's own password.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	u := apimiddleware.GetUser(r)
	if u == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req changePasswordRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	stored, err := h.svc.GetUserByUsername(r.Context(), u.Username)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := h.svc.ChangePassword(r.Context(), stored.ID, req.CurrentPassword, req.NewPassword); err != nil {
		h.writeAuthError(w, r, err)
		return
	}
	// Password change revoked all sessions; clear our own cookie too.
	h.clearRefreshCookie(w, r)
	h.log.Info().Str("user", u.Username).Msg("password changed")
	respondOK(w, map[string]string{"message": "password changed — please log in again"})
}

// ── helpers ─────────────────────────────────────────────────────────────────

func (h *AuthHandler) tokenResponse(t *auth.Tokens) tokenResponse {
	return tokenResponse{
		AccessToken:        t.AccessToken,
		TokenType:          "Bearer",
		ExpiresIn:          int(time.Until(t.AccessExpiresAt).Seconds()),
		MustChangePassword: t.User.MustChangePassword,
		User: &publicUser{
			Username: t.User.Username,
			Role:     string(t.User.Role),
			Clusters: t.User.Clusters,
		},
	}
}

// setRefreshCookie writes the refresh token as an httpOnly, Secure (when the
// request is over TLS), SameSite=Strict cookie. SameSite=Strict blocks the
// cookie on cross-site requests, mitigating CSRF; HttpOnly keeps it out of
// reach of JavaScript/XSS; Secure restricts it to HTTPS.
func (h *AuthHandler) setRefreshCookie(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows original scheme/proxy; dev HTTP intentionally supported.
		Name:     refreshCookieName,
		Value:    value,
		Path:     refreshCookiePath,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   requestIsTLS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *AuthHandler) clearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows original scheme/proxy; dev HTTP intentionally supported.
		Name:     refreshCookieName,
		Value:    "",
		Path:     refreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   requestIsTLS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

// requestIsTLS reports whether the original client connection was HTTPS,
// honouring the X-Forwarded-Proto header set by a terminating proxy (nginx).
func requestIsTLS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// writeAuthError maps auth errors to HTTP statuses without leaking which part
// of the credential check failed.
func (h *AuthHandler) writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		respondError(w, http.StatusUnauthorized, "invalid username or password")
	case errors.Is(err, auth.ErrUserInactive):
		respondError(w, http.StatusForbidden, "account is disabled")
	case errors.Is(err, auth.ErrInvalidToken):
		respondError(w, http.StatusUnauthorized, "session expired — please log in again")
	case errors.Is(err, auth.ErrWeakPassword):
		respondError(w, http.StatusBadRequest, "password must be at least 12 characters")
	default:
		respondInternal(w, h.log, http.StatusInternalServerError, "authentication error", err)
	}
}
