package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/auth"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// AccountHandler serves /api/v1/admin/users/* — management of dbctl login
// accounts (distinct from MySQL accounts handled by UserHandler). Admin-only;
// the route group is wrapped with the adminOnly RBAC middleware.
type AccountHandler struct {
	svc *auth.Service
	log *logger.Logger
}

func NewAccountHandler(svc *auth.Service, log *logger.Logger) *AccountHandler {
	return &AccountHandler{svc: svc, log: log}
}

// List returns all dbctl login accounts.
func (h *AccountHandler) List(w http.ResponseWriter, r *http.Request) {
	users, err := h.svc.ListUsers(r.Context())
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "could not list users", err)
		return
	}
	respondOK(w, users)
}

type createAccountRequest struct {
	Username string   `json:"username"`
	Password string   `json:"password"`
	Role     string   `json:"role"`
	Clusters []string `json:"clusters"`
}

// Create provisions a new login account. New accounts must change their
// password on first login.
func (h *AccountHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createAccountRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := validateLoginUsername(req.Username); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("target_username", req.Username)
		ac.Set("role", req.Role)
	}

	user, err := h.svc.CreateUser(r.Context(), auth.CreateUserInput{
		Username:           req.Username,
		Password:           req.Password,
		Role:               auth.Role(req.Role),
		Clusters:           req.Clusters,
		MustChangePassword: true,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	h.log.Info().Str("user", user.Username).Str("role", string(user.Role)).Msg("account created")
	respondCreated(w, user)
}

type updateAccountRequest struct {
	Role     string   `json:"role"`
	Clusters []string `json:"clusters"`
	IsActive bool     `json:"is_active"`
}

// Update changes a user's role, cluster ACL, and active state.
func (h *AccountHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.userID(w, r)
	if !ok {
		return
	}
	var req updateAccountRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.svc.UpdateUser(r.Context(), id, auth.Role(req.Role), req.Clusters, req.IsActive); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "user updated"})
}

type resetPasswordRequest struct {
	NewPassword string `json:"new_password"`
}

// ResetPassword sets a new password for a user and forces a change on next login.
func (h *AccountHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := h.userID(w, r)
	if !ok {
		return
	}
	var req resetPasswordRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("target_user_id", id.String())
	}
	if err := h.svc.ResetPassword(r.Context(), id, req.NewPassword); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "password reset — user must change it on next login"})
}

// Delete removes a login account.
func (h *AccountHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := h.userID(w, r)
	if !ok {
		return
	}
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("target_user_id", id.String())
	}
	if err := h.svc.DeleteUser(r.Context(), id); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "user deleted"})
}

// ── helpers ─────────────────────────────────────────────────────────────────

func (h *AccountHandler) userID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid user id")
		return uuid.Nil, false
	}
	return id, true
}

func (h *AccountHandler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUserExists):
		respondError(w, http.StatusConflict, "a user with that username already exists")
	case errors.Is(err, auth.ErrUserNotFound):
		respondError(w, http.StatusNotFound, "user not found")
	case errors.Is(err, auth.ErrWeakPassword):
		respondError(w, http.StatusBadRequest, "password must be at least 12 characters")
	case errors.Is(err, auth.ErrLastAdmin):
		respondError(w, http.StatusConflict, "cannot remove or demote the last active admin")
	default:
		respondInternal(w, h.log, http.StatusInternalServerError, "user operation failed", err)
	}
}

// validateLoginUsername permits letters, digits, dot, dash, underscore (3-64).
func validateLoginUsername(s string) error {
	if len(s) < 3 || len(s) > 64 {
		return errors.New("username must be 3-64 characters")
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return errors.New("username may contain only letters, digits, and . - _")
		}
	}
	return nil
}
