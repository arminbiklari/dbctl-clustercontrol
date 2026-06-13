package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

func aiTestLogger(t *testing.T) *logger.Logger {
	t.Helper()
	log, err := logger.New("error", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return log
}

type noopEvidence struct{}

func (noopEvidence) Gather(context.Context, string, string, ai.Topic, ai.SchemaFilter) (*ai.EvidenceBundle, error) {
	return &ai.EvidenceBundle{}, nil
}

func TestGetAdviceUnavailableWhenDisabled(t *testing.T) {
	h := NewAIAdvisorHandler(nil, nil, aiTestLogger(t))

	req := httptest.NewRequest(http.MethodPost, "/ai-advice", strings.NewReader(`{"topic":"all"}`))
	rec := httptest.NewRecorder()
	h.GetAdvice(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 when advisor nil, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGetAdviceRejectsBadTopic(t *testing.T) {
	client, err := ai.NewClient(ai.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "test"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	advisor := ai.NewAdvisor(client, noopEvidence{}, aiTestLogger(t))
	h := NewAIAdvisorHandler(advisor, nil, aiTestLogger(t))

	req := httptest.NewRequest(http.MethodPost, "/ai-advice", strings.NewReader(`{"topic":"drop_tables"}`))
	rec := httptest.NewRecorder()
	h.GetAdvice(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for unknown topic, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGetAdviceRejectsOversizedBody(t *testing.T) {
	client, err := ai.NewClient(ai.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "test"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	advisor := ai.NewAdvisor(client, noopEvidence{}, aiTestLogger(t))
	h := NewAIAdvisorHandler(advisor, nil, aiTestLogger(t))

	big := `{"topic":"` + strings.Repeat("a", 4096) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/ai-advice", strings.NewReader(big))
	rec := httptest.NewRecorder()
	h.GetAdvice(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for oversized body, got %d", rec.Code)
	}
}
