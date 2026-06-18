// Package team implements 2-level team hierarchies for cluster and schema access.
// Users gain access to clusters by being members of teams that have cluster access
// grants. Schema access restricts visible/operable MySQL schemas within a cluster.
package team

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Team is a named group of dbctl users that can be granted cluster access.
// parent_id IS NOT NULL indicates a sub-team; the app enforces max 2 levels.
type Team struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	// Populated when fetching with members/sub-teams (not persisted).
	SubTeams []*Team  `json:"sub_teams,omitempty"`
	Members  []Member `json:"members,omitempty"`
}

// Member links a dbctl user to a team.
type Member struct {
	UserID   uuid.UUID `json:"user_id"`
	Username string    `json:"username"`
	Role     string    `json:"role"`
}

// ClusterAccess grants a team access to a cluster with a role ceiling.
type ClusterAccess struct {
	TeamID      uuid.UUID `json:"team_id"`
	ClusterID   uuid.UUID `json:"cluster_id"`
	ClusterName string    `json:"cluster_name"`
	Role        string    `json:"role"`
}

// SchemaAccess lists the MySQL schemas a team may operate on for a cluster.
// Empty list means no restriction. "*" also means no restriction.
type SchemaAccess struct {
	TeamID      uuid.UUID `json:"team_id"`
	ClusterID   uuid.UUID `json:"cluster_id"`
	ClusterName string    `json:"cluster_name"`
	Schemas     []string  `json:"schemas"`
}

// EffectiveAccess is the merged cluster ACL for a user across all their teams,
// keyed by cluster name. It is cached per-user with a short TTL.
type EffectiveAccess struct {
	// ClusterRoles maps cluster name → effective role ceiling (from team grants).
	// Only contains team-derived entries; direct JWT clusters are handled by the
	// existing ClusterAccessMiddleware.
	ClusterRoles map[string]string

	// AllowedSchemas maps cluster name → allowed schema list. nil or empty list
	// means no restriction (all schemas visible). "*" in list also means no restriction.
	AllowedSchemas map[string][]string
}

// CanAccessCluster reports whether team access grants the user access to clusterName.
func (e *EffectiveAccess) CanAccessCluster(clusterName string) bool {
	if e == nil {
		return false
	}
	_, ok := e.ClusterRoles[clusterName]
	return ok
}

// SchemasForCluster returns the allowed schemas for clusterName, or nil for unrestricted.
func (e *EffectiveAccess) SchemasForCluster(clusterName string) []string {
	if e == nil {
		return nil
	}
	schemas := e.AllowedSchemas[clusterName]
	if len(schemas) == 0 {
		return nil
	}
	for _, s := range schemas {
		if s == "*" {
			return nil
		}
	}
	return schemas
}

// CreateTeamInput holds fields required to create a team.
type CreateTeamInput struct {
	Name        string
	Description string
	ParentID    *uuid.UUID
}

// UpdateTeamInput holds updatable team fields.
type UpdateTeamInput struct {
	Name        string
	Description string
}

var (
	ErrTeamNotFound      = errors.New("team not found")
	ErrTeamExists        = errors.New("team with that name already exists")
	ErrTooManyLevels     = errors.New("sub-teams cannot have sub-teams (max 2 levels)")
	ErrHasSubTeams       = errors.New("cannot delete team with sub-teams")
	ErrMemberNotFound    = errors.New("member not found in team")
	ErrMemberExists      = errors.New("user is already a member of this team")
	ErrNoClusterAccess   = errors.New("team has no access grant for this cluster")
)
