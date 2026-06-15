package app

import (
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/ai"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// buildAIAdvisor constructs the Smart Performance Advisor from config. It returns
// nil (and logs why) when AI is disabled or the client cannot be built, so callers
// can treat a nil advisor as "feature off" and degrade gracefully.
func buildAIAdvisor(cfg *config.Config, repo store.ClusterRepo, log *logger.Logger) *ai.Advisor {
	if !cfg.AI.Enabled {
		return nil
	}

	timeout := 60 * time.Second
	if cfg.AI.Timeout != "" {
		if d, err := time.ParseDuration(cfg.AI.Timeout); err == nil {
			timeout = d
		}
	}

	client, err := ai.NewClient(ai.Config{
		Provider:    cfg.AI.Provider,
		BaseURL:     cfg.AI.BaseURL,
		APIKey:      cfg.AI.ResolveAPIKey(),
		Model:       cfg.AI.Model,
		MaxTokens:   int64(cfg.AI.MaxTokens),
		Temperature: cfg.AI.Temperature,
		Timeout:     timeout,
	})
	if err != nil {
		log.Warn().Err(err).Msg("AI advisor disabled — client init failed")
		return nil
	}

	log.Info().Str("base_url", cfg.AI.BaseURL).Str("model", cfg.AI.Model).Msg("AI advisor ready")
	source := ai.NewRepoEvidence(repo, ai.Budget{}, log)
	return ai.NewAdvisor(client, source, log)
}
