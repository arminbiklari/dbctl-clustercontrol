package scheduler

import (
	"context"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/alerting"
)

type alertEvaluatorTask struct {
	engine   *alerting.Engine
	interval time.Duration
}

func NewAlertEvaluatorTask(engine *alerting.Engine, interval time.Duration) Maintenance {
	if interval <= 0 {
		interval = time.Minute
	}
	return &alertEvaluatorTask{engine: engine, interval: interval}
}

func (t *alertEvaluatorTask) Key() string         { return "alert_evaluator" }
func (t *alertEvaluatorTask) DisplayName() string { return "Alert evaluator" }
func (t *alertEvaluatorTask) Description() string {
	return "Evaluates beta dbctl alert rules and sends contact-point notifications"
}
func (t *alertEvaluatorTask) Type() string                   { return TypeMonitoring }
func (t *alertEvaluatorTask) DefaultInterval() time.Duration { return t.interval }

func (t *alertEvaluatorTask) Run(ctx context.Context, run *Run) error {
	rows, err := t.engine.EvaluateAll(ctx)
	run.AddRows(rows)
	if err != nil {
		return fmt.Errorf("alert evaluator: %w", err)
	}
	return nil
}
