package domain

import "time"

// Severity levels for advisor recommendations.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

// Recommendation is a single advisor finding produced by the ANALYZER component.
type Recommendation struct {
	ID              int64
	ClusterName     string
	NodeHostname    string
	AnalyzedAt      time.Time
	Severity        string // critical | warning | info
	Category        string
	Object          string
	Message         string
	SuggestedAction string
}

// HostMetrics is optional PMM-sourced enrichment for the analyzed node.
type HostMetrics struct {
	Source             string // "pmm"
	QPS                *float64
	ThreadsRunning     *float64
	BufferPoolHitRatio *float64
	CPUBusy            *float64
	MemUsed            *float64
	DiskIOUtil         *float64
}

// PMMStatus tells the UI whether PMM enrichment ran and, if not, why.
type PMMStatus struct {
	Configured      bool
	AnalyzerEnabled bool
	LookbackDays    int
	MatchedSeries   bool
	Note            string
}

// AnalysisResult is the full output of one analysis pass for a node.
type AnalysisResult struct {
	ClusterName     string
	NodeHostname    string
	Recommendations []Recommendation
	HostMetrics     *HostMetrics
	PMM             *PMMStatus
}
