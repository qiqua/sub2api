-- Legacy accounts can have non-object extra. Only top-level object keys configure Excel.
CREATE OR REPLACE FUNCTION excel_bps_options(data JSONB) RETURNS JSONB LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT jsonb_object_agg(key, value)
    FROM jsonb_each(CASE WHEN jsonb_typeof(data) = 'object' THEN data ELSE '{}'::jsonb END)
    WHERE starts_with(key, 'openai_excel_bps') OR key = 'privacy_mode'
$$;

CREATE OR REPLACE FUNCTION quality_account_epoch_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    ignored_extra CONSTANT text[] := ARRAY['openai_excel_bps','openai_excel_bps_all_models','openai_excel_bps_models',
        'codex_usage_updated_at','codex_primary_over_secondary_percent',
        'codex_5h_reset_after_seconds','codex_5h_reset_at','codex_5h_used_percent','codex_5h_window_minutes',
        'codex_7d_reset_after_seconds','codex_7d_reset_at','codex_7d_used_percent','codex_7d_window_minutes',
        'codex_primary_reset_after_seconds','codex_primary_reset_at','codex_primary_used_percent','codex_primary_window_minutes',
        'codex_secondary_reset_after_seconds','codex_secondary_reset_at','codex_secondary_used_percent','codex_secondary_window_minutes',
        'quota_used','quota_daily_used','quota_daily_start','quota_weekly_used','quota_weekly_start','model_rate_limits'];
BEGIN
    IF (OLD.platform, OLD.type, OLD.credentials, OLD.status, OLD.schedulable, OLD.proxy_id,
        OLD.deleted_at, OLD.expires_at, OLD.auto_pause_on_expired, OLD.priority, OLD.rate_multiplier, OLD.concurrency)
       IS DISTINCT FROM
       (NEW.platform, NEW.type, NEW.credentials, NEW.status, NEW.schedulable, NEW.proxy_id,
        NEW.deleted_at, NEW.expires_at, NEW.auto_pause_on_expired, NEW.priority, NEW.rate_multiplier, NEW.concurrency)
       OR (OLD.extra IS DISTINCT FROM NEW.extra AND
           CASE WHEN jsonb_typeof(OLD.extra) = 'object' AND jsonb_typeof(NEW.extra) = 'object'
                THEN (OLD.extra - ignored_extra) IS DISTINCT FROM (NEW.extra - ignored_extra)
                ELSE true END) THEN
        NEW.quality_config_epoch := OLD.quality_config_epoch + 1;
    END IF;
    RETURN NEW;
END $$;
