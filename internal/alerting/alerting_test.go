package alerting

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/crypto"
)

func TestTestContactWebhook(t *testing.T) {
	t.Parallel()
	called := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		return &http.Response{
			StatusCode: http.StatusAccepted,
			Status:     "202 Accepted",
			Body:       io.NopCloser(strings.NewReader("ok")),
			Header:     http.Header{},
		}, nil
	})

	c, err := crypto.NewCipher([]byte("12345678901234567890123456789012"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.EncryptString("https://alerts.example.test/hook")
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(nil, c, SMTPConfig{}, nil)
	engine.client.Transport = rt
	cp := &store.AlertContactPoint{
		ID:        uuid.New(),
		Name:      "webhook",
		Kind:      "webhook",
		SecretEnc: []byte(enc),
		Enabled:   true,
	}
	if err := engine.TestContact(context.Background(), cp); err != nil {
		t.Fatalf("TestContact returned error: %v", err)
	}
	if !called {
		t.Fatal("webhook not called")
	}
}

func TestTestContactRedactsWebhookSecretFromError(t *testing.T) {
	t.Parallel()
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New(`Post "https://hooks.example.test/services/team/secret-token?token=abc123": dial tcp: i/o timeout`)
	})

	c, err := crypto.NewCipher([]byte("12345678901234567890123456789012"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.EncryptString("https://hooks.example.test/services/team/secret-token?token=abc123")
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(nil, c, SMTPConfig{}, nil)
	engine.client.Transport = rt
	cp := &store.AlertContactPoint{ID: uuid.New(), Name: "mattermost", Kind: "mattermost", SecretEnc: []byte(enc), Enabled: true}

	err = engine.TestContact(context.Background(), cp)
	if err == nil {
		t.Fatal("expected delivery error")
	}
	msg := err.Error()
	for _, secret := range []string{"secret-token", "abc123", "hooks.example.test/services"} {
		if strings.Contains(msg, secret) {
			t.Fatalf("error leaked %q in %q", secret, msg)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCompareOperators(t *testing.T) {
	t.Parallel()
	tests := []struct {
		op   string
		want bool
	}{
		{">", true},
		{">=", true},
		{"<", false},
		{"<=", false},
		{"==", false},
		{"!=", true},
		{"bad", false},
	}
	for _, tt := range tests {
		if got := compare(10, tt.op, 5); got != tt.want {
			t.Fatalf("compare op %q = %v, want %v", tt.op, got, tt.want)
		}
	}
}

func TestValidateRuleRejectsWrongMetricForType(t *testing.T) {
	t.Parallel()
	threshold := 30.0
	rule := &store.AlertRule{
		Name:      "bad",
		RuleType:  "query_advisor",
		MetricKey: "replica_lag",
		Threshold: &threshold,
	}
	if err := ValidateRule(rule); err == nil {
		t.Fatal("expected invalid query_advisor metric")
	}
	rule.MetricKey = "slow_query_max_latency_ms"
	if err := ValidateRule(rule); err != nil {
		t.Fatalf("expected valid query advisor metric, got %v", err)
	}
}
