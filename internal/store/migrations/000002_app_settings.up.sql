CREATE TABLE app_settings (
    id                  SMALLINT    PRIMARY KEY DEFAULT 1,
    pmm_enabled         BOOLEAN     NOT NULL DEFAULT FALSE,
    pmm_address         TEXT        NOT NULL DEFAULT '',
    pmm_username        TEXT        NOT NULL DEFAULT '',
    pmm_password_enc    BYTEA,
    pmm_tls_skip_verify BOOLEAN     NOT NULL DEFAULT FALSE,
    pmm_analyzer_enabled BOOLEAN    NOT NULL DEFAULT FALSE,
    pmm_lookback_days   INTEGER     NOT NULL DEFAULT 7,
    analyzer_disabled   TEXT        NOT NULL DEFAULT '',
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT app_settings_singleton CHECK (id = 1)
);
