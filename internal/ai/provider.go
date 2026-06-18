package ai

import "context"

// completionReq groups the per-call generation parameters. The prompt fields
// (System, User) are already firewall-redacted by the time they reach a Provider.
type completionReq struct {
	System      string
	User        string
	MaxTokens   int64
	Temperature float64
}

// Provider is the minimal interface for an LLM completion backend.
// Two implementations ship: openAICompatProvider (SDK-based, for OpenAI /
// freellmapi / Ollama OpenAI-compat mode) and ollamaNativeProvider (plain HTTP
// to Ollama's /api/chat endpoint).
type Provider interface {
	// Complete sends a system+user prompt and returns (text, token usage, error).
	// Callers must never log or surface the prompt content — only metadata.
	Complete(ctx context.Context, req completionReq) (string, Usage, error)
	// ModelName returns the model identifier sent to the provider.
	ModelName() string
}
