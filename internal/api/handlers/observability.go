package handlers

import "net/http"

import "gitlab.ecoex.ir/a.biklari/dbctl/internal/observability"

type ObservabilityHandler struct{}

func NewObservabilityHandler() *ObservabilityHandler {
	return &ObservabilityHandler{}
}

func (h *ObservabilityHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	respondOK(w, observability.Catalog())
}
