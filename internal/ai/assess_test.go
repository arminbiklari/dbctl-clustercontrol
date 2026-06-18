package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseAssessment(t *testing.T) {
	in := "INCIDENT: Connection pool exhaustion imminent on the primary\n" +
		"CONFIDENCE: high\n" +
		"ETA: ~20 minutes\n" +
		"ACTIONS:\n1. Raise max_connections or add a proxy\n2. Kill idle-in-transaction sessions"
	as := parseAssessment(in)
	if !strings.Contains(as.Incident, "Connection pool exhaustion") {
		t.Errorf("incident = %q", as.Incident)
	}
	if as.Confidence != "high" {
		t.Errorf("confidence = %q, want high", as.Confidence)
	}
	if as.ETA != "~20 minutes" {
		t.Errorf("eta = %q", as.ETA)
	}
	if !strings.Contains(as.Actions, "max_connections") {
		t.Errorf("actions = %q", as.Actions)
	}
	md := as.Markdown()
	if !strings.Contains(md, "Connection pool exhaustion") || !strings.Contains(md, "Preventive actions") {
		t.Errorf("markdown render missing parts: %q", md)
	}
}

func TestParseAssessmentMalformed(t *testing.T) {
	// Model ignored the format → whole text becomes the incident, confidence low.
	as := parseAssessment("the node looks fine honestly")
	if as.Incident != "the node looks fine honestly" {
		t.Errorf("fallback incident = %q", as.Incident)
	}
	if as.Confidence != "low" {
		t.Errorf("default confidence = %q, want low", as.Confidence)
	}
}

// TestAssessIncidentPipeline drives AssessIncident against a fake server and
// asserts anomalies reach the model and the reply is parsed + de-aliased.
func TestAssessIncidentPipeline(t *testing.T) {
	var sentBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(b)
		sentBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"index":0,"message":{"role":"assistant","content":"INCIDENT: Replica lag runaway\nCONFIDENCE: medium\nETA: 30m\nACTIONS:\n1. Investigate long transactions"},"finish_reason":"stop"}],
			"usage": {"prompt_tokens": 20, "completion_tokens": 30, "total_tokens": 50}
		}`))
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL + "/v1", Model: "test", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	advisor := NewAdvisor(client, &stubSource{bundle: &EvidenceBundle{}}, testLogger(t))

	findings := []AnomalyFinding{
		{Metric: "seconds_behind", Kind: "trend", Severity: "critical", Observed: 240, Baseline: 0, Unit: "s",
			Description: "replication lag climbing 40s/min (now 240s)"},
	}
	as, err := advisor.AssessIncident(context.Background(), "prod", "db-1", findings)
	if err != nil {
		t.Fatalf("AssessIncident: %v", err)
	}
	if !strings.Contains(sentBody, "replication lag climbing") {
		t.Errorf("anomaly description not sent to model: %s", sentBody)
	}
	if as.Confidence != "medium" || !strings.Contains(as.Incident, "Replica lag") {
		t.Errorf("parsed assessment wrong: %+v", as)
	}
	if as.Usage.TotalTokens != 50 {
		t.Errorf("usage = %+v", as.Usage)
	}
}
