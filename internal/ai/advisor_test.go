package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// stubSource returns a fixed bundle and records the schema filter it was given.
type stubSource struct {
	bundle     *EvidenceBundle
	gotFilter  SchemaFilter
	gatherErr  error
	gotCluster string
}

func (s *stubSource) Gather(_ context.Context, cluster, node string, topic Topic, schemaAllowed SchemaFilter) (*EvidenceBundle, error) {
	s.gotCluster = cluster
	s.gotFilter = schemaAllowed
	if s.gatherErr != nil {
		return nil, s.gatherErr
	}
	b := *s.bundle
	b.Cluster, b.Node, b.Topic = cluster, node, topic
	return &b, nil
}

func testLogger(t *testing.T) *logger.Logger {
	t.Helper()
	log, err := logger.New("error", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return log
}

// TestAdvisePipelineRedactsAndRestores drives the full advise pipeline against a
// fake OpenAI server: raw identities must never appear in the outbound prompt,
// and aliases in the model's reply must be restored in the returned advice.
func TestAdvisePipelineRedactsAndRestores(t *testing.T) {
	var sentBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sentBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		// Reply references the alias the firewall will have assigned to the
		// account username ('reporting' is the first user → user_1).
		_, _ = w.Write([]byte(`{
			"id": "x",
			"choices": [{"index":0,"message":{"role":"assistant","content":"Revoke SUPER from user_1."},"finish_reason":"stop"}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`))
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL + "/v1", Model: "test", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	source := &stubSource{bundle: &EvidenceBundle{
		Recommendations: []domain.Recommendation{{
			Severity: "critical", Category: "security_account",
			Object:  "mysql.user",
			Message: "account 'reporting'@'192.168.1.50' has SUPER privilege",
		}},
	}}

	advisor := NewAdvisor(client, source, testLogger(t))
	advice, err := advisor.Advise(context.Background(), "prod", "db-1", TopicSecurity, nil)
	if err != nil {
		t.Fatalf("Advise: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(sentBody, &payload); err != nil {
		t.Fatalf("outbound body not JSON: %v", err)
	}
	prompt := string(sentBody)
	for _, leak := range []string{"reporting", "192.168.1.50"} {
		if strings.Contains(prompt, leak) {
			t.Errorf("identity %q leaked to the model", leak)
		}
	}

	if !strings.Contains(advice.Advice, "reporting") {
		t.Errorf("alias not restored in advice: %q", advice.Advice)
	}
	if strings.Contains(advice.Advice, "user_1") {
		t.Errorf("raw alias left in advice: %q", advice.Advice)
	}
	if advice.Usage.TotalTokens != 15 {
		t.Errorf("usage not propagated: %+v", advice.Usage)
	}
	if advice.Redaction.Masked == 0 {
		t.Error("expected non-empty redaction report")
	}
}

// TestAdviseTruncationMarker verifies that a "length" finish_reason surfaces both
// in Usage and as a visible marker appended to the advice.
func TestAdviseTruncationMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "x",
			"choices": [{"index":0,"message":{"role":"assistant","content":"Partial advice that stops"},"finish_reason":"length"}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 1024, "total_tokens": 1034}
		}`))
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL + "/v1", Model: "test", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	advisor := NewAdvisor(client, &stubSource{bundle: &EvidenceBundle{}}, testLogger(t))
	advice, err := advisor.Advise(context.Background(), "prod", "db-1", TopicAll, nil)
	if err != nil {
		t.Fatalf("Advise: %v", err)
	}
	if !advice.Usage.Truncated() {
		t.Errorf("Usage.Truncated() = false, want true (finish_reason=%q)", advice.Usage.FinishReason)
	}
	if !strings.Contains(advice.Advice, "truncated") {
		t.Errorf("advice missing truncation marker: %q", advice.Advice)
	}
}

func TestFilterRecsSchemaACL(t *testing.T) {
	recs := []domain.Recommendation{
		{Category: "fragmentation", Object: "sales.orders"},
		{Category: "fragmentation", Object: "hr.salaries"},
		{Category: "security_account", Object: ""}, // global finding, no schema
	}
	onlySales := func(schema string) bool { return schema == "sales" }

	out := filterRecs(recs, TopicAll, 40, onlySales)
	if len(out) != 2 {
		t.Fatalf("want 2 recs (sales + global), got %d: %+v", len(out), out)
	}
	for _, r := range out {
		if strings.HasPrefix(r.Object, "hr.") {
			t.Errorf("disallowed schema leaked: %+v", r)
		}
	}

	// nil filter keeps everything.
	if got := filterRecs(recs, TopicAll, 40, nil); len(got) != 3 {
		t.Errorf("nil filter should keep all, got %d", len(got))
	}
}

func TestFilterSlowBySchema(t *testing.T) {
	sales, hr := "sales", "hr"
	snaps := []*store.SlowQuerySnapshot{
		{SchemaName: &sales},
		{SchemaName: &hr},
		{SchemaName: nil}, // schema-less snapshot is kept
	}
	out := filterSlowBySchema(snaps, func(s string) bool { return s == "sales" })
	if len(out) != 2 {
		t.Fatalf("want 2 snapshots, got %d", len(out))
	}
	for _, q := range out {
		if q.SchemaName != nil && *q.SchemaName == "hr" {
			t.Errorf("disallowed schema leaked")
		}
	}
}
