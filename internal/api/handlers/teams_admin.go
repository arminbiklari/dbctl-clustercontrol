package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/team"
)

// TeamHandler serves /api/v1/admin/teams/* — management of teams and their
// cluster/schema access. Admin-only; the route group is wrapped with adminOnly.
type TeamHandler struct {
	svc *team.Service
	log *logger.Logger
}

func NewTeamHandler(svc *team.Service, log *logger.Logger) *TeamHandler {
	return &TeamHandler{svc: svc, log: log}
}

// ── Teams ─────────────────────────────────────────────────────────────────────

func (h *TeamHandler) List(w http.ResponseWriter, r *http.Request) {
	teams, err := h.svc.ListTeams(r.Context())
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "list teams failed", err)
		return
	}
	respondOK(w, teams)
}

type createTeamRequest struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
}

func (h *TeamHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createTeamRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		respondError(w, http.StatusBadRequest, "name is required")
		return
	}
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("team_name", req.Name)
	}
	t, err := h.svc.CreateTeam(r.Context(), team.CreateTeamInput{
		Name:        req.Name,
		Description: req.Description,
		ParentID:    req.ParentID,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	h.log.Info().Str("team", t.Name).Msg("team created")
	respondCreated(w, t)
}

func (h *TeamHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	t, err := h.svc.GetTeam(r.Context(), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, t)
}

type updateTeamRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (h *TeamHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	var req updateTeamRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	t, err := h.svc.UpdateTeam(r.Context(), id, team.UpdateTeamInput{
		Name:        req.Name,
		Description: req.Description,
	})
	if err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, t)
}

func (h *TeamHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	if ac := apimiddleware.GetAuditCtx(r.Context()); ac != nil {
		ac.Set("team_id", id.String())
	}
	if err := h.svc.DeleteTeam(r.Context(), id); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "team deleted"})
}

// ── Members ───────────────────────────────────────────────────────────────────

func (h *TeamHandler) ListMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	members, err := h.svc.ListMembers(r.Context(), id)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "list members failed", err)
		return
	}
	respondOK(w, members)
}

type addMemberRequest struct {
	UserID uuid.UUID `json:"user_id"`
}

func (h *TeamHandler) AddMember(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	var req addMemberRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID == uuid.Nil {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}
	if err := h.svc.AddMember(r.Context(), teamID, req.UserID); err != nil {
		h.writeError(w, err)
		return
	}
	respondCreated(w, map[string]string{"message": "member added"})
}

func (h *TeamHandler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	if err := h.svc.RemoveMember(r.Context(), teamID, userID); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "member removed"})
}

// ── Cluster access ────────────────────────────────────────────────────────────

func (h *TeamHandler) ListClusterAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	access, err := h.svc.ListClusterAccess(r.Context(), id)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "list cluster access failed", err)
		return
	}
	respondOK(w, access)
}

type setClusterAccessRequest struct {
	Role string `json:"role"`
}

func (h *TeamHandler) SetClusterAccess(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	clusterID, err := uuid.Parse(chi.URLParam(r, "cluster_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid cluster_id")
		return
	}
	var req setClusterAccessRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !isValidRole(req.Role) {
		respondError(w, http.StatusBadRequest, "role must be viewer, operator, dba, or admin")
		return
	}
	if err := h.svc.SetClusterAccess(r.Context(), teamID, clusterID, req.Role); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "cluster access updated"})
}

func (h *TeamHandler) DeleteClusterAccess(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	clusterID, err := uuid.Parse(chi.URLParam(r, "cluster_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid cluster_id")
		return
	}
	if err := h.svc.DeleteClusterAccess(r.Context(), teamID, clusterID); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "cluster access removed"})
}

// ── Schema access ─────────────────────────────────────────────────────────────

func (h *TeamHandler) ListSchemaAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := h.teamID(w, r)
	if !ok {
		return
	}
	access, err := h.svc.ListSchemaAccess(r.Context(), id)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "list schema access failed", err)
		return
	}
	respondOK(w, access)
}

type setSchemaAccessRequest struct {
	ClusterID uuid.UUID `json:"cluster_id"`
	Schemas   []string  `json:"schemas"`
}

func (h *TeamHandler) SetSchemaAccess(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	var req setSchemaAccessRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ClusterID == uuid.Nil {
		respondError(w, http.StatusBadRequest, "cluster_id is required")
		return
	}
	if err := h.svc.SetSchemaAccess(r.Context(), teamID, req.ClusterID, req.Schemas); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "schema access updated"})
}

func (h *TeamHandler) DeleteSchemaAccess(w http.ResponseWriter, r *http.Request) {
	teamID, ok := h.teamID(w, r)
	if !ok {
		return
	}
	clusterID, err := uuid.Parse(chi.URLParam(r, "cluster_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid cluster_id")
		return
	}
	schema := chi.URLParam(r, "schema")
	if schema == "" {
		respondError(w, http.StatusBadRequest, "schema is required")
		return
	}
	if err := h.svc.DeleteSchemaAccess(r.Context(), teamID, clusterID, schema); err != nil {
		h.writeError(w, err)
		return
	}
	respondOK(w, map[string]string{"message": "schema access removed"})
}

// ── User teams endpoint (/auth/me/teams) ──────────────────────────────────────

func (h *TeamHandler) MyTeams(w http.ResponseWriter, r *http.Request) {
	user := apimiddleware.GetUser(r)
	if user == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	memberships, err := h.svc.UserTeams(r.Context(), user.Username)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "get user teams failed", err)
		return
	}
	ea, err := h.svc.EffectiveAccess(r.Context(), user.Username)
	if err != nil {
		respondInternal(w, h.log, http.StatusInternalServerError, "get effective access failed", err)
		return
	}
	respondOK(w, map[string]any{
		"memberships":     memberships,
		"cluster_roles":   ea.ClusterRoles,
		"allowed_schemas": ea.AllowedSchemas,
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

func (h *TeamHandler) teamID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid team id")
		return uuid.Nil, false
	}
	return id, true
}

func (h *TeamHandler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, team.ErrTeamNotFound):
		respondError(w, http.StatusNotFound, "team not found")
	case errors.Is(err, team.ErrTeamExists):
		respondError(w, http.StatusConflict, "a team with that name already exists")
	case errors.Is(err, team.ErrTooManyLevels):
		respondError(w, http.StatusBadRequest, "sub-teams cannot have sub-teams (max 2 levels)")
	case errors.Is(err, team.ErrHasSubTeams):
		respondError(w, http.StatusConflict, "cannot delete a team that has sub-teams")
	case errors.Is(err, team.ErrMemberNotFound):
		respondError(w, http.StatusNotFound, "member not found in team")
	case errors.Is(err, team.ErrNoClusterAccess):
		respondError(w, http.StatusNotFound, "no cluster access grant found")
	default:
		respondInternal(w, h.log, http.StatusInternalServerError, "team operation failed", err)
	}
}

func isValidRole(role string) bool {
	switch role {
	case "viewer", "operator", "dba", "admin":
		return true
	}
	return false
}
