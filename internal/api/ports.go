// Package api contains the HTTP SERVER component boundary declarations.
//
// The HTTP SERVER is the ONLY component that exposes HTTP. It reads pre-computed
// recommendations written by the ANALYZER component from PostgreSQL, instead of
// running live analysis on every request.
//
// This file defines the narrow interfaces the HTTP server needs from the store
// for recommendation serving. The concrete store.ClusterRepo (once extended with
// UpsertRecommendations/ListRecommendations) satisfies these via Go duck typing.
package api

import (
	"context"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/domain"
)

// RecommendationReader is what the advisor HTTP handler needs from the store.
// Narrow interface — only read access to pre-computed recommendations.
type RecommendationReader interface {
	ListRecommendations(ctx context.Context, clusterName, nodeHostname string) ([]domain.Recommendation, error)
}
