package team

import (
	"context"

	"github.com/google/uuid"
)

// Service implements team management and effective access computation.
type Service struct {
	store *Store
	cache *accessCache
}

// NewService creates a Service backed by the given store.
func NewService(store *Store) *Service {
	return &Service{store: store, cache: newAccessCache()}
}

// ── Team CRUD ─────────────────────────────────────────────────────────────────

func (s *Service) ListTeams(ctx context.Context) ([]*Team, error) {
	teams, err := s.store.ListTeams(ctx)
	if err != nil {
		return nil, err
	}
	// Build tree: attach sub-teams to parents.
	byID := make(map[uuid.UUID]*Team, len(teams))
	var roots []*Team
	for _, t := range teams {
		byID[t.ID] = t
	}
	for _, t := range teams {
		if t.ParentID != nil {
			if parent, ok := byID[*t.ParentID]; ok {
				parent.SubTeams = append(parent.SubTeams, t)
			}
		} else {
			roots = append(roots, t)
		}
	}
	return roots, nil
}

func (s *Service) GetTeam(ctx context.Context, id uuid.UUID) (*Team, error) {
	t, err := s.store.GetTeam(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := s.store.ListMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	t.Members = members
	return t, nil
}

func (s *Service) CreateTeam(ctx context.Context, input CreateTeamInput) (*Team, error) {
	// Enforce max 2 levels: a sub-team may not itself be a parent.
	if input.ParentID != nil && *input.ParentID != uuid.Nil {
		parent, err := s.store.GetTeam(ctx, *input.ParentID)
		if err != nil {
			return nil, err
		}
		if parent.ParentID != nil {
			return nil, ErrTooManyLevels
		}
	}
	return s.store.CreateTeam(ctx, input)
}

func (s *Service) UpdateTeam(ctx context.Context, id uuid.UUID, input UpdateTeamInput) (*Team, error) {
	t, err := s.store.UpdateTeam(ctx, id, input)
	if err != nil {
		return nil, err
	}
	s.cache.invalidateAll()
	return t, nil
}

func (s *Service) DeleteTeam(ctx context.Context, id uuid.UUID) error {
	hasSubs, err := s.store.HasSubTeams(ctx, id)
	if err != nil {
		return err
	}
	if hasSubs {
		return ErrHasSubTeams
	}
	if err := s.store.DeleteTeam(ctx, id); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

// ── Members ───────────────────────────────────────────────────────────────────

func (s *Service) ListMembers(ctx context.Context, teamID uuid.UUID) ([]Member, error) {
	return s.store.ListMembers(ctx, teamID)
}

func (s *Service) AddMember(ctx context.Context, teamID, userID uuid.UUID) error {
	if err := s.store.AddMember(ctx, teamID, userID); err != nil {
		return err
	}
	// Invalidate cache for all users of this team (simpler than per-user lookup).
	s.cache.invalidateAll()
	return nil
}

func (s *Service) RemoveMember(ctx context.Context, teamID, userID uuid.UUID) error {
	if err := s.store.RemoveMember(ctx, teamID, userID); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

// ── Cluster access ────────────────────────────────────────────────────────────

func (s *Service) ListClusterAccess(ctx context.Context, teamID uuid.UUID) ([]ClusterAccess, error) {
	return s.store.ListClusterAccess(ctx, teamID)
}

func (s *Service) SetClusterAccess(ctx context.Context, teamID, clusterID uuid.UUID, role string) error {
	if err := s.store.SetClusterAccess(ctx, teamID, clusterID, role); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

func (s *Service) DeleteClusterAccess(ctx context.Context, teamID, clusterID uuid.UUID) error {
	if err := s.store.DeleteClusterAccess(ctx, teamID, clusterID); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

// ── Schema access ─────────────────────────────────────────────────────────────

func (s *Service) ListSchemaAccess(ctx context.Context, teamID uuid.UUID) ([]SchemaAccess, error) {
	return s.store.ListSchemaAccess(ctx, teamID)
}

func (s *Service) SetSchemaAccess(ctx context.Context, teamID, clusterID uuid.UUID, schemas []string) error {
	if err := s.store.SetSchemaAccess(ctx, teamID, clusterID, schemas); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

func (s *Service) DeleteSchemaAccess(ctx context.Context, teamID, clusterID uuid.UUID, schema string) error {
	if err := s.store.DeleteSchemaAccess(ctx, teamID, clusterID, schema); err != nil {
		return err
	}
	s.cache.invalidateAll()
	return nil
}

// ── Effective access (used by middleware) ─────────────────────────────────────

// EffectiveAccess returns the merged cluster+schema access for a user across all
// their team memberships. Results are cached for 2 minutes.
func (s *Service) EffectiveAccess(ctx context.Context, username string) (*EffectiveAccess, error) {
	if ea, ok := s.cache.get(username); ok {
		return ea, nil
	}
	ea, err := s.store.GetEffectiveAccessByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	s.cache.set(username, ea)
	return ea, nil
}

// AllowedSchemas returns the list of schemas the user may access on clusterName,
// or nil if there is no schema restriction. Nil = unrestricted.
func (s *Service) AllowedSchemas(ctx context.Context, username, clusterName string) ([]string, error) {
	ea, err := s.EffectiveAccess(ctx, username)
	if err != nil {
		return nil, err
	}
	return ea.SchemasForCluster(clusterName), nil
}

// UserTeams returns a summary of team memberships and effective access for a user.
func (s *Service) UserTeams(ctx context.Context, username string) ([]TeamMembership, error) {
	rows, err := s.store.pool.Query(ctx, `
		SELECT t.id, t.name, t.parent_id
		FROM dbctl_team_members tm
		JOIN dbctl_users u ON u.id = tm.user_id
		JOIN dbctl_teams t ON t.id = tm.team_id
		WHERE u.username = $1
		ORDER BY t.name`, username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TeamMembership
	for rows.Next() {
		var tm TeamMembership
		if err := rows.Scan(&tm.TeamID, &tm.TeamName, &tm.ParentID); err != nil {
			return nil, err
		}
		out = append(out, tm)
	}
	return out, rows.Err()
}

// TeamMembership is a lightweight summary used in /auth/me/teams response.
type TeamMembership struct {
	TeamID   uuid.UUID  `json:"team_id"`
	TeamName string     `json:"team_name"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
}

// ErrTeamNotFound sentinel is defined in models.go.
