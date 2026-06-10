package team

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists team data in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore wraps a pgx pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// ── Teams ────────────────────────────────────────────────────────────────────

func (s *Store) ListTeams(ctx context.Context) ([]*Team, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, description, parent_id, created_at, updated_at
		FROM dbctl_teams ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Team{}
	for rows.Next() {
		t, err := scanTeam(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTeam(ctx context.Context, id uuid.UUID) (*Team, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT id, name, description, parent_id, created_at, updated_at FROM dbctl_teams WHERE id = $1`, id)
	t, err := scanTeam(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	return t, err
}

func (s *Store) CreateTeam(ctx context.Context, input CreateTeamInput) (*Team, error) {
	var t Team
	var parentID *uuid.UUID
	if input.ParentID != nil && *input.ParentID != uuid.Nil {
		parentID = input.ParentID
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO dbctl_teams (name, description, parent_id)
		VALUES ($1, $2, $3)
		RETURNING id, name, description, parent_id, created_at, updated_at`,
		input.Name, input.Description, parentID,
	).Scan(&t.ID, &t.Name, &t.Description, &t.ParentID, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrTeamExists
		}
		return nil, err
	}
	return &t, nil
}

func (s *Store) UpdateTeam(ctx context.Context, id uuid.UUID, input UpdateTeamInput) (*Team, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE dbctl_teams SET name=$1, description=$2, updated_at=NOW()
		WHERE id=$3
		RETURNING id, name, description, parent_id, created_at, updated_at`,
		input.Name, input.Description, id)
	t, err := scanTeam(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	if err != nil && isUniqueViolation(err) {
		return nil, ErrTeamExists
	}
	return t, err
}

func (s *Store) DeleteTeam(ctx context.Context, id uuid.UUID) error {
	res, err := s.pool.Exec(ctx, `DELETE FROM dbctl_teams WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrTeamNotFound
	}
	return nil
}

// HasSubTeams reports whether the team has any sub-teams.
func (s *Store) HasSubTeams(ctx context.Context, id uuid.UUID) (bool, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM dbctl_teams WHERE parent_id=$1`, id).Scan(&count)
	return count > 0, err
}

// ── Members ──────────────────────────────────────────────────────────────────

func (s *Store) ListMembers(ctx context.Context, teamID uuid.UUID) ([]Member, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.username, u.role
		FROM dbctl_team_members tm
		JOIN dbctl_users u ON u.id = tm.user_id
		WHERE tm.team_id = $1
		ORDER BY u.username`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) AddMember(ctx context.Context, teamID, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO dbctl_team_members (team_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		teamID, userID)
	return err
}

func (s *Store) RemoveMember(ctx context.Context, teamID, userID uuid.UUID) error {
	res, err := s.pool.Exec(ctx,
		`DELETE FROM dbctl_team_members WHERE team_id=$1 AND user_id=$2`, teamID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrMemberNotFound
	}
	return nil
}

// ── Cluster access ───────────────────────────────────────────────────────────

func (s *Store) ListClusterAccess(ctx context.Context, teamID uuid.UUID) ([]ClusterAccess, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tca.team_id, tca.cluster_id, c.name, tca.role
		FROM dbctl_team_cluster_access tca
		JOIN clusters c ON c.id = tca.cluster_id
		WHERE tca.team_id = $1
		ORDER BY c.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClusterAccess{}
	for rows.Next() {
		var ca ClusterAccess
		if err := rows.Scan(&ca.TeamID, &ca.ClusterID, &ca.ClusterName, &ca.Role); err != nil {
			return nil, err
		}
		out = append(out, ca)
	}
	return out, rows.Err()
}

func (s *Store) SetClusterAccess(ctx context.Context, teamID, clusterID uuid.UUID, role string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO dbctl_team_cluster_access (team_id, cluster_id, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (team_id, cluster_id) DO UPDATE SET role = EXCLUDED.role`,
		teamID, clusterID, role)
	return err
}

func (s *Store) DeleteClusterAccess(ctx context.Context, teamID, clusterID uuid.UUID) error {
	res, err := s.pool.Exec(ctx,
		`DELETE FROM dbctl_team_cluster_access WHERE team_id=$1 AND cluster_id=$2`, teamID, clusterID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNoClusterAccess
	}
	return nil
}

// ── Schema access ────────────────────────────────────────────────────────────

func (s *Store) ListSchemaAccess(ctx context.Context, teamID uuid.UUID) ([]SchemaAccess, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tsa.team_id, tsa.cluster_id, c.name,
		       ARRAY_AGG(tsa.schema_name ORDER BY tsa.schema_name) AS schemas
		FROM dbctl_team_schema_access tsa
		JOIN clusters c ON c.id = tsa.cluster_id
		WHERE tsa.team_id = $1
		GROUP BY tsa.team_id, tsa.cluster_id, c.name
		ORDER BY c.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SchemaAccess{}
	for rows.Next() {
		var sa SchemaAccess
		if err := rows.Scan(&sa.TeamID, &sa.ClusterID, &sa.ClusterName, &sa.Schemas); err != nil {
			return nil, err
		}
		out = append(out, sa)
	}
	return out, rows.Err()
}

// SetSchemaAccess replaces all schema grants for (teamID, clusterID) with the given list.
func (s *Store) SetSchemaAccess(ctx context.Context, teamID, clusterID uuid.UUID, schemas []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx,
		`DELETE FROM dbctl_team_schema_access WHERE team_id=$1 AND cluster_id=$2`, teamID, clusterID); err != nil {
		return err
	}
	for _, schema := range schemas {
		if _, err := tx.Exec(ctx,
			`INSERT INTO dbctl_team_schema_access (team_id, cluster_id, schema_name) VALUES ($1, $2, $3)
			 ON CONFLICT DO NOTHING`, teamID, clusterID, schema); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) DeleteSchemaAccess(ctx context.Context, teamID, clusterID uuid.UUID, schema string) error {
	res, err := s.pool.Exec(ctx,
		`DELETE FROM dbctl_team_schema_access WHERE team_id=$1 AND cluster_id=$2 AND schema_name=$3`,
		teamID, clusterID, schema)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNoClusterAccess
	}
	return nil
}

// ── Effective access (used by middleware cache) ───────────────────────────────

// GetEffectiveAccessByUsername computes the merged cluster+schema access for a user
// across all their team memberships. Used by the cache to populate entries.
func (s *Store) GetEffectiveAccessByUsername(ctx context.Context, username string) (*EffectiveAccess, error) {
	// Get all cluster access grants for teams the user belongs to, including
	// sub-teams: membership in a parent team inherits grants from every team
	// beneath it (parent → child propagation). team_tree walks parent_id down
	// from each directly-joined team.
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE team_tree AS (
			SELECT tm.team_id
			FROM dbctl_team_members tm
			JOIN dbctl_users u ON u.id = tm.user_id
			WHERE u.username = $1
			UNION
			SELECT t.id
			FROM dbctl_teams t
			JOIN team_tree tt ON t.parent_id = tt.team_id
		)
		SELECT c.name, tca.role
		FROM team_tree tt
		JOIN dbctl_team_cluster_access tca ON tca.team_id = tt.team_id
		JOIN clusters c ON c.id = tca.cluster_id`, username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ea := &EffectiveAccess{
		ClusterRoles:   make(map[string]string),
		AllowedSchemas: make(map[string][]string),
	}

	for rows.Next() {
		var clusterName, role string
		if err := rows.Scan(&clusterName, &role); err != nil {
			return nil, err
		}
		// If user has multiple team grants on the same cluster, take the highest role.
		if existing, ok := ea.ClusterRoles[clusterName]; !ok || roleOrder(role) > roleOrder(existing) {
			ea.ClusterRoles[clusterName] = role
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Get schema access for the same team tree (parent → child inheritance).
	schemaRows, err := s.pool.Query(ctx, `
		WITH RECURSIVE team_tree AS (
			SELECT tm.team_id
			FROM dbctl_team_members tm
			JOIN dbctl_users u ON u.id = tm.user_id
			WHERE u.username = $1
			UNION
			SELECT t.id
			FROM dbctl_teams t
			JOIN team_tree tt ON t.parent_id = tt.team_id
		)
		SELECT c.name, tsa.schema_name
		FROM team_tree tt
		JOIN dbctl_team_schema_access tsa ON tsa.team_id = tt.team_id
		JOIN clusters c ON c.id = tsa.cluster_id`, username)
	if err != nil {
		return nil, err
	}
	defer schemaRows.Close()

	schemaMap := make(map[string]map[string]struct{})
	for schemaRows.Next() {
		var clusterName, schema string
		if err := schemaRows.Scan(&clusterName, &schema); err != nil {
			return nil, err
		}
		if schemaMap[clusterName] == nil {
			schemaMap[clusterName] = make(map[string]struct{})
		}
		schemaMap[clusterName][schema] = struct{}{}
	}
	if err := schemaRows.Err(); err != nil {
		return nil, err
	}

	for clusterName, schemaSet := range schemaMap {
		schemas := make([]string, 0, len(schemaSet))
		for s := range schemaSet {
			schemas = append(schemas, s)
		}
		ea.AllowedSchemas[clusterName] = schemas
	}

	return ea, nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

func scanTeam(row pgx.Row) (*Team, error) {
	var t Team
	if err := row.Scan(&t.ID, &t.Name, &t.Description, &t.ParentID, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}

func roleOrder(role string) int {
	switch role {
	case "viewer":
		return 0
	case "operator":
		return 1
	case "dba":
		return 2
	case "admin":
		return 3
	}
	return -1
}

// isUniqueViolation reports whether err is a PostgreSQL unique-constraint error
// (SQLSTATE 23505). It inspects the typed pg error via the SQLState() interface
// rather than matching error text, so it cannot false-positive on unrelated
// errors that happen to contain the word "unique".
func isUniqueViolation(err error) bool {
	type sqlStater interface{ SQLState() string }
	var s sqlStater
	if errors.As(err, &s) {
		return s.SQLState() == "23505"
	}
	return false
}
