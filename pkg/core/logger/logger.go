package logger

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/redact"
)

// Logger wraps zerolog.Logger and carries cluster/node context.
type Logger struct {
	zerolog.Logger
}

// New creates a configured Logger based on level and format strings.
// If logFile is non-empty, output is mirrored to that file.
func New(level, format, logFile string) (*Logger, error) {
	lvl, err := zerolog.ParseLevel(strings.ToLower(level))
	if err != nil {
		lvl = zerolog.InfoLevel
	}

	var writers []io.Writer

	if strings.ToLower(format) == "console" {
		writers = append(writers, zerolog.ConsoleWriter{
			Out:        os.Stderr,
			TimeFormat: time.RFC3339,
		})
	} else {
		writers = append(writers, os.Stderr)
	}

	if logFile != "" {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, err
		}
		writers = append(writers, f)
	}

	var w io.Writer
	if len(writers) == 1 {
		w = writers[0]
	} else {
		w = zerolog.MultiLevelWriter(writers...)
	}

	base := zerolog.New(w).With().Timestamp().Logger().Level(lvl)
	return &Logger{base}, nil
}

// WithCluster returns a logger enriched with cluster context.
func (l *Logger) WithCluster(cluster string) *Logger {
	return &Logger{l.With().Str("cluster", cluster).Logger()}
}

// WithNode returns a logger enriched with node context.
func (l *Logger) WithNode(node string) *Logger {
	return &Logger{l.With().Str("node", node).Logger()}
}

// WithOperation returns a logger enriched with operation context.
func (l *Logger) WithOperation(op string) *Logger {
	return &Logger{l.With().Str("operation", op).Logger()}
}

// Step logs a named step within an operation — useful for multi-stage workflows.
func (l *Logger) Step(n int, name, msg string) {
	l.Info().
		Int("step", n).
		Str("step_name", name).
		Msg(msg)
}

// StepDone logs successful completion of a step.
func (l *Logger) StepDone(n int, name string) {
	l.Info().
		Int("step", n).
		Str("step_name", name).
		Str("status", "ok").
		Msg("step completed")
}

// StepFailed logs a failed step with the error.
func (l *Logger) StepFailed(n int, name string, err error) {
	l.Error().
		Int("step", n).
		Str("step_name", name).
		Str("status", "failed").
		Err(maskError(err)).
		Msg("step failed")
}

// maskError strips any DSN-style connection strings or password patterns from errors
// before they reach the log output.
func maskError(err error) error {
	if err == nil {
		return nil
	}
	return &maskedError{original: err, safe: redact.String(err.Error())}
}

type maskedError struct {
	original error
	safe     string
}

func (e *maskedError) Error() string { return e.safe }
func (e *maskedError) Unwrap() error { return e.original }
