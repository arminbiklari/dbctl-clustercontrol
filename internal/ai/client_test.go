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
)

func TestClientComplete(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "x",
			"choices": [{"index":0,"message":{"role":"assistant","content":"add an index on orders.customer_id"},"finish_reason":"stop"}],
			"usage": {"prompt_tokens": 42, "completion_tokens": 8, "total_tokens": 50}
		}`))
	}))
	defer srv.Close()

	c, err := NewClient(Config{
		BaseURL:     srv.URL + "/v1",
		APIKey:      "test-key",
		Model:       "gemma3",
		MaxTokens:   256,
		Temperature: 0.2,
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	text, usage, err := c.Complete(context.Background(), "system", "user")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !strings.Contains(text, "index") {
		t.Errorf("unexpected reply: %q", text)
	}
	if usage.TotalTokens != 50 || usage.PromptTokens != 42 || usage.CompletionTokens != 8 {
		t.Errorf("usage mismatch: %+v", usage)
	}
	if gotBody["model"] != "gemma3" {
		t.Errorf("expected model gemma3, got %v", gotBody["model"])
	}
}

// TestCompleteWithMaxTokensClamp verifies a per-call override above the configured
// cap is clamped down to the cap (never raises the ceiling).
func TestCompleteWithMaxTokensClamp(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()

	c, err := NewClient(Config{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m", MaxTokens: 256})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	if _, _, err := c.CompleteWithMaxTokens(context.Background(), "system", "user", 40960); err != nil {
		t.Fatalf("CompleteWithMaxTokens: %v", err)
	}
	if got := gotBody["max_tokens"]; got != float64(256) {
		t.Errorf("max_tokens = %v, want 256 (override should clamp to configured cap)", got)
	}
}

func TestNewClientValidation(t *testing.T) {
	if _, err := NewClient(Config{Model: "m"}); err == nil {
		t.Error("expected error when base_url missing")
	}
	if _, err := NewClient(Config{BaseURL: "http://x/v1"}); err == nil {
		t.Error("expected error when model missing")
	}
}

func TestParseScore(t *testing.T) {
	cases := []struct {
		in    string
		score int
	}{
		{"SCORE: 87\nBuffer pool hit ratio is high.", 87},
		{"score: 0\nCritical replication lag.", 0},
		{"SCORE: 250\noverflow clamps", 100},
		{"no score here", 0},
	}
	for _, c := range cases {
		got, _, rationale, _ := parseScore(c.in)
		if got != c.score {
			t.Errorf("parseScore(%q) score = %d, want %d", c.in, got, c.score)
		}
		if strings.Contains(rationale, "SCORE:") {
			t.Errorf("rationale still contains SCORE line: %q", rationale)
		}
	}
}

func TestParseScoreSubscores(t *testing.T) {
	in := "SCORE: 62\n" +
		"SUBSCORES: performance=55 schema=40 security=90 config=70 capacity=120 bogus=10\n" +
		"RATIONALE: Schema neglect and rising slow-query latency are the main drags."
	score, subs, rationale, _ := parseScore(in)
	if score != 62 {
		t.Errorf("score = %d, want 62", score)
	}
	want := map[string]int{"performance": 55, "schema": 40, "security": 90, "config": 70, "capacity": 100}
	for k, v := range want {
		if subs[k] != v {
			t.Errorf("subscore %s = %d, want %d", k, subs[k], v)
		}
	}
	if _, ok := subs["bogus"]; ok {
		t.Error("unknown subscore key not dropped")
	}
	if strings.Contains(rationale, "SUBSCORES") || strings.Contains(rationale, "RATIONALE:") {
		t.Errorf("structured lines leaked into rationale: %q", rationale)
	}
	if !strings.Contains(rationale, "Schema neglect") {
		t.Errorf("rationale text lost: %q", rationale)
	}

	// Model ignoring the format entirely → no subscores, whole text as rationale.
	score, subs, rationale, _ = parseScore("just prose, no structure")
	if score != 0 || subs != nil || rationale != "just prose, no structure" {
		t.Errorf("fallback parse wrong: %d %v %q", score, subs, rationale)
	}
}
