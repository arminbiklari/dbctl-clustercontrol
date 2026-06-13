package ai

import (
	"context"
	"fmt"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// Advisor orchestrates the on-demand and scheduled LLM flows: gather evidence →
// redact → prompt → complete → parse. It holds no MySQL connections of its own;
// all evidence comes from the EvidenceSource.
type Advisor struct {
	client *Client
	source EvidenceSource
	log    *logger.Logger
}

// NewAdvisor wires a client and evidence source into an advisor.
func NewAdvisor(client *Client, source EvidenceSource, log *logger.Logger) *Advisor {
	return &Advisor{client: client, source: source, log: log}
}

// Advice is the result of an on-demand advice request.
type Advice struct {
	Topic     Topic           `json:"topic"`
	Advice    string          `json:"advice"`
	Model     string          `json:"model"`
	Usage     Usage           `json:"usage"`
	Redaction RedactionReport `json:"redaction"`
}

// Advise produces natural-language advice for a node and topic. schemaAllowed
// (nil = unrestricted) limits the evidence to schemas the caller may see. The
// model only ever receives redacted text; aliases in its reply are restored
// locally so the authorized reader sees real identities.
func (a *Advisor) Advise(ctx context.Context, cluster, node string, topic Topic, schemaAllowed SchemaFilter) (*Advice, error) {
	bundle, err := a.source.Gather(ctx, cluster, node, topic, schemaAllowed)
	if err != nil {
		return nil, fmt.Errorf("ai advise: gather evidence: %w", err)
	}

	fw := NewFirewall()
	system := systemPrompt(topic)
	user := buildAdvicePrompt(bundle, fw)

	text, usage, err := a.client.Complete(ctx, system, user)
	if err != nil {
		return nil, fmt.Errorf("ai advise: %w", err)
	}
	if usage.Truncated() {
		a.log.Warn().Str("cluster", cluster).Str("node", node).Str("topic", string(topic)).
			Int64("completion_tokens", usage.CompletionTokens).
			Msg("ai advise: reply truncated by token limit — raise ai.max_tokens")
	}

	return &Advice{
		Topic:     topic,
		Advice:    fw.Restore(text),
		Model:     a.client.Model(),
		Usage:     usage,
		Redaction: fw.Report(),
	}, nil
}
