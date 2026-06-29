package app

import (
	"testing"

	"gitlab.ecoex.ir/a.biklari/dbctl/config"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/scheduler"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

func appTestLogger(t *testing.T) *logger.Logger {
	t.Helper()
	log, err := logger.New("error", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return log
}

// TestRegisterOptionalProbes_AllDisabled verifies no panic when AI and anomaly
// are both disabled. Covers the two outer if-condition lines (false branches).
func TestRegisterOptionalProbes_AllDisabled(t *testing.T) {
	registerOptionalProbes(nil, &config.Config{}, nil, appTestLogger(t))
}

// TestRegisterOptionalProbes_AIEnabledNoModel covers the AI if-branch (true)
// and the inner buildAIAdvisor check (nil result because Model is empty →
// ai.NewClient returns an error).
func TestRegisterOptionalProbes_AIEnabledNoModel(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{Enabled: true, ScoreEnabled: true},
		// Model="" → ai.NewClient errors → buildAIAdvisor returns nil → sched.Register not called
	}
	registerOptionalProbes(nil, cfg, nil, appTestLogger(t))
}

// TestRegisterOptionalProbes_AnomalyAndAIEnabled covers the anomaly block in
// full: var assessAdvisor, inner AI check, assessAdvisor assignment (nil from
// buildAIAdvisor), and sched.Register(NewAnomalyScanProbe).
func TestRegisterOptionalProbes_AnomalyAndAIEnabled(t *testing.T) {
	cfg := &config.Config{
		AI:      config.AIConfig{Enabled: true, ScoreEnabled: true},
		Anomaly: config.AnomalyConfig{Enabled: true, AssessEnabled: true},
	}
	sched := scheduler.New(nil, nil, nil, appTestLogger(t))
	registerOptionalProbes(sched, cfg, nil, appTestLogger(t))
}

// TestRegisterOptionalProbes_AIFullConfig covers sched.Register(NewAIScoreProbe)
// by providing a valid BaseURL + Model so buildAIAdvisor returns a non-nil advisor.
func TestRegisterOptionalProbes_AIFullConfig(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			Enabled:      true,
			ScoreEnabled: true,
			BaseURL:      "http://fake-llm/v1",
			Model:        "test-model",
		},
	}
	sched := scheduler.New(nil, nil, nil, appTestLogger(t))
	registerOptionalProbes(sched, cfg, nil, appTestLogger(t))
}
