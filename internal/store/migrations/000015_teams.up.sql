-- Teams: 2-level hierarchy (parent team + sub-teams) for cluster and schema access.
-- Users gain cluster access by being members of teams that have cluster access grants.
-- Schema access restricts which MySQL schemas a team can operate on within a cluster.

CREATE TABLE dbctl_teams (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name        VARCHAR(100) UNIQUE NOT NULL,
    description TEXT         NOT NULL DEFAULT '',
    parent_id   UUID         REFERENCES dbctl_teams(id) ON DELETE RESTRICT,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Application enforces max 2 levels: a sub-team (parent_id IS NOT NULL) may not
-- itself be a parent. Enforced in the service layer rather than a DB constraint
-- so the error message can be descriptive.

CREATE TABLE dbctl_team_members (
    team_id UUID NOT NULL REFERENCES dbctl_teams(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES dbctl_users(id) ON DELETE CASCADE,
    PRIMARY KEY (team_id, user_id)
);

-- Role is a ceiling: the effective role for a user on this cluster via team access
-- is min(user.global_role, team.role_on_cluster).
CREATE TABLE dbctl_team_cluster_access (
    team_id    UUID        NOT NULL REFERENCES dbctl_teams(id) ON DELETE CASCADE,
    cluster_id UUID        NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    role       VARCHAR(20) NOT NULL DEFAULT 'viewer',
    PRIMARY KEY (team_id, cluster_id)
);

-- Schema access: if rows exist for a (team, cluster) pair the team members can only
-- see/operate on those schemas. Use schema_name = '*' to explicitly allow all schemas
-- (equivalent to no restriction). When no rows exist the team has no schema filter.
CREATE TABLE dbctl_team_schema_access (
    team_id     UUID        NOT NULL REFERENCES dbctl_teams(id) ON DELETE CASCADE,
    cluster_id  UUID        NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    schema_name VARCHAR(64) NOT NULL,
    PRIMARY KEY (team_id, cluster_id, schema_name)
);

CREATE INDEX idx_team_members_user   ON dbctl_team_members(user_id);
CREATE INDEX idx_team_members_team   ON dbctl_team_members(team_id);
CREATE INDEX idx_team_cluster_team   ON dbctl_team_cluster_access(team_id);
CREATE INDEX idx_team_schema_team    ON dbctl_team_schema_access(team_id);
