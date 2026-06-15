// Package ai is the Smart Performance Advisor (phase 2): it turns dbctl's
// metrics, logs, and rule-based recommendations into natural-language performance
// advice using an LLM.
//
// Three provider modes are supported (config: ai.provider):
//   - "openai-compat" (default) — /v1/chat/completions via the OpenAI Go SDK.
//     Works for OpenAI, freellmapi, and Ollama's built-in OpenAI-compat endpoint.
//   - "ollama" — Ollama native /api/chat via plain HTTP. Use when running Ollama
//     without the OpenAI-compat layer or when you need Ollama-specific options.
//
// Every prompt passes through the redaction firewall before it leaves the
// process, so credentials and account identities never reach the model.
package ai

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Config holds connection + generation parameters for the LLM client.
type Config struct {
	// Provider selects the wire protocol: "openai-compat" (default) or "ollama".
	Provider    string
	BaseURL     string        // endpoint; see provider docs for required format
	APIKey      string        // resolved key; ignored by providers that need none
	Model       string        // model name to request
	MaxTokens   int64         // completion cap (0 = provider default)
	Temperature float64       // sampling temperature
	Timeout     time.Duration // per-call HTTP timeout (0 = no extra deadline)
}

// Usage reports token consumption for a single completion.
type Usage struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	// FinishReason is normalised to OpenAI vocabulary: "stop", "length", etc.
	// "length" means the reply was truncated by MaxTokens.
	FinishReason string
}

// Truncated reports whether the completion was cut off by the token limit.
func (u Usage) Truncated() bool { return u.FinishReason == "length" }

// truncationNotice is appended to a reply the provider truncated.
const truncationNotice = "\n\n> ⚠️ Response truncated by the token limit — raise `ai.max_tokens` for the full analysis."

// Client is a provider-agnostic LLM client. Build one with NewClient; it wraps
// one of the concrete Provider implementations selected by Config.Provider.
type Client struct {
	p           Provider
	timeout     time.Duration
	maxTokens   int64
	temperature float64
}

// NewClient builds an LLM client for the given config. The Provider field
// selects the backend; an empty value defaults to "openai-compat".
func NewClient(cfg Config) (*Client, error) {
	if cfg.Model == "" {
		return nil, fmt.Errorf("ai: model is required")
	}

	prov := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if prov == "" {
		prov = "openai-compat"
	}

	var (
		p   Provider
		err error
	)
	switch prov {
	case "openai-compat", "openai":
		p, err = newOpenAICompatProvider(cfg.BaseURL, cfg.APIKey, cfg.Model)
	case "ollama":
		p, err = newOllamaNativeProvider(cfg.BaseURL, cfg.Model)
	default:
		return nil, fmt.Errorf("ai: unknown provider %q — use openai-compat or ollama", cfg.Provider)
	}
	if err != nil {
		return nil, err
	}

	return &Client{p: p, timeout: cfg.Timeout, maxTokens: cfg.MaxTokens, temperature: cfg.Temperature}, nil
}

// Model returns the configured model name.
func (c *Client) Model() string { return c.p.ModelName() }

// Complete sends a system+user prompt and returns the assistant's reply and token
// usage. The caller is responsible for ensuring the prompts are already redacted.
func (c *Client) Complete(ctx context.Context, system, user string) (string, Usage, error) {
	return c.complete(ctx, system, user, c.maxTokens)
}

// CompleteWithMaxTokens is Complete with a per-call completion budget. The override
// is clamped to never exceed the configured cap (and a non-positive override falls
// back to it), so a caller like the score job can request a tight budget — cutting
// quota use and the rambling-essay tendency — without ever raising the ceiling.
func (c *Client) CompleteWithMaxTokens(ctx context.Context, system, user string, maxTokens int64) (string, Usage, error) {
	if maxTokens <= 0 || (c.maxTokens > 0 && maxTokens > c.maxTokens) {
		maxTokens = c.maxTokens
	}
	return c.complete(ctx, system, user, maxTokens)
}

func (c *Client) complete(ctx context.Context, system, user string, maxTokens int64) (string, Usage, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	text, usage, err := c.p.Complete(ctx, completionReq{
		System:      system,
		User:        user,
		MaxTokens:   maxTokens,
		Temperature: c.temperature,
	})
	if err != nil {
		return "", Usage{}, err
	}
	if usage.Truncated() {
		text += truncationNotice
	}
	return text, usage, nil
}
