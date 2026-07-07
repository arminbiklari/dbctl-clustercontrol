-- name: GetAppSettings :one
SELECT pmm_enabled, pmm_address, pmm_username, pmm_password_enc,
       pmm_tls_skip_verify, pmm_analyzer_enabled, pmm_lookback_days,
       analyzer_disabled, module_settings
FROM app_settings
WHERE id = 1;

-- name: UpsertAppSettings :exec
INSERT INTO app_settings
    (id, pmm_enabled, pmm_address, pmm_username, pmm_password_enc,
     pmm_tls_skip_verify, pmm_analyzer_enabled, pmm_lookback_days,
     analyzer_disabled, module_settings, updated_at)
VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
ON CONFLICT (id) DO UPDATE
    SET pmm_enabled          = EXCLUDED.pmm_enabled,
        pmm_address          = EXCLUDED.pmm_address,
        pmm_username         = EXCLUDED.pmm_username,
        pmm_password_enc     = COALESCE(EXCLUDED.pmm_password_enc, app_settings.pmm_password_enc),
        pmm_tls_skip_verify  = EXCLUDED.pmm_tls_skip_verify,
        pmm_analyzer_enabled = EXCLUDED.pmm_analyzer_enabled,
        pmm_lookback_days    = EXCLUDED.pmm_lookback_days,
        analyzer_disabled    = EXCLUDED.analyzer_disabled,
        module_settings      = EXCLUDED.module_settings,
        updated_at           = NOW();
