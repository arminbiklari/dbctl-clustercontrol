package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ollamaNativeProvider speaks Ollama's native /api/chat endpoint directly via
// plain HTTP — no SDK dependency. Use this when Ollama is running without
// --openai-compat or when you want to use Ollama-specific options.
//
// base_url should be the Ollama root (e.g. http://localhost:11434).
// The /api/chat path is appended automatically.
type ollamaNativeProvider struct {
	endpoint string // full URL to /api/chat
	model    string
	http     *http.Client
}

func newOllamaNativeProvider(baseURL, model string) (Provider, error) {
	if model == "" {
		return nil, fmt.Errorf("ai: model required for ollama provider")
	}
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = "http://localhost:11434"
	}
	// Strip /v1 suffix if the user accidentally set the OpenAI-compat URL.
	base = strings.TrimSuffix(base, "/v1")
	return &ollamaNativeProvider{
		endpoint: base + "/api/chat",
		model:    model,
		http:     &http.Client{},
	}, nil
}

func (p *ollamaNativeProvider) ModelName() string { return p.model }

// ollamaChatReq is the Ollama /api/chat request body.
type ollamaChatReq struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Options  ollamaOptions   `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaOptions struct {
	NumPredict  int64   `json:"num_predict,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
}

// ollamaChatResp is the non-streaming Ollama /api/chat response.
type ollamaChatResp struct {
	Model      string        `json:"model"`
	Message    ollamaMessage `json:"message"`
	Done       bool          `json:"done"`
	DoneReason string        `json:"done_reason"`
	// Token counts (Ollama naming differs from OpenAI).
	PromptEvalCount int64 `json:"prompt_eval_count"`
	EvalCount       int64 `json:"eval_count"`
}

func (p *ollamaNativeProvider) Complete(ctx context.Context, req completionReq) (string, Usage, error) {
	body := ollamaChatReq{
		Model: p.model,
		Messages: []ollamaMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
		Stream: false,
	}
	if req.MaxTokens > 0 || req.Temperature != 0 {
		body.Options = ollamaOptions{
			NumPredict:  req.MaxTokens,
			Temperature: req.Temperature,
		}
	}

	enc, err := json.Marshal(body)
	if err != nil {
		return "", Usage{}, fmt.Errorf("ai: marshal ollama request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(enc))
	if err != nil {
		return "", Usage{}, fmt.Errorf("ai: build ollama request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.http.Do(httpReq)
	if err != nil {
		return "", Usage{}, fmt.Errorf("ai: ollama request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Read up to 512 bytes for a useful error message without unbounded buffering.
		buf := make([]byte, 512)
		n, _ := resp.Body.Read(buf)
		return "", Usage{}, fmt.Errorf("ai: ollama returned HTTP %d: %s", resp.StatusCode, buf[:n])
	}

	var result ollamaChatResp
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", Usage{}, fmt.Errorf("ai: decode ollama response: %w", err)
	}
	if !result.Done {
		return "", Usage{}, fmt.Errorf("ai: ollama response not done (streaming response received?)")
	}

	// Map Ollama's done_reason to OpenAI's finish_reason vocabulary so the rest of
	// the stack (truncation detection) works identically.
	finishReason := result.DoneReason
	if finishReason == "length" || finishReason == "num_predict" {
		finishReason = "length"
	}

	usage := Usage{
		PromptTokens:     result.PromptEvalCount,
		CompletionTokens: result.EvalCount,
		TotalTokens:      result.PromptEvalCount + result.EvalCount,
		FinishReason:     finishReason,
	}
	return result.Message.Content, usage, nil
}
