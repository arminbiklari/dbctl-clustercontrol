package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/pmm"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// SettingsHandler manages application-level settings (currently the optional PMM
// observability integration). The PMM password is AES-256-GCM encrypted at rest
// and never returned to clients.
type SettingsHandler struct {
	repo   store.ClusterRepo
	cipher *crypto.Cipher // may be nil if no encryption key is configured
	log    *logger.Logger
}

func NewSettingsHandler(repo store.ClusterRepo, cipher *crypto.Cipher, log *logger.Logger) *SettingsHandler {
	return &SettingsHandler{repo: repo, cipher: cipher, log: log}
}

// pmmSettingsResponse is the client-facing shape — note the password is replaced
// by a boolean indicating whether one is stored.
type pmmSettingsResponse struct {
	Enabled         bool   `json:"pmm_enabled"`
	Address         string `json:"pmm_address"`
	Username        string `json:"pmm_username"`
	PasswordSet     bool   `json:"pmm_password_set"`
	TLSSkipVerify   bool   `json:"pmm_tls_skip_verify"`
	AnalyzerEnabled bool   `json:"pmm_analyzer_enabled"`
	LookbackDays    int    `json:"pmm_lookback_days"`
}

type pmmSettingsRequest struct {
	Enabled         bool    `json:"pmm_enabled"`
	Address         string  `json:"pmm_address"`
	Username        string  `json:"pmm_username"`
	Password        *string `json:"pmm_password"` // nil = leave unchanged; "" = clear
	TLSSkipVerify   bool    `json:"pmm_tls_skip_verify"`
	AnalyzerEnabled bool    `json:"pmm_analyzer_enabled"`
	LookbackDays    int     `json:"pmm_lookback_days"`
}

type moduleSettingsBody = store.ModuleSettings

// GetPMMSettings returns the stored PMM config with the password redacted.
// GET /api/v1/admin/settings/pmm
func (h *SettingsHandler) GetPMMSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondOK(w, pmmSettingsResponse{
		Enabled:         s.PMMEnabled,
		Address:         s.PMMAddress,
		Username:        s.PMMUsername,
		PasswordSet:     len(s.PMMPasswordEnc) > 0,
		TLSSkipVerify:   s.PMMTLSSkipVerify,
		AnalyzerEnabled: s.PMMAnalyzerEnabled,
		LookbackDays:    s.LookbackDays(),
	})
}

// UpdatePMMSettings persists PMM config. A nil password leaves the stored one
// unchanged; an empty string clears it.
// PUT /api/v1/admin/settings/pmm
func (h *SettingsHandler) UpdatePMMSettings(w http.ResponseWriter, r *http.Request) {
	var req pmmSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// Preserve advisor-analyzer config (a sibling field on the same settings row)
	// so saving PMM settings never silently re-enables disabled analyzers.
	var disabled []string
	var moduleSettings json.RawMessage
	if cur, err := h.repo.GetAppSettings(r.Context()); err == nil {
		disabled = cur.AnalyzerDisabled
		moduleSettings = cur.ModuleSettings
	}

	settings := &store.AppSettings{
		PMMEnabled:         req.Enabled,
		PMMAddress:         strings.TrimSpace(req.Address),
		PMMUsername:        strings.TrimSpace(req.Username),
		PMMTLSSkipVerify:   req.TLSSkipVerify,
		PMMAnalyzerEnabled: req.AnalyzerEnabled,
		PMMLookbackDays:    req.LookbackDays,
		AnalyzerDisabled:   disabled,
		ModuleSettings:     moduleSettings,
		PMMPasswordEnc:     nil, // nil => repo leaves existing password unchanged
	}

	if req.Password != nil {
		if *req.Password == "" {
			settings.PMMPasswordEnc = []byte{} // explicit clear
		} else {
			if h.cipher == nil {
				respondError(w, http.StatusServiceUnavailable,
					"cannot store PMM password: encryption key not configured (set DBCTL_ENCRYPTION_KEY)")
				return
			}
			enc, err := h.cipher.EncryptString(*req.Password)
			if err != nil {
				respondError(w, http.StatusInternalServerError, "encrypt password: "+err.Error())
				return
			}
			settings.PMMPasswordEnc = []byte(enc)
		}
	}

	if err := h.repo.UpsertAppSettings(r.Context(), settings); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetPMMSettings(w, r)
}

// advisorSettingsResponse / advisorSettingsRequest carry the per-analyzer
// enable/disable config (disabled analyzer keys == recommendation categories).
type advisorSettingsBody struct {
	AnalyzerDisabled []string `json:"analyzer_disabled"`
}

// GetAdvisorSettings returns which advisor analyzers are switched off.
// GET /api/v1/admin/settings/advisor
func (h *SettingsHandler) GetAdvisorSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	disabled := s.AnalyzerDisabled
	if disabled == nil {
		disabled = []string{}
	}
	respondOK(w, advisorSettingsBody{AnalyzerDisabled: disabled})
}

// UpdateAdvisorSettings persists the disabled-analyzer list, leaving PMM config
// (a sibling field on the same settings row) untouched.
// PUT /api/v1/admin/settings/advisor
func (h *SettingsHandler) UpdateAdvisorSettings(w http.ResponseWriter, r *http.Request) {
	var req advisorSettingsBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// Read-modify-write so existing PMM fields and password are preserved.
	cur, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cur.AnalyzerDisabled = normalizeKeys(req.AnalyzerDisabled)
	cur.PMMPasswordEnc = nil // nil => repo leaves the stored password unchanged

	if err := h.repo.UpsertAppSettings(r.Context(), cur); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetAdvisorSettings(w, r)
}

// GetModuleSettings returns panel-managed rollout settings for ecosystem modules.
// GET /api/v1/admin/settings/modules
func (h *SettingsHandler) GetModuleSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	settings, err := store.ParseModuleSettings(s.ModuleSettings)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "stored module settings invalid: "+err.Error())
		return
	}
	respondOK(w, settings)
}

// UpdateModuleSettings persists module rollout settings without touching PMM,
// advisor, or encrypted secret fields on the app_settings singleton row.
// PUT /api/v1/admin/settings/modules
func (h *SettingsHandler) UpdateModuleSettings(w http.ResponseWriter, r *http.Request) {
	var req moduleSettingsBody
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	req = store.NormalizeModuleSettings(req)
	if err := store.ValidateModuleSettings(req); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	raw, err := json.Marshal(req)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "marshal module settings: "+err.Error())
		return
	}
	cur, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cur.ModuleSettings = raw
	cur.PMMPasswordEnc = nil // nil => repo leaves the stored password unchanged
	if err := h.repo.UpsertAppSettings(r.Context(), cur); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.GetModuleSettings(w, r)
}

// normalizeKeys trims, drops blanks, and de-duplicates analyzer keys.
func normalizeKeys(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range in {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func ModuleFeatureMap(ctx context.Context, repo store.ClusterRepo, fallback map[string]bool) map[string]bool {
	out := make(map[string]bool, len(fallback))
	for k, v := range fallback {
		out[k] = v
	}
	if repo == nil {
		return out
	}
	s, err := repo.GetAppSettings(ctx)
	if err != nil {
		return out
	}
	if isEmptyModuleSettings(s.ModuleSettings) {
		return out
	}
	settings, err := store.ParseModuleSettings(s.ModuleSettings)
	if err != nil {
		if !errors.Is(err, store.ErrInvalidModuleSettings) {
			return out
		}
		return out
	}
	return settings.FeatureMap()
}

func isEmptyModuleSettings(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed == "" || trimmed == "null" || trimmed == "{}"
}

// TestPMMConnection verifies connectivity using either the supplied password or,
// if none is supplied, the stored one.
// POST /api/v1/admin/settings/pmm/test
func (h *SettingsHandler) TestPMMConnection(w http.ResponseWriter, r *http.Request) {
	var req pmmSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	stored, err := h.repo.GetAppSettings(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	address := strings.TrimSpace(req.Address)
	if address == "" {
		address = stored.PMMAddress
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		username = stored.PMMUsername
	}

	password := ""
	switch {
	case req.Password != nil && *req.Password != "":
		password = *req.Password
	case len(stored.PMMPasswordEnc) > 0 && h.cipher != nil:
		if pw, derr := h.cipher.DecryptString(string(stored.PMMPasswordEnc)); derr == nil {
			password = pw
		}
	}

	client, err := pmm.New(pmm.Config{
		Address:       address,
		Username:      username,
		Password:      password,
		TLSSkipVerify: req.TLSSkipVerify || stored.PMMTLSSkipVerify,
	})
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := client.TestConnection(ctx); err != nil {
		// Connection failures are an expected user-facing outcome, not a 500.
		respondJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	respondOK(w, map[string]any{"ok": true})
}

// PMMClientFromSettings builds a PMM client from stored settings, decrypting the
// password in-memory. Returns (nil, nil) when PMM is disabled or unconfigured so
// callers can treat that as "no enrichment". Never logs the password.
func PMMClientFromSettings(ctx context.Context, repo store.ClusterRepo, cipher *crypto.Cipher) (*pmm.Client, error) {
	s, err := repo.GetAppSettings(ctx)
	if err != nil {
		return nil, err
	}
	return PMMClientFor(s, cipher)
}

// PMMClientFor builds a PMM client from an already-fetched settings row,
// decrypting the password in-memory. Returns (nil, nil) when PMM is disabled or
// unconfigured so callers can treat that as "no enrichment". Never logs the password.
func PMMClientFor(s *store.AppSettings, cipher *crypto.Cipher) (*pmm.Client, error) {
	if s == nil || s.PMMAddress == "" || !(s.PMMEnabled || s.PMMAnalyzerEnabled) {
		return nil, nil
	}
	password := ""
	if len(s.PMMPasswordEnc) > 0 && cipher != nil {
		if pw, derr := cipher.DecryptString(string(s.PMMPasswordEnc)); derr == nil {
			password = pw
		}
	}
	return pmm.New(pmm.Config{
		Address:       s.PMMAddress,
		Username:      s.PMMUsername,
		Password:      password,
		TLSSkipVerify: s.PMMTLSSkipVerify,
	})
}
