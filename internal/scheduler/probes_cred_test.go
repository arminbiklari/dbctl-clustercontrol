package scheduler

import (
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

func newProbeTestLogger(t *testing.T) *logger.Logger {
	t.Helper()
	log, err := logger.New("error", "console", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return log
}

func TestClusterPollProbe_CredIsMonitor(t *testing.T) {
	p := NewClusterPollProbe(nil, time.Second, newProbeTestLogger(t))
	if got := p.Cred(); got != CredMonitor {
		t.Fatalf("want CredMonitor, got %v", got)
	}
}

func TestInnoDBHealthProbe_CredIsMonitor(t *testing.T) {
	p := NewInnoDBHealthProbe(nil, time.Second, newProbeTestLogger(t))
	if got := p.Cred(); got != CredMonitor {
		t.Fatalf("want CredMonitor, got %v", got)
	}
}

func TestReplicationLagProbe_CredIsMonitor(t *testing.T) {
	p := NewReplicationLagProbe(nil, time.Second, 0, newProbeTestLogger(t))
	if got := p.Cred(); got != CredMonitor {
		t.Fatalf("want CredMonitor, got %v", got)
	}
}
