// Package analyzer is the ANALYZER component: it reads snapshot data that the
// SCHEDULER wrote to PostgreSQL, runs all performance-analysis functions, and
// persists computed Recommendation rows so the HTTP SERVER can serve them
// without repeating expensive live queries on every request.
//
// The ANALYZER exposes no HTTP endpoint. It communicates exclusively via
// PostgreSQL (shared data bus).
//
// Component dependencies (ANALYZER imports):
//   - pkg/core/logger       (structured logging)
//   - internal/store        (snapshot reads + recommendation writes)
//   - internal/mysql        (live queries for analysis that cannot come from snapshots)
//   - internal/pmm          (optional PMM enrichment)
//   - internal/credentials  (MySQL credential retrieval)
//
// The ANALYZER does NOT import:
//   - internal/api          (no HTTP concern)
//   - internal/auth         (no authentication concern)
package analyzer

import (
	"context"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// SnapshotReader is what the analyzer reads from the store (read-only, narrow).
// The concrete store.ClusterRepo satisfies this via Go duck typing.
type SnapshotReader interface {
	List(ctx context.Context) ([]*store.ClusterSummary, error)
	Get(ctx context.Context, name string) (*store.Cluster, error)

	ListTableStatSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*store.TableStatSnapshot, error)
	ListSlowQuerySnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.SlowQuerySnapshot, error)
	ListIndexUsageSnapshots(ctx context.Context, clusterName, nodeHostname, schemaName, tableName string, since time.Time) ([]*store.IndexUsageSnapshot, error)
	RecentLockSnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*store.LockSnapshot, error)
	InsertLockSnapshot(ctx context.Context, s *store.LockSnapshot) error
	LatestInnoDBSamples(ctx context.Context, clusterName string) ([]*store.InnoDBSample, error)
	GetAppSettings(ctx context.Context) (*store.AppSettings, error)
	// SumQueryDigestMetrics aggregates the stored QAN digest deltas for a node over
	// [since, until) — used by the workload analyzer to classify the read/write mix.
	SumQueryDigestMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*store.QueryDigestSummary, error)
}

// RecommendationWriter is what the analyzer writes to the store.
// The concrete store.ClusterRepo (extended with UpsertRecommendations) satisfies this.
type RecommendationWriter interface {
	UpsertRecommendations(ctx context.Context, clusterName, nodeHostname string, recs []domain.Recommendation) error
	ListRecommendations(ctx context.Context, clusterName, nodeHostname string) ([]domain.Recommendation, error)
	DeleteRecommendationsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	// UpsertAdvisorMeta persists PMM host-metrics + status JSON blobs for a node.
	UpsertAdvisorMeta(ctx context.Context, clusterName, nodeHostname string, hostMetrics, pmmStatus []byte) error
	// UpsertServerConfig persists the server-configuration snapshot (tuning
	// variables + usage counters) consumed by the Smart Advisor.
	UpsertServerConfig(ctx context.Context, clusterName, nodeHostname string, serverConfig []byte) error
}

// AnalyzerStore combines read and write access for the analyzer subprocess.
type AnalyzerStore interface {
	SnapshotReader
	RecommendationWriter
}
