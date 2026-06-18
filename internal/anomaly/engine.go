package anomaly

import (
	"context"
	"encoding/json"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// Tunables. Kept as package constants so the detectors and tests agree.
const (
	minBaselineSamples = 12 // need at least this many history points to score

	// Robust-sigma thresholds for deviation detectors.
	zWarning  = 3.0
	zCritical = 5.0

	// recentWindow is how much of the tail counts as "now" when comparing to the
	// learned baseline.
	recentWindow = 15 * time.Minute
)

// Severity levels (match anomaly_events.severity + the rest of dbctl).
const (
	SevInfo     = "info"
	SevWarning  = "warning"
	SevCritical = "critical"
)

// Anomaly kinds.
const (
	KindSpike      = "spike"
	KindDrop       = "drop"
	KindTrend      = "trend"
	KindSaturation = "saturation"
	KindFlap       = "flap"
)

// Event is one anomaly the engine detected. It is storage-agnostic; the scheduler
// maps it onto store.AnomalyEvent.
type Event struct {
	Metric      string
	Kind        string
	Severity    string
	Score       float64 // deviation magnitude (robust-z, or a detector-specific score)
	Observed    float64
	Baseline    float64
	Unit        string
	Description string
}

// Signature is the dedup key (metric + kind), matching store.AnomalyEvent.
func (e Event) Signature() string { return e.Metric + "|" + e.Kind }

// Source supplies the time-series the engine reasons over. store.ClusterRepo
// satisfies it; tests use a small fake.
type Source interface {
	ListMetricsSamplesRange(ctx context.Context, cluster, node string, since time.Time) ([]*store.MetricsSample, error)
	ListNodeStatusSamplesRange(ctx context.Context, cluster, node string, since time.Time) ([]*store.NodeStatusSample, error)
	ListInnoDBSamplesRange(ctx context.Context, cluster, node string, since time.Time) ([]*store.InnoDBSample, error)
	ListMetricsHourly(ctx context.Context, cluster, node string, since time.Time) ([]*store.MetricsHourlyBucket, error)
	GetServerConfig(ctx context.Context, cluster, node string) ([]byte, error)
}

// Config tunes the engine.
type Config struct {
	BaselineDays int // how far back the learned baseline reaches (default 14)
	Now          func() time.Time
}

func (c Config) baselineDays() int {
	if c.BaselineDays <= 0 {
		return 14
	}
	return c.BaselineDays
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Engine detects anomalies for a node from its time-series.
type Engine struct {
	src Source
	cfg Config
}

// NewEngine builds an engine over the given source.
func NewEngine(src Source, cfg Config) *Engine { return &Engine{src: src, cfg: cfg} }

// nodeData is the assembled time-series for one node, shared across detectors.
type nodeData struct {
	now            time.Time
	recentStart    time.Time
	metrics        []*store.MetricsSample
	status         []*store.NodeStatusSample
	innodb         []*store.InnoDBSample
	maxConnections float64 // 0 = unknown
}

// Scan gathers a node's series and runs every detector. Detector and gather
// failures are non-fatal: a partial result is more useful than none. The metric
// count + observed history span are returned so callers can show "watching N
// metrics over M days".
func (e *Engine) Scan(ctx context.Context, cluster, node string) ([]Event, error) {
	now := e.cfg.now()
	since := now.AddDate(0, 0, -e.cfg.baselineDays())

	d := &nodeData{now: now, recentStart: now.Add(-recentWindow)}
	d.metrics, _ = e.src.ListMetricsSamplesRange(ctx, cluster, node, since)
	d.status, _ = e.src.ListNodeStatusSamplesRange(ctx, cluster, node, since)
	d.innodb, _ = e.src.ListInnoDBSamplesRange(ctx, cluster, node, since)
	d.maxConnections = e.readMaxConnections(ctx, cluster, node)

	var events []Event
	events = append(events, detectMetricDeviations(d)...)
	events = append(events, detectReplicationLag(d)...)
	events = append(events, detectConnectionSaturation(d)...)
	events = append(events, detectInnoDB(d)...)
	events = append(events, detectReachabilityFlaps(d)...)
	return events, nil
}

// readMaxConnections pulls max_connections out of the server_config snapshot
// (best-effort; 0 when unavailable disables the saturation forecast).
func (e *Engine) readMaxConnections(ctx context.Context, cluster, node string) float64 {
	raw, err := e.src.GetServerConfig(ctx, cluster, node)
	if err != nil || len(raw) == 0 {
		return 0
	}
	var cfg struct {
		Variables map[string]string `json:"variables"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return 0
	}
	return parseFloat(cfg.Variables["max_connections"])
}
