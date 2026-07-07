CREATE TABLE IF NOT EXISTS alert_contact_points (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT        NOT NULL UNIQUE,
    kind        TEXT        NOT NULL CHECK (kind IN ('email', 'webhook', 'mattermost')),
    config      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    secret_enc  BYTEA,
    enabled     BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS alert_rules (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_name      TEXT        NOT NULL,
    name              TEXT        NOT NULL,
    rule_type         TEXT        NOT NULL CHECK (rule_type IN ('metric_threshold', 'incident_threshold', 'query_advisor', 'report_delivery')),
    source            TEXT        NOT NULL DEFAULT '',
    metric_key        TEXT        NOT NULL DEFAULT '',
    operator          TEXT        NOT NULL DEFAULT '>',
    threshold         DOUBLE PRECISION,
    duration_seconds  INTEGER     NOT NULL DEFAULT 0,
    severity          TEXT        NOT NULL DEFAULT 'warning' CHECK (severity IN ('critical', 'warning', 'info')),
    window_seconds    INTEGER     NOT NULL DEFAULT 300,
    labels            JSONB       NOT NULL DEFAULT '{}'::jsonb,
    contact_point_ids UUID[]      NOT NULL DEFAULT ARRAY[]::UUID[],
    enabled           BOOLEAN     NOT NULL DEFAULT TRUE,
    beta              BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (cluster_name, name)
);

CREATE TABLE IF NOT EXISTS alert_events (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id        UUID        NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    cluster_name   TEXT        NOT NULL,
    dedupe_key     TEXT        NOT NULL,
    status         TEXT        NOT NULL CHECK (status IN ('firing', 'resolved')),
    severity       TEXT        NOT NULL,
    current_value  DOUBLE PRECISION,
    threshold      DOUBLE PRECISION,
    message        TEXT        NOT NULL DEFAULT '',
    first_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at    TIMESTAMPTZ,
    payload        JSONB       NOT NULL DEFAULT '{}'::jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_alert_event_open
    ON alert_events(rule_id, dedupe_key)
    WHERE resolved_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_alert_events_cluster_time
    ON alert_events(cluster_name, last_seen_at DESC);

CREATE TABLE IF NOT EXISTS alert_notifications (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id         UUID        REFERENCES alert_events(id) ON DELETE SET NULL,
    rule_id          UUID        REFERENCES alert_rules(id) ON DELETE SET NULL,
    contact_point_id UUID        REFERENCES alert_contact_points(id) ON DELETE SET NULL,
    status           TEXT        NOT NULL CHECK (status IN ('pending', 'sent', 'failed')),
    attempts         INTEGER     NOT NULL DEFAULT 0,
    last_error       TEXT        NOT NULL DEFAULT '',
    response         TEXT        NOT NULL DEFAULT '',
    sent_at          TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_alert_notifications_rule_time
    ON alert_notifications(rule_id, created_at DESC);
