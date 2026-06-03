package logger

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"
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
	return &maskedError{original: err, safe: maskString(err.Error())}
}

type maskedError struct {
	original error
	safe     string
}

func (e *maskedError) Error() string  { return e.safe }
func (e *maskedError) Unwrap() error  { return e.original }

// maskString replaces password-like substrings in s with ***.
// Patterns cover DSNs, SET ... password=, (SOURCE|MASTER)_PASSWORD=, and
// IDENTIFIED BY (CREATE/ALTER USER) so credentials never reach log output.
func maskString(s string) string {
	s = maskPattern(s, "password=", " ")
	s = maskPattern(s, "PASSWORD='", "'")
	s = maskPattern(s, "PASSWORD=\"", "\"")
	// CREATE USER / ALTER USER ... IDENTIFIED BY 'secret'
	s = maskPattern(s, "IDENTIFIED BY '", "'")
	s = maskPattern(s, "IDENTIFIED BY \"", "\"")
	// DSN: user:password@host — mask the password portion
	s = maskDSN(s)
	return s
}

func maskPattern(s, prefix, suffix string) string {
	idx := strings.Index(strings.ToLower(s), strings.ToLower(prefix))
	if idx == -1 {
		return s
	}
	start := idx + len(prefix)
	end := strings.Index(s[start:], suffix)
	if end == -1 {
		return s[:start] + "***"
	}
	return s[:start] + "***" + s[start+end:]
}

func maskDSN(s string) string {
	// mysql DSN format: user:password@protocol(host:port)/db
	// find :...@ pattern
	atIdx := strings.Index(s, "@")
	if atIdx == -1 {
		return s
	}
	colonIdx := strings.LastIndex(s[:atIdx], ":")
	if colonIdx == -1 {
		return s
	}
	return s[:colonIdx+1] + "***" + s[atIdx:]
}
