// Package anomaly is dbctl's Incident Radar: it learns a per-node statistical
// baseline from the time-series dbctl already collects (metrics_samples,
// node_status_samples, innodb_samples) and flags deviations, trends and
// saturation forecasts. Detection is deterministic and cheap — no LLM is used
// here; the optional LLM layer (scheduler/anomaly_scan) only interprets the
// events this package produces.
package anomaly

import (
	"math"
	"sort"
	"time"
)

// point is one timestamped metric value.
type point struct {
	t time.Time
	v float64
}

// baseline summarises a node's normal behaviour for one metric. It carries both
// classical (mean/std) and robust (median/MAD) statistics; the robust pair is
// preferred for scoring because a single spike in the history barely moves the
// median, whereas it inflates the mean+std and hides the next spike.
type baseline struct {
	n      int
	mean   float64
	std    float64
	median float64
	mad    float64 // median absolute deviation
}

// computeBaseline derives statistics from the given values. Returns ok=false when
// there are too few points to be meaningful.
func computeBaseline(values []float64) (baseline, bool) {
	n := len(values)
	if n < minBaselineSamples {
		return baseline{}, false
	}

	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)

	var sq float64
	for _, v := range values {
		d := v - mean
		sq += d * d
	}
	std := math.Sqrt(sq / float64(n))

	median := medianOf(values)
	devs := make([]float64, n)
	for i, v := range values {
		devs[i] = math.Abs(v - median)
	}
	mad := medianOf(devs)

	return baseline{n: n, mean: mean, std: std, median: median, mad: mad}, true
}

// degenerateZ is the magnitude assigned when the baseline had zero dispersion
// (a perfectly flat history) but the observed value still moved materially. Such
// a step change is a real anomaly, so it scores above the critical threshold.
const degenerateZ = zCritical + 1

// robustZ scores how far x sits from the baseline, in robust-sigma units. It uses
// the MAD (scaled by 1.4826 to match a normal stddev) and falls back to the
// classical std when the MAD is zero. When the history is perfectly flat (both
// dispersions zero), it returns a large signed score iff x deviates beyond a
// small relative tolerance — so an idle→busy step is caught, but float noise on a
// truly steady metric is not.
func (b baseline) robustZ(x float64) float64 {
	sigma := b.mad * 1.4826
	center := b.median
	if sigma == 0 {
		sigma = b.std
		center = b.mean
	}
	if sigma == 0 {
		tol := math.Max(1e-9, 0.05*math.Abs(center))
		if math.Abs(x-center) <= tol {
			return 0
		}
		return math.Copysign(degenerateZ, x-center)
	}
	return (x - center) / sigma
}

// center returns the baseline's representative value (median, or mean when the
// series was flat).
func (b baseline) center() float64 {
	if b.mad == 0 && b.std != 0 {
		return b.mean
	}
	return b.median
}

func medianOf(in []float64) float64 {
	if len(in) == 0 {
		return 0
	}
	s := append([]float64(nil), in...)
	sort.Float64s(s)
	mid := len(s) / 2
	if len(s)%2 == 1 {
		return s[mid]
	}
	return (s[mid-1] + s[mid]) / 2
}

// splitByWindow partitions points into history (t < recentStart) and recent
// (t >= recentStart), preserving order.
func splitByWindow(pts []point, recentStart time.Time) (history, recent []point) {
	for _, p := range pts {
		if p.t.Before(recentStart) {
			history = append(history, p)
		} else {
			recent = append(recent, p)
		}
	}
	return history, recent
}

// values extracts the v field of each point.
func values(pts []point) []float64 {
	out := make([]float64, len(pts))
	for i, p := range pts {
		out[i] = p.v
	}
	return out
}

// mean averages a slice; 0 for empty.
func mean(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	var s float64
	for _, v := range vs {
		s += v
	}
	return s / float64(len(vs))
}

// linregSlope returns the least-squares slope (units per second) of v over t and
// the coefficient of determination R². Used for trend/saturation forecasting.
func linregSlope(pts []point) (slopePerSec float64, r2 float64) {
	n := float64(len(pts))
	if n < 2 {
		return 0, 0
	}
	t0 := pts[0].t
	var sx, sy, sxx, sxy, syy float64
	for _, p := range pts {
		x := p.t.Sub(t0).Seconds()
		y := p.v
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
		syy += y * y
	}
	denom := n*sxx - sx*sx
	if denom == 0 {
		return 0, 0
	}
	slope := (n*sxy - sx*sy) / denom
	// R²
	num := n*sxy - sx*sy
	den := math.Sqrt((n*sxx - sx*sx) * (n*syy - sy*sy))
	if den != 0 {
		r := num / den
		r2 = r * r
	}
	return slope, r2
}
