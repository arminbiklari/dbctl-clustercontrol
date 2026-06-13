package ai

import (
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"
)

// humanSince renders how long ago t was, compactly (for "active 12m" labels).
func humanSince(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	default:
		return fmt.Sprintf("%.1fd", d.Hours()/24)
	}
}

// truncate shortens s to at most n bytes (cutting back to a rune boundary so a
// multi-byte character is never split), appending an ellipsis when cut.
func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// humanBytes renders a byte count in binary units, keeping prompts compact and
// unambiguous for the model.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit && n > -unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	val := float64(n)
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	i := -1
	for (val >= unit || val <= -unit) && i < len(units)-1 {
		val /= unit
		i++
	}
	return strconv.FormatFloat(val, 'f', 1, 64) + " " + units[i]
}

func strDeref(p *string) string {
	if p == nil || *p == "" {
		return "-"
	}
	return *p
}

func i64Deref(p *int64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatInt(*p, 10)
}

func f64Deref(p *float64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatFloat(*p, 'f', 2, 64)
}
