package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	apimiddleware "gitlab.ecoex.ir/a.biklari/dbctl/internal/api/middleware"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// AdvisorHandler serves pre-computed recommendations written by the ANALYZER
// component. The HTTP SERVER never runs live analysis — it reads the most recent
// analysis results from the recommendations table.
type AdvisorHandler struct {
	repo store.ClusterRepo
	log  *logger.Logger
}

// NewAdvisorHandler builds the advisor read handler.
func NewAdvisorHandler(repo store.ClusterRepo, log *logger.Logger) *AdvisorHandler {
	return &AdvisorHandler{repo: repo, log: log}
}

// recommendationDTO is the API representation of a recommendation. It is a
// deliberate, separate model from domain.Recommendation so the HTTP boundary
// owns the wire format (snake_case) and never leaks internal fields such as the
// row ID, cluster/node identifiers, or analysis timestamp.
type recommendationDTO struct {
	Severity        string `json:"severity"`
	Category        string `json:"category"`
	Object          string `json:"object"`
	Message         string `json:"message"`
	SuggestedAction string `json:"suggested_action"`
}

// advisorResponse mirrors the shape the frontend expects. host_metrics and pmm
// are PMM enrichment blobs the ANALYZER persisted (snake_case JSON), served
// verbatim; both are null when no enrichment is available.
type advisorResponse struct {
	Recommendations []recommendationDTO `json:"recommendations"`
	HostMetrics     json.RawMessage     `json:"host_metrics"`
	PMM             json.RawMessage     `json:"pmm"`
}

// GetAdvice returns the latest pre-computed recommendations for a node. The
// ANALYZER component populates these periodically; this handler only reads.
func (h *AdvisorHandler) GetAdvice(w http.ResponseWriter, r *http.Request) {
	clusterName := chi.URLParam(r, "cluster")
	hostname := chi.URLParam(r, "hostname")

	recs, err := h.repo.ListRecommendations(r.Context(), clusterName, hostname)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respondError(w, http.StatusNotFound, "cluster or node not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	dtos := make([]recommendationDTO, 0, len(recs))
	for _, rec := range recs {
		// Schema restriction: Object field may be "schema.table" — filter out
		// recommendations whose schema part is not in the allowed list.
		if apimiddleware.SchemaRestricted(r) {
			if dotIdx := strings.Index(rec.Object, "."); dotIdx > 0 {
				schema := rec.Object[:dotIdx]
				if !apimiddleware.IsSchemaAllowed(r, schema) {
					continue
				}
			}
		}
		dtos = append(dtos, recommendationDTO{
			Severity:        rec.Severity,
			Category:        rec.Category,
			Object:          rec.Object,
			Message:         rec.Message,
			SuggestedAction: rec.SuggestedAction,
		})
	}

	// Enrichment is best-effort: a read error must not fail the advisor view.
	hostMetrics, pmm, err := h.repo.GetAdvisorMeta(r.Context(), clusterName, hostname)
	if err != nil {
		h.log.Warn().Err(err).Str("cluster", clusterName).Str("node", hostname).
			Msg("advisor: reading enrichment failed")
	}

	respondOK(w, advisorResponse{
		Recommendations: dtos,
		HostMetrics:     json.RawMessage(hostMetrics),
		PMM:             json.RawMessage(pmm),
	})
}
