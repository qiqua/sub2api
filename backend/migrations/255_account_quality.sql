ALTER TABLE accounts ADD COLUMN IF NOT EXISTS quality_config_epoch BIGINT NOT NULL DEFAULT 1;
ALTER TABLE scheduled_test_plans
    ADD COLUMN IF NOT EXISTS quality_config JSONB,
    ADD COLUMN IF NOT EXISTS quality_epoch BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS quality_failures INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS quality_passes INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS quality_evidence_model TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS quality_evidence_account_epoch BIGINT NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS account_quality_runs (
    id BIGSERIAL PRIMARY KEY,
    plan_id BIGINT NOT NULL REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    plan_epoch BIGINT NOT NULL,
    account_epoch BIGINT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('scheduled','manual')),
    scheduled_for TIMESTAMPTZ,
    scheduler_version TIMESTAMPTZ,
    lease_until TIMESTAMPTZ NOT NULL,
    requested_model TEXT NOT NULL,
    resolved_model TEXT NOT NULL DEFAULT '',
    path TEXT NOT NULL DEFAULT '',
    quiz_version TEXT NOT NULL,
    verdict TEXT NOT NULL DEFAULT 'running' CHECK (verdict IN ('running','pass','fail','unknown','auth_error','rate_limited')),
    terminal_reason TEXT NOT NULL DEFAULT '',
    questions JSONB NOT NULL DEFAULT '[]',
    started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_quality_active_round ON account_quality_runs(plan_id) WHERE finished_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_quality_scheduled_round ON account_quality_runs(plan_id,plan_epoch,scheduled_for) WHERE source='scheduled';
CREATE INDEX IF NOT EXISTS idx_quality_history ON account_quality_runs(plan_id,id DESC);

-- Traffic counters and calls that simply touch updated_at are not administrator edits.
CREATE OR REPLACE FUNCTION quality_account_epoch_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    ignored_extra text[] := ARRAY['openai_excel_bps','openai_excel_bps_all_models','openai_excel_bps_models',
        'codex_usage_updated_at','codex_primary_over_secondary_percent',
        'codex_5h_reset_after_seconds','codex_5h_reset_at','codex_5h_used_percent','codex_5h_window_minutes',
        'codex_7d_reset_after_seconds','codex_7d_reset_at','codex_7d_used_percent','codex_7d_window_minutes',
        'codex_primary_reset_after_seconds','codex_primary_reset_at','codex_primary_used_percent','codex_primary_window_minutes',
        'codex_secondary_reset_after_seconds','codex_secondary_reset_at','codex_secondary_used_percent','codex_secondary_window_minutes',
        'quota_used','quota_daily_used','quota_daily_start','quota_weekly_used','quota_weekly_start','model_rate_limits'];
BEGIN
    IF (OLD.platform,OLD.type,OLD.credentials,OLD.extra-ignored_extra,OLD.status,OLD.schedulable,OLD.proxy_id,
        OLD.deleted_at,OLD.expires_at,OLD.auto_pause_on_expired,OLD.priority,OLD.rate_multiplier,OLD.concurrency)
       IS DISTINCT FROM
       (NEW.platform,NEW.type,NEW.credentials,NEW.extra-ignored_extra,NEW.status,NEW.schedulable,NEW.proxy_id,
        NEW.deleted_at,NEW.expires_at,NEW.auto_pause_on_expired,NEW.priority,NEW.rate_multiplier,NEW.concurrency) THEN
        NEW.quality_config_epoch := OLD.quality_config_epoch+1;
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS trg_quality_account_epoch ON accounts;
CREATE TRIGGER trg_quality_account_epoch BEFORE UPDATE OF platform,type,credentials,extra,status,schedulable,proxy_id,
    deleted_at,expires_at,auto_pause_on_expired,priority,rate_multiplier,concurrency ON accounts
    FOR EACH ROW EXECUTE FUNCTION quality_account_epoch_guard();

CREATE OR REPLACE FUNCTION quality_membership_epoch_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' THEN
        UPDATE accounts SET quality_config_epoch=quality_config_epoch+1 WHERE id=NEW.account_id;
    ELSIF TG_OP='DELETE' THEN
        UPDATE accounts SET quality_config_epoch=quality_config_epoch+1 WHERE id=OLD.account_id;
    ELSIF OLD IS DISTINCT FROM NEW THEN
        UPDATE accounts SET quality_config_epoch=quality_config_epoch+1 WHERE id IN (OLD.account_id,NEW.account_id);
    END IF;
    RETURN NULL;
END $$;
DROP TRIGGER IF EXISTS trg_quality_membership_epoch ON account_groups;
CREATE TRIGGER trg_quality_membership_epoch AFTER INSERT OR UPDATE OR DELETE ON account_groups
    FOR EACH ROW EXECUTE FUNCTION quality_membership_epoch_guard();

CREATE OR REPLACE FUNCTION quality_rule_epoch_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (OLD.account_id,OLD.model_id,OLD.quality_config,OLD.enabled,OLD.cron_expression,OLD.max_results)
       IS DISTINCT FROM (NEW.account_id,NEW.model_id,NEW.quality_config,NEW.enabled,NEW.cron_expression,NEW.max_results)
       OR OLD.quality_epoch IS DISTINCT FROM NEW.quality_epoch THEN
        NEW.quality_epoch := OLD.quality_epoch+1;
        NEW.quality_failures := 0;
        NEW.quality_passes := 0;
        NEW.quality_evidence_account_epoch := 0;
        NEW.quality_evidence_model := '';
        UPDATE account_quality_runs SET finished_at=clock_timestamp(),verdict='unknown',terminal_reason='configuration_changed'
            WHERE plan_id=OLD.id AND finished_at IS NULL;
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS trg_quality_plan_epoch ON scheduled_test_plans;
CREATE TRIGGER trg_quality_plan_epoch BEFORE UPDATE OF account_id,model_id,quality_config,enabled,cron_expression,max_results,quality_epoch
    ON scheduled_test_plans FOR EACH ROW EXECUTE FUNCTION quality_rule_epoch_guard();

CREATE TABLE IF NOT EXISTS account_quality_holds (
    account_id BIGINT NOT NULL REFERENCES accounts(id),
    plan_id BIGINT NOT NULL REFERENCES scheduled_test_plans(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL,
    target TEXT NOT NULL,
    plan_epoch BIGINT NOT NULL,
    account_epoch BIGINT NOT NULL,
    run_id BIGINT NOT NULL,
    model TEXT NOT NULL CHECK (model <> ''),
    path TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, plan_id, kind, target),
    CHECK ((kind='model' AND model=target) OR (kind='group' AND target ~ '^[1-9][0-9]*$') OR (kind='pause' AND target='*'))
);
CREATE INDEX IF NOT EXISTS idx_account_quality_holds_target ON account_quality_holds(account_id,kind,target);
CREATE INDEX IF NOT EXISTS idx_account_quality_holds_plan ON account_quality_holds(plan_id);

-- Audit identifiers survive deletion of accounts and retention pruning of individual runs.
CREATE TABLE IF NOT EXISTS account_action_audit (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    owner_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    run_id BIGINT NOT NULL,
    actor_id BIGINT NOT NULL,
    kind TEXT NOT NULL,
    target TEXT NOT NULL,
    operation TEXT NOT NULL,
    reason TEXT NOT NULL,
    rule_epoch BIGINT NOT NULL,
    account_epoch BIGINT NOT NULL,
    before_state JSONB NOT NULL,
    after_state JSONB NOT NULL,
    details JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_account_action_audit_owner ON account_action_audit(source,owner_id,id DESC);
CREATE INDEX IF NOT EXISTS idx_account_action_audit_account ON account_action_audit(account_id,id DESC);
