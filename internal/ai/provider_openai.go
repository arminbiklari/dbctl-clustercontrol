package ai

import (
	"context"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

// openAICompatProvider speaks the /v1/chat/completions API via the official
// openai-go SDK. Works with: OpenAI, freellmapi, any OpenAI-compatible proxy,
// and Ollama when started with --openai-compat (or the built-in /v1 endpoint in
// Ollama ≥ 0.1.14).
//
// base_url must include the /v1 suffix (e.g. http://localhost:11434/v1).
type openAICompatProvider struct {
	oa    openai.Client
	model string
}

func newOpenAICompatProvider(baseURL, apiKey, model string) (Provider, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("ai: base_url required for openai-compat provider (include /v1 suffix)")
	}
	if model == "" {
		return nil, fmt.Errorf("ai: model required")
	}
	opts := []option.RequestOption{option.WithBaseURL(baseURL)}
	// Always set an explicit key so the SDK never falls back to reading the
	// OPENAI_API_KEY env var, which may be absent or point to a different service.
	// Providers that ignore authentication (e.g. Ollama, local proxies) accept any
	// non-empty value.
	key := apiKey
	if key == "" {
		key = "dbctl-no-key"
	}
	opts = append(opts, option.WithAPIKey(key))
	return &openAICompatProvider{
		oa:    openai.NewClient(opts...),
		model: model,
	}, nil
}

func (p *openAICompatProvider) ModelName() string { return p.model }

func (p *openAICompatProvider) Complete(ctx context.Context, req completionReq) (string, Usage, error) {
	params := openai.ChatCompletionNewParams{
		Model: p.model,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(req.System),
			openai.UserMessage(req.User),
		},
		Temperature: openai.Float(req.Temperature),
	}
	if req.MaxTokens > 0 {
		params.MaxTokens = openai.Int(req.MaxTokens)
	}

	resp, err := p.oa.Chat.Completions.New(ctx, params)
	if err != nil {
		return "", Usage{}, fmt.Errorf("ai: completion failed: %w", err)
	}
	if len(resp.Choices) == 0 {
		return "", Usage{}, fmt.Errorf("ai: model returned no choices")
	}

	choice := resp.Choices[0]
	usage := Usage{
		PromptTokens:     resp.Usage.PromptTokens,
		CompletionTokens: resp.Usage.CompletionTokens,
		TotalTokens:      resp.Usage.TotalTokens,
		FinishReason:     string(choice.FinishReason),
	}
	return choice.Message.Content, usage, nil
}
