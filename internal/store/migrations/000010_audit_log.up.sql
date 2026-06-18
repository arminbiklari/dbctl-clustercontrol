CREATE TABLE audit_log (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    timestamp   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    username    VARCHAR(255) NOT NULL DEFAULT '',
    ip_address  VARCHAR(45)  NOT NULL DEFAULT '',
    http_method VARCHAR(10)  NOT NULL DEFAULT '',
    api_path    VARCHAR(500) NOT NULL DEFAULT '',
    action      VARCHAR(100) NOT NULL DEFAULT '',
    cluster     VARCHAR(255) NOT NULL DEFAULT '',
    node        VARCHAR(255) NOT NULL DEFAULT '',
    details     JSONB,
    result      VARCHAR(20)  NOT NULL DEFAULT 'pending',
    error       TEXT         NOT NULL DEFAULT '',
    status_code INTEGER      NOT NULL DEFAULT 0,
    duration_ms INTEGER      NOT NULL DEFAULT 0,
    request_id  VARCHAR(36)  NOT NULL DEFAULT ''
);

CREATE INDEX idx_audit_log_timestamp ON audit_log (timestamp DESC);
CREATE INDEX idx_audit_log_username  ON audit_log (username);
CREATE INDEX idx_audit_log_cluster   ON audit_log (cluster);
CREATE INDEX idx_audit_log_action    ON audit_log (action);
CREATE INDEX idx_audit_log_result    ON audit_log (result);
