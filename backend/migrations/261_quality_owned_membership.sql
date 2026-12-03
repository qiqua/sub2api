-- NULL snapshots include all pre-migration overlay-only holds. Never infer a
-- removed binding or permission to resume scheduling from an old overlay.
ALTER TABLE account_quality_holds
    ADD COLUMN binding_priority integer,
    ADD COLUMN binding_created_at timestamptz,
    ADD COLUMN resume_schedulable boolean NOT NULL DEFAULT false,
    ADD CHECK ((binding_priority IS NULL) = (binding_created_at IS NULL)),
    ADD CHECK (binding_priority IS NULL OR kind='group'),
    ADD CHECK (NOT resume_schedulable OR kind='pause');

-- Bracket each statement with a transaction-local marker. On failure the
-- statement rolls back its settings too. Other subsystems' fences still fire.
CREATE FUNCTION quality_remove_binding(a bigint, g bigint)
RETURNS TABLE(priority integer, created_at timestamptz) LANGUAGE plpgsql AS $$
DECLARE previous text := current_setting('sub2api.quality_write',true);
BEGIN
    PERFORM set_config('sub2api.quality_write','binding',true);
    RETURN QUERY DELETE FROM account_groups b WHERE b.account_id=a AND b.group_id=g
        RETURNING b.priority,b.created_at;
    PERFORM set_config('sub2api.quality_write',coalesce(previous,''),true);
END $$;

CREATE FUNCTION quality_restore_binding(a bigint, g bigint, p integer, stamp timestamptz)
RETURNS SETOF integer LANGUAGE plpgsql AS $$
DECLARE previous text := current_setting('sub2api.quality_write',true);
BEGIN
    PERFORM set_config('sub2api.quality_write','binding',true);
    RETURN QUERY INSERT INTO account_groups(account_id,group_id,priority,created_at)
        SELECT a,live.id,p,stamp FROM (SELECT id FROM groups WHERE id=g AND deleted_at IS NULL FOR SHARE) live
        ON CONFLICT (account_id,group_id) DO NOTHING RETURNING priority;
    PERFORM set_config('sub2api.quality_write',coalesce(previous,''),true);
END $$;

CREATE FUNCTION quality_set_schedulable(a bigint, enabled boolean) RETURNS SETOF boolean
LANGUAGE plpgsql AS $$
DECLARE previous text := current_setting('sub2api.quality_write',true);
BEGIN
    PERFORM set_config('sub2api.quality_write','schedulable',true);
    RETURN QUERY UPDATE accounts SET schedulable=enabled,updated_at=clock_timestamp()
        WHERE id=a AND deleted_at IS NULL AND schedulable<>enabled RETURNING schedulable;
    PERFORM set_config('sub2api.quality_write',coalesce(previous,''),true);
END $$;

DROP TRIGGER trg_quality_membership_epoch ON account_groups;
CREATE TRIGGER trg_quality_membership_epoch AFTER INSERT OR UPDATE OR DELETE ON account_groups
    FOR EACH ROW WHEN (current_setting('sub2api.quality_write',true) IS DISTINCT FROM 'binding')
    EXECUTE FUNCTION quality_membership_epoch_guard();
DROP TRIGGER trg_quality_account_epoch ON accounts;
CREATE TRIGGER trg_quality_account_epoch BEFORE UPDATE OF platform,type,credentials,extra,status,schedulable,proxy_id,
    deleted_at,expires_at,auto_pause_on_expired,priority,rate_multiplier,concurrency ON accounts
    FOR EACH ROW WHEN (current_setting('sub2api.quality_write',true) IS DISTINCT FROM 'schedulable')
    EXECUTE FUNCTION quality_account_epoch_guard();

-- Reasserting an existing pause is an administrator's decision too. An
-- unrelated UPDATE that doesn't name schedulable does not take this fence.
CREATE FUNCTION quality_reassert_pause_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM account_quality_holds WHERE account_id=OLD.id AND kind='pause' AND resume_schedulable) THEN
        NEW.quality_config_epoch := OLD.quality_config_epoch+1;
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_quality_reassert_pause BEFORE UPDATE OF schedulable ON accounts
    FOR EACH ROW WHEN (NOT OLD.schedulable AND NOT NEW.schedulable)
    EXECUTE FUNCTION quality_reassert_pause_guard();
