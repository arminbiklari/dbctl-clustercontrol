package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

type AlertingHandler struct {
	repo   store.ClusterRepo
	engine *alerting.Engine
	cipher *crypto.Cipher
	log    *logger.Logger
}

func NewAlertingHandler(repo store.ClusterRepo, engine *alerting.Engine, cipher *crypto.Cipher, log *logger.Logger) *AlertingHandler {
	return &AlertingHandler{repo: repo, engine: engine, cipher: cipher, log: log}
}

type contactPointRequest struct {
	ID      string          `json:"id,omitempty"`
	Name    string          `json:"name"`
	Kind    string          `json:"kind"`
	Config  json.RawMessage `json:"config"`
	Secret  *string         `json:"secret,omitempty"`
	Enabled bool            `json:"enabled"`
}

type contactPointResponse struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Config    json.RawMessage `json:"config"`
	SecretSet bool            `json:"secret_set"`
	Enabled   bool            `json:"enabled"`
	CreatedAt any             `json:"created_at"`
	UpdatedAt any             `json:"updated_at"`
}

func (h *AlertingHandler) ListContactPoints(w http.ResponseWriter, r *http.Request) {
	points, err := h.repo.ListAlertContactPoints(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]contactPointResponse, 0, len(points))
	for _, cp := range points {
		out = append(out, contactPointDTO(cp))
	}
	respondOK(w, out)
}

func (h *AlertingHandler) UpsertContactPoint(w http.ResponseWriter, r *http.Request) {
	var req contactPointRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cp, err := h.contactFromRequest(r.Context(), req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.repo.UpsertAlertContactPoint(r.Context(), cp); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, contactPointDTO(cp))
}

func (h *AlertingHandler) UpdateContactPoint(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid contact point id")
		return
	}
	var req contactPointRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.ID = id.String()
	cp, err := h.contactFromRequest(r.Context(), req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.repo.UpsertAlertContactPoint(r.Context(), cp); errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "contact point not found")
		return
	} else if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, contactPointDTO(cp))
}

func (h *AlertingHandler) DeleteContactPoint(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid contact point id")
		return
	}
	if err := h.repo.DeleteAlertContactPoint(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "contact point not found")
		return
	} else if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"status": "deleted"})
}

func (h *AlertingHandler) TestContactPoint(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid contact point id")
		return
	}
	cp, err := h.repo.GetAlertContactPoint(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "contact point not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.engine == nil {
		respondError(w, http.StatusServiceUnavailable, "alert engine unavailable")
		return
	}
	if err := h.engine.TestContact(r.Context(), cp); err != nil {
		respondError(w, http.StatusBadGateway, err.Error())
		return
	}
	respondOK(w, map[string]string{"status": "sent"})
}

func (h *AlertingHandler) ListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.repo.ListAlertRules(r.Context(), chi.URLParam(r, "cluster"), false)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, rules)
}

func (h *AlertingHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	respondOK(w, alerting.Catalog())
}

func (h *AlertingHandler) UpsertRule(w http.ResponseWriter, r *http.Request) {
	cluster := chi.URLParam(r, "cluster")
	var rule store.AlertRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rule.ClusterName = cluster
	normalizeRule(&rule)
	if err := validateRule(&rule); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := alerting.ValidateRule(&rule); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.repo.UpsertAlertRule(r.Context(), &rule); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, rule)
}

func (h *AlertingHandler) UpdateRule(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	var rule store.AlertRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rule.ID = id
	rule.ClusterName = chi.URLParam(r, "cluster")
	normalizeRule(&rule)
	if err := validateRule(&rule); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := alerting.ValidateRule(&rule); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.repo.UpsertAlertRule(r.Context(), &rule); errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "rule not found")
		return
	} else if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, rule)
}

func (h *AlertingHandler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	if err := h.repo.DeleteAlertRule(r.Context(), chi.URLParam(r, "cluster"), id); errors.Is(err, store.ErrNotFound) {
		respondError(w, http.StatusNotFound, "rule not found")
		return
	} else if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, map[string]string{"status": "deleted"})
}

func (h *AlertingHandler) ListEvents(w http.ResponseWriter, r *http.Request) {
	events, err := h.repo.ListAlertEvents(r.Context(), chi.URLParam(r, "cluster"), r.URL.Query().Get("active") == "true", queryLimit(r, 100, 1000))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, events)
}

func (h *AlertingHandler) ListNotifications(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.ListAlertNotifications(r.Context(), chi.URLParam(r, "cluster"), queryLimit(r, 100, 1000))
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, items)
}

func (h *AlertingHandler) contactFromRequest(ctx context.Context, req contactPointRequest) (*store.AlertContactPoint, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("name is required")
	}
	switch req.Kind {
	case "email", "webhook", "mattermost":
	default:
		return nil, errors.New("kind must be email, webhook, or mattermost")
	}
	if len(req.Config) == 0 {
		req.Config = json.RawMessage(`{}`)
	}
	cp := &store.AlertContactPoint{Name: name, Kind: req.Kind, Config: req.Config, Enabled: req.Enabled}
	if req.ID != "" {
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return nil, errors.New("invalid contact point id")
		}
		cp.ID = id
	}
	if req.Secret != nil {
		if *req.Secret == "" {
			cp.SecretEnc = []byte{}
		} else {
			if h.cipher == nil {
				return nil, errors.New("encryption key not configured")
			}
			enc, err := h.cipher.EncryptString(*req.Secret)
			if err != nil {
				return nil, err
			}
			cp.SecretEnc = []byte(enc)
		}
	} else if cp.ID != uuid.Nil {
		cur, err := h.repo.GetAlertContactPoint(ctx, cp.ID)
		if err == nil {
			cp.SecretEnc = cur.SecretEnc
		}
	}
	return cp, nil
}

func contactPointDTO(cp *store.AlertContactPoint) contactPointResponse {
	return contactPointResponse{
		ID: cp.ID, Name: cp.Name, Kind: cp.Kind, Config: cp.Config,
		SecretSet: len(cp.SecretEnc) > 0, Enabled: cp.Enabled,
		CreatedAt: cp.CreatedAt, UpdatedAt: cp.UpdatedAt,
	}
}

func normalizeRule(rule *store.AlertRule) {
	rule.Name = strings.TrimSpace(rule.Name)
	if rule.RuleType == "" {
		rule.RuleType = "metric_threshold"
	}
	if rule.Operator == "" {
		rule.Operator = ">"
	}
	if rule.Severity == "" {
		rule.Severity = "warning"
	}
	if rule.WindowSeconds <= 0 {
		rule.WindowSeconds = 300
	}
	if len(rule.Labels) == 0 {
		rule.Labels = json.RawMessage(`{}`)
	}
	rule.Beta = true
}

func validateRule(rule *store.AlertRule) error {
	if rule.Name == "" {
		return errors.New("name is required")
	}
	switch rule.RuleType {
	case "metric_threshold", "incident_threshold", "query_advisor":
		if rule.MetricKey == "" {
			return errors.New("metric_key is required")
		}
		if rule.Threshold == nil {
			return errors.New("threshold is required")
		}
	case "report_delivery":
	default:
		return errors.New("invalid rule_type")
	}
	switch rule.Operator {
	case ">", ">=", "<", "<=", "==", "!=":
	default:
		return errors.New("invalid operator")
	}
	switch rule.Severity {
	case "critical", "warning", "info":
	default:
		return errors.New("invalid severity")
	}
	return nil
}
