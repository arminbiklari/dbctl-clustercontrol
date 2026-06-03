-- Local authentication: dbctl login users (distinct from MySQL accounts).
-- A user authenticates with username + password and receives a short-lived
-- JWT access token plus an httpOnly refresh-token cookie.

CREATE TABLE dbctl_users (
    id                   UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    username             VARCHAR(64)  UNIQUE NOT NULL,
    password_hash        TEXT         NOT NULL,            -- bcrypt
    role                 VARCHAR(20)  NOT NULL DEFAULT 'viewer',  -- viewer|operator|dba|admin
    clusters             TEXT[]       NOT NULL DEFAULT '{}',       -- {*} or named clusters
    must_change_password BOOLEAN      NOT NULL DEFAULT FALSE,
    is_active            BOOLEAN      NOT NULL DEFAULT TRUE,
    last_login_at        TIMESTAMPTZ,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Opaque refresh tokens, stored only as a SHA-256 hash so a DB leak cannot be
-- replayed. One row per active session; rotated on every refresh.
CREATE TABLE dbctl_refresh_tokens (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID        NOT NULL REFERENCES dbctl_users(id) ON DELETE CASCADE,
    token_hash  BYTEA       NOT NULL UNIQUE,        -- sha256(raw token)
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_refresh_tokens_user ON dbctl_refresh_tokens(user_id);
CREATE INDEX idx_refresh_tokens_expires ON dbctl_refresh_tokens(expires_at);
