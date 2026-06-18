package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// AIAdvisorHandler serves the Smart Performance Advisor (phase 2): on-demand
// LLM-generated advice and the latest persisted AI performance score. The advisor
// may be nil when the AI feature is disabled — advice requests then return 503,
// while score reads still work against historical rows.
type AIAdvisorHandler struct {
	advisor *ai.Advisor
	repo    store.ClusterRepo
	log     *logger.Logger
}

// NewAIAdvisorHandler builds the AI advisor handler. advisor may be nil.
func NewAIAdvisorHandler(advisor *ai.Advisor, repo store.ClusterRepo, log *logger.Logger) *AIAdvisorHandler {
	return &AIAdvisorHandler{advisor: advisor, repo: repo, log: log}
}

type aiAdviceRequest struct {
	Topic string `json:"topic"`
}

type aiAdviceResponse struct {
	Topic        string   `json:"topic"`
	Advice       string   `json:"advice"`
	Model        string   `json:"model"`
	TokensUsed   int64    `json:"tokens_used"`
	RedactedSpan int      `json:"redacted_count"`
	RedactedKind []string `json:"redacted_kinds"`
}

// GetAdvice runs a synchronous LLM advice request for one node. The body selects
// the topic (slow_query|index|security|innodb|metrics|all). The raw prompt is
// never logged; only the topic, token usage, and redaction summary are audited.
func (h *AIAdvisorHandler) GetAdvice(w http.ResponseWriter, r *http.Request) {
	if h.advisor == nil {
		respondError(w, http.StatusServiceUnavailable, "AI advisor is not configured (set ai.enabled)")
		return
	}

	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	// The body is a single small JSON object; cap it so a misbehaving client
	// can't stream an arbitrarily large payload into the decoder.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)

	var req aiAdviceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	topic, err := ai.ParseTopic(req.Topic)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Label the audit entry before the LLM call so failed attempts are also
	// recorded as ai.advice (usage/redaction are added on success below).
	ac := apimiddleware.GetAuditCtx(r.Context())
	if ac != nil {
		ac.SetAction("ai.advice")
		ac.Set("topic", string(topic))
	}

	// Team schema ACL: a schema-restricted caller must not receive advice built
	// from evidence about schemas outside their grant (mirrors advisor.go).
	var schemaAllowed ai.SchemaFilter
	if apimiddleware.SchemaRestricted(r) {
		httpReq := r
		schemaAllowed = func(schema string) bool { return apimiddleware.IsSchemaAllowed(httpReq, schema) }
	}

	advice, err := h.advisor.Advise(r.Context(), clusterName, hostname, topic, schemaAllowed)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster or node not found")
			return
		}
		h.log.Warn().Err(err).Str("cluster", clusterName).Str("node", hostname).
			Str("topic", string(topic)).Msg("ai advice failed")
		// Surface a actionable message when the model is slow (local Ollama, large model).
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			respondError(w, http.StatusGatewayTimeout,
				"AI model timed out — raise ai.timeout in config.yaml (current default: 120s) or use a smaller/faster model")
			return
		}
		// Upstream gateway rate limit / key exhaustion. Return 429 with a clean
		// message rather than the raw gateway JSON.
		if isRateLimited(err) {
			respondError(w, http.StatusTooManyRequests,
				"AI gateway is rate limited — all upstream model keys are exhausted. Wait for the limit to reset or add more keys.")
			return
		}
		respondError(w, http.StatusBadGateway, "AI advisor request failed: "+err.Error())
		return
	}

	if ac != nil {
		ac.Set("model", advice.Model)
		ac.Set("tokens_used", advice.Usage.TotalTokens)
		ac.Set("redacted_count", advice.Redaction.Masked)
	}

	respondOK(w, aiAdviceResponse{
		Topic:        string(advice.Topic),
		Advice:       advice.Advice,
		Model:        advice.Model,
		TokensUsed:   advice.Usage.TotalTokens,
		RedactedSpan: advice.Redaction.Masked,
		RedactedKind: advice.Redaction.Categories,
	})
}

// anomalyResponse is one Incident Radar event surfaced to the UI.
type anomalyResponse struct {
	Metric          string   `json:"metric"`
	Kind            string   `json:"kind"`
	Severity        string   `json:"severity"`
	Score           float64  `json:"score"`
	Observed        *float64 `json:"observed,omitempty"`
	Baseline        *float64 `json:"baseline,omitempty"`
	Unit            string   `json:"unit,omitempty"`
	Description     string   `json:"description"`
	StartedAt       string   `json:"started_at"`
	LastSeenAt      string   `json:"last_seen_at"`
	Active          bool     `json:"active"`
	Assessment      string   `json:"assessment,omitempty"`
	AssessmentModel string   `json:"assessment_model,omitempty"`
	AssessedAt      string   `json:"assessed_at,omitempty"`
}

type anomaliesEnvelope struct {
	Anomalies []anomalyResponse `json:"anomalies"`
}

// GetAnomalies returns the Incident Radar events for a node (active by default, or
// including recently-resolved within the `since` window). Viewer-readable: the
// statistical detection carries no sensitive data, and any LLM assessment was
// produced from already-redacted evidence.
func (h *AIAdvisorHandler) GetAnomalies(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	since := 24 * time.Hour
	if v := r.URL.Query().Get("since"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 && d <= 7*24*time.Hour {
			since = d
		}
	}
	activeOnly := r.URL.Query().Get("active") != "false"

	events, err := h.repo.ListAnomalyEvents(r.Context(), clusterName, hostname, time.Now().Add(-since), activeOnly)
	if err != nil {
		h.log.Warn().Err(err).Str("cluster", clusterName).Str("node", hostname).Msg("anomaly list failed")
		respondError(w, http.StatusInternalServerError, "failed to read anomalies")
		return
	}

	out := make([]anomalyResponse, 0, len(events))
	for _, e := range events {
		ar := anomalyResponse{
			Metric: e.Metric, Kind: e.Kind, Severity: e.Severity, Score: e.Score,
			Observed: e.Observed, Baseline: e.Baseline, Unit: e.Unit, Description: e.Description,
			StartedAt:  e.StartedAt.UTC().Format(time.RFC3339),
			LastSeenAt: e.LastSeenAt.UTC().Format(time.RFC3339),
			Active:     e.ResolvedAt == nil,
		}
		if e.Assessment != nil {
			ar.Assessment = *e.Assessment
		}
		if e.AssessmentModel != nil {
			ar.AssessmentModel = *e.AssessmentModel
		}
		if e.AssessedAt != nil {
			ar.AssessedAt = e.AssessedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, ar)
	}
	respondOK(w, anomaliesEnvelope{Anomalies: out})
}

// isTimeout detects network/HTTP timeout errors that don't unwrap to
// context.DeadlineExceeded (e.g. url.Error wrapping a timeout).
func isTimeout(err error) bool {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return urlErr.Timeout()
	}
	return false
}

// isRateLimited detects upstream LLM gateway rate-limit / key-exhaustion errors.
// The openai-go SDK and proxy gateways surface these as HTTP 429 with varying
// bodies, so match the wrapped error text rather than a specific SDK type.
func isRateLimited(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "429") ||
		strings.Contains(s, "too many requests") ||
		strings.Contains(s, "rate limit") ||
		strings.Contains(s, "models exhausted")
}

type aiScorePoint struct {
	Score      int    `json:"score"`
	ComputedAt string `json:"computed_at"`
}

type aiScoreResponse struct {
	Score      int            `json:"score"`
	Subscores  map[string]int `json:"subscores,omitempty"`
	Rationale  string         `json:"rationale"`
	Model      string         `json:"model"`
	ComputedAt string         `json:"computed_at"`
	History    []aiScorePoint `json:"history,omitempty"`
}

// GetScore returns the latest persisted AI performance score for a node. It reads
// historical rows written by the SCHEDULER's ai_score probe, so it works even when
// live AI generation is disabled. Returns 404 when no score has been computed yet.
func (h *AIAdvisorHandler) GetScore(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	score, err := h.repo.GetLatestAIScore(r.Context(), clusterName, hostname)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "no AI score computed for this node yet")
			return
		}
		// Internal detail (e.g. raw PostgreSQL errors) stays in the server log.
		h.log.Warn().Err(err).Str("cluster", clusterName).Str("node", hostname).
			Msg("ai score read failed")
		respondError(w, http.StatusInternalServerError, "failed to read AI score")
		return
	}

	resp := aiScoreResponse{
		Score:      score.Score,
		Rationale:  score.Rationale,
		Model:      score.Model,
		ComputedAt: score.ComputedAt.UTC().Format(time.RFC3339),
	}
	if len(score.Details) > 0 {
		// Details is written by the score probe as a {category: 0-100} object;
		// a malformed blob just means no breakdown is shown.
		_ = json.Unmarshal(score.Details, &resp.Subscores)
	}
	// Recent trajectory for the score trend display (oldest first).
	if hist, herr := h.repo.ListAIScores(r.Context(), clusterName, hostname, 12); herr == nil && len(hist) > 1 {
		for i := len(hist) - 1; i >= 0; i-- {
			resp.History = append(resp.History, aiScorePoint{
				Score:      hist[i].Score,
				ComputedAt: hist[i].ComputedAt.UTC().Format(time.RFC3339),
			})
		}
	}

	respondOK(w, resp)
}
