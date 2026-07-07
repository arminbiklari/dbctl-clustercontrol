ALTER TABLE app_settings
    ADD COLUMN IF NOT EXISTS module_settings JSONB NOT NULL DEFAULT '{}'::jsonb;
