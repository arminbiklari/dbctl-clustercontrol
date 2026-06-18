package anomaly

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// metricSpec describes one gauge/rate the deviation detector watches and which
// directions of deviation are meaningful for it.
type metricSpec struct {
	name       string
	unit       string
	watchSpike bool
	watchDrop  bool
	rate       bool // metric is a cumulative counter → convert to per-second rate
	get        func(*store.MetricsSample) *float64
	spikeText  string // why a spike matters (for the description)
	dropText   string
}

func deviationSpecs() []metricSpec {
	return []metricSpec{
		{
			name: "qps", unit: "q/s", watchSpike: true, watchDrop: true,
			get:       func(s *store.MetricsSample) *float64 { return s.QPS },
			spikeText: "load surge", dropText: "possible stall or outage",
		},
		{
			name: "threads_running", unit: "threads", watchSpike: true,
			get:       func(s *store.MetricsSample) *float64 { return f(s.ThreadsRunning) },
			spikeText: "execution pile-up / contention",
		},
		{
			name: "threads_connected", unit: "conns", watchSpike: true,
			get:       func(s *store.MetricsSample) *float64 { return f(s.ThreadsConnected) },
			spikeText: "connection surge",
		},
		{
			name: "slow_queries", unit: "/s", watchSpike: true, rate: true,
			get:       func(s *store.MetricsSample) *float64 { return f(s.SlowQueries) },
			spikeText: "slow-query rate jump",
		},
	}
}

// detectMetricDeviations scores the tail of each metric against its learned
// baseline and emits spike/drop anomalies past the robust-z thresholds.
func detectMetricDeviations(d *nodeData) []Event {
	var events []Event
	for _, spec := range deviationSpecs() {
		pts := metricPoints(d.metrics, spec)
		history, recent := splitByWindow(pts, d.recentStart)
		if len(recent) == 0 {
			continue
		}
		base, ok := computeBaseline(values(history))
		if !ok {
			continue
		}
		observed := mean(values(recent))
		z := base.robustZ(observed)

		if z > 0 && spec.watchSpike {
			if ev, ok := deviationEvent(spec, KindSpike, z, observed, base, spec.spikeText); ok {
				events = append(events, ev)
			}
		} else if z < 0 && spec.watchDrop {
			if ev, ok := deviationEvent(spec, KindDrop, z, observed, base, spec.dropText); ok {
				events = append(events, ev)
			}
		}
	}
	return events
}

func deviationEvent(spec metricSpec, kind string, z, observed float64, base baseline, why string) (Event, bool) {
	mag := math.Abs(z)
	sev := severityForZ(mag)
	if sev == "" {
		return Event{}, false
	}
	dir := "above"
	if kind == KindDrop {
		dir = "below"
	}
	desc := fmt.Sprintf("%s is %.2g %s (%s ~%.2g, %.1fσ)",
		spec.name, observed, spec.unit, dir, base.center(), mag)
	if why != "" {
		desc += " — " + why
	}
	return Event{
		Metric: spec.name, Kind: kind, Severity: sev, Score: mag,
		Observed: observed, Baseline: base.center(), Unit: spec.unit, Description: desc,
	}, true
}

// detectReplicationLag flags a replica whose seconds_behind is trending upward,
// and forecasts when it will cross the lag threshold.
func detectReplicationLag(d *nodeData) []Event {
	const lagThresholdSec = 300.0

	var pts []point
	for _, s := range d.status {
		if s.SecondsBehind != nil && *s.SecondsBehind >= 0 {
			pts = append(pts, point{t: s.CapturedAt, v: float64(*s.SecondsBehind)})
		}
	}
	// Only consider the recent window's trajectory, but need enough points.
	recent := tailSince(pts, d.now.Add(-2*recentWindow))
	if len(recent) < minTrendSamples {
		return nil
	}
	slope, r2 := linregSlope(recent) // seconds of lag per second of wall-clock
	latest := recent[len(recent)-1].v
	// Require a clear, sustained climb (r² guards against noisy flapping).
	if slope <= 0.05 || r2 < 0.5 {
		return nil
	}

	sev := SevWarning
	desc := fmt.Sprintf("replication lag climbing %.0fs/min (now %.0fs)", slope*60, latest)
	if latest >= lagThresholdSec {
		sev = SevCritical
		desc = fmt.Sprintf("replication lag %.0fs and rising %.0fs/min", latest, slope*60)
	} else if eta := (lagThresholdSec - latest) / slope; eta > 0 && eta < 3600 {
		desc += fmt.Sprintf(", ~%s to %.0fs threshold", humanDuration(eta), lagThresholdSec)
		sev = SevCritical
	}
	return []Event{{
		Metric: "seconds_behind", Kind: KindTrend, Severity: sev, Score: slope,
		Observed: latest, Baseline: 0, Unit: "s", Description: desc,
	}}
}

// detectConnectionSaturation forecasts threads_connected hitting max_connections.
func detectConnectionSaturation(d *nodeData) []Event {
	if d.maxConnections <= 0 {
		return nil
	}
	var pts []point
	for _, s := range d.metrics {
		if s.ThreadsConnected != nil {
			pts = append(pts, point{t: s.CapturedAt, v: float64(*s.ThreadsConnected)})
		}
	}
	recent := tailSince(pts, d.now.Add(-4*recentWindow))
	if len(recent) < minTrendSamples {
		return nil
	}
	latest := recent[len(recent)-1].v
	usage := latest / d.maxConnections

	// Already dangerously high → critical regardless of slope.
	if usage >= 0.9 {
		return []Event{{
			Metric: "threads_connected", Kind: KindSaturation, Severity: SevCritical, Score: usage,
			Observed: latest, Baseline: d.maxConnections, Unit: "conns",
			Description: fmt.Sprintf("connections at %.0f%% of max_connections (%.0f/%.0f)", usage*100, latest, d.maxConnections),
		}}
	}
	slope, r2 := linregSlope(recent)
	if slope <= 0 || r2 < 0.5 || usage < 0.5 {
		return nil
	}
	eta := (d.maxConnections - latest) / slope
	if eta <= 0 || eta > 6*3600 {
		return nil
	}
	sev := SevWarning
	if eta < 1800 {
		sev = SevCritical
	}
	return []Event{{
		Metric: "threads_connected", Kind: KindSaturation, Severity: sev, Score: usage,
		Observed: latest, Baseline: d.maxConnections, Unit: "conns",
		Description: fmt.Sprintf("connections trending toward max_connections: %.0f/%.0f, ~%s to exhaustion",
			latest, d.maxConnections, humanDuration(eta)),
	}}
}

// detectInnoDB flags buffer-pool hit-ratio drops and deadlock-rate spikes.
func detectInnoDB(d *nodeData) []Event {
	var events []Event

	// Buffer pool hit ratio drop vs baseline (and below a sane floor).
	var hit []point
	for _, s := range d.innodb {
		if s.BufferPoolHitRatio != nil {
			hit = append(hit, point{t: s.CapturedAt, v: *s.BufferPoolHitRatio})
		}
	}
	history, recent := splitByWindow(hit, d.recentStart)
	if len(recent) > 0 {
		if base, ok := computeBaseline(values(history)); ok {
			observed := mean(values(recent))
			z := base.robustZ(observed)
			if z < 0 && math.Abs(z) >= zWarning && observed < 0.99 {
				sev := severityForZ(math.Abs(z))
				events = append(events, Event{
					Metric: "buffer_pool_hit_ratio", Kind: KindDrop, Severity: sev, Score: math.Abs(z),
					Observed: observed, Baseline: base.center(), Unit: "ratio",
					Description: fmt.Sprintf("buffer pool hit ratio dropped to %.4f (baseline ~%.4f, %.1fσ) — working set may exceed the pool",
						observed, base.center(), math.Abs(z)),
				})
			}
		}
	}

	// Deadlock rate spike from the cumulative deadlocks counter.
	dl := counterRate(innodbDeadlockPoints(d.innodb))
	history, recent = splitByWindow(dl, d.recentStart)
	if len(recent) > 0 {
		if base, ok := computeBaseline(values(history)); ok {
			observed := mean(values(recent))
			z := base.robustZ(observed)
			if z > 0 && math.Abs(z) >= zWarning && observed > 0 {
				sev := severityForZ(math.Abs(z))
				events = append(events, Event{
					Metric: "deadlocks", Kind: KindSpike, Severity: sev, Score: math.Abs(z),
					Observed: observed, Baseline: base.center(), Unit: "/s",
					Description: fmt.Sprintf("deadlock rate spiking to %.2g/s (baseline ~%.2g, %.1fσ)",
						observed, base.center(), math.Abs(z)),
				})
			}
		}
	}
	return events
}

// detectReachabilityFlaps flags a node going unreachable repeatedly in the window.
func detectReachabilityFlaps(d *nodeData) []Event {
	cut := d.now.Add(-4 * recentWindow)
	var total, down int
	for _, s := range d.status {
		if s.CapturedAt.Before(cut) {
			continue
		}
		total++
		if !s.Reachable {
			down++
		}
	}
	if total < minTrendSamples || down == 0 {
		return nil
	}
	frac := float64(down) / float64(total)
	if down < 2 {
		return nil
	}
	sev := SevWarning
	if frac >= 0.5 {
		sev = SevCritical
	}
	return []Event{{
		Metric: "reachable", Kind: KindFlap, Severity: sev, Score: frac,
		Observed: float64(down), Baseline: float64(total), Unit: "events",
		Description: fmt.Sprintf("node unreachable in %d of last %d polls (%.0f%%) — connectivity flapping",
			down, total, frac*100),
	}}
}

// ── helpers ─────────────────────────────────────────────────────────────────

const minTrendSamples = 4

// metricPoints extracts a clean point series for a metric, converting cumulative
// counters to per-second rates when spec.rate is set.
func metricPoints(samples []*store.MetricsSample, spec metricSpec) []point {
	var raw []point
	for _, s := range samples {
		if v := spec.get(s); v != nil {
			raw = append(raw, point{t: s.CapturedAt, v: *v})
		}
	}
	if spec.rate {
		return counterRate(raw)
	}
	return raw
}

// counterRate converts a monotonically-increasing counter series into a
// per-second rate series, dropping intervals where the counter reset.
func counterRate(pts []point) []point {
	if len(pts) < 2 {
		return nil
	}
	out := make([]point, 0, len(pts)-1)
	for i := 1; i < len(pts); i++ {
		dt := pts[i].t.Sub(pts[i-1].t).Seconds()
		dv := pts[i].v - pts[i-1].v
		if dt <= 0 || dv < 0 {
			continue
		}
		out = append(out, point{t: pts[i].t, v: dv / dt})
	}
	return out
}

func innodbDeadlockPoints(samples []*store.InnoDBSample) []point {
	var pts []point
	for _, s := range samples {
		if s.Deadlocks != nil {
			pts = append(pts, point{t: s.CapturedAt, v: float64(*s.Deadlocks)})
		}
	}
	return pts
}

// tailSince returns the points at/after cut (assumes ascending order).
func tailSince(pts []point, cut time.Time) []point {
	var out []point
	for _, p := range pts {
		if !p.t.Before(cut) {
			out = append(out, p)
		}
	}
	return out
}

func severityForZ(absZ float64) string {
	switch {
	case absZ >= zCritical:
		return SevCritical
	case absZ >= zWarning:
		return SevWarning
	default:
		return ""
	}
}

func f(p *int64) *float64 {
	if p == nil {
		return nil
	}
	v := float64(*p)
	return &v
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

func humanDuration(sec float64) string {
	d := time.Duration(sec) * time.Second
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%.1fh", d.Hours())
}
