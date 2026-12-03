CREATE TABLE excel_bps_grants (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    state TEXT NOT NULL CHECK (state IN ('ready','forbidden','rejected','revoked')),
    ciphertext TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    disable_fence TEXT,
    next_probe_at TIMESTAMPTZ,
    claim_until TIMESTAMPTZ,
    CHECK (state NOT IN ('ready','forbidden') OR
           (ciphertext <> '' AND expires_at IS NOT NULL AND workspace_id <> '' AND user_id <> '')),
    CHECK (state NOT IN ('revoked','rejected') OR ciphertext = '')
);
CREATE INDEX idx_excel_bps_due ON excel_bps_grants(next_probe_at,account_id) WHERE state='forbidden';

CREATE TABLE excel_bps_pending (
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    actor_id BIGINT NOT NULL CHECK (actor_id > 0),
    digest TEXT NOT NULL CHECK (digest <> ''),
    ciphertext TEXT NOT NULL CHECK (ciphertext <> ''),
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY(account_id,actor_id)
);
CREATE TABLE excel_bps_events (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    event TEXT NOT NULL CHECK (event IN ('preparing','authorized','refreshed','rejected','revoked','disabled_403','probe_claimed','recovered')),
    at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_excel_bps_events_account ON excel_bps_events(account_id,id DESC);

-- A monotonic generation catches edit-and-revert, even on delete/recreate. Never put credentials in a fence.
CREATE SEQUENCE excel_bps_generation_seq;
ALTER TABLE accounts ADD COLUMN excel_config_epoch BIGINT NOT NULL DEFAULT 0;
ALTER TABLE groups ADD COLUMN excel_config_epoch BIGINT NOT NULL DEFAULT 0;
ALTER TABLE settings ADD COLUMN excel_config_epoch BIGINT NOT NULL DEFAULT 0;
CREATE FUNCTION excel_bps_stamp_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.excel_config_epoch := nextval('excel_bps_generation_seq');
    RETURN NEW;
END $$;
CREATE TRIGGER excel_bps_policy_epoch BEFORE INSERT OR UPDATE ON settings FOR EACH ROW
    WHEN (NEW.key='excel_bps_policy') EXECUTE FUNCTION excel_bps_stamp_epoch();
CREATE TRIGGER excel_bps_group_epoch BEFORE INSERT OR UPDATE ON groups FOR EACH ROW
    EXECUTE FUNCTION excel_bps_stamp_epoch();
INSERT INTO settings(key,value) VALUES ('excel_bps_policy','{}') ON CONFLICT (key) DO NOTHING;

CREATE FUNCTION excel_bps_options(data JSONB) RETURNS JSONB LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT jsonb_object_agg(key,value) FROM jsonb_each(data)
    WHERE starts_with(key,'openai_excel_bps') OR key='privacy_mode'
$$;
CREATE FUNCTION excel_bps_account_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (OLD.platform, OLD.type, OLD.parent_account_id, OLD.proxy_id, OLD.status, OLD.schedulable,
        OLD.expires_at, OLD.auto_pause_on_expired, OLD.deleted_at, OLD.credentials->'chatgpt_account_id',
        OLD.credentials->'chatgpt_user_id', OLD.credentials->'auth_mode', OLD.credentials->'openai_auth_mode',
        OLD.credentials->'plan_type', OLD.credentials->'model_mapping') IS DISTINCT FROM
       (NEW.platform, NEW.type, NEW.parent_account_id, NEW.proxy_id, NEW.status, NEW.schedulable,
        NEW.expires_at, NEW.auto_pause_on_expired, NEW.deleted_at, NEW.credentials->'chatgpt_account_id',
        NEW.credentials->'chatgpt_user_id', NEW.credentials->'auth_mode', NEW.credentials->'openai_auth_mode',
        NEW.credentials->'plan_type', NEW.credentials->'model_mapping')
       OR (OLD.extra IS DISTINCT FROM NEW.extra AND excel_bps_options(OLD.extra) IS DISTINCT FROM excel_bps_options(NEW.extra)) THEN
        NEW.excel_config_epoch := nextval('excel_bps_generation_seq');
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER excel_bps_account_epoch BEFORE UPDATE OF platform,type,parent_account_id,proxy_id,status,schedulable,
    expires_at,auto_pause_on_expired,deleted_at,credentials,extra ON accounts FOR EACH ROW EXECUTE FUNCTION excel_bps_account_epoch();

CREATE FUNCTION excel_bps_membership_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' THEN
        UPDATE accounts SET excel_config_epoch=nextval('excel_bps_generation_seq') WHERE id=NEW.account_id;
    ELSIF TG_OP='DELETE' THEN
        UPDATE accounts SET excel_config_epoch=nextval('excel_bps_generation_seq') WHERE id=OLD.account_id;
    ELSIF OLD IS DISTINCT FROM NEW THEN
        UPDATE accounts SET excel_config_epoch=nextval('excel_bps_generation_seq') WHERE id IN (OLD.account_id,NEW.account_id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER excel_bps_membership_epoch AFTER INSERT OR UPDATE OR DELETE ON account_groups
    FOR EACH ROW EXECUTE FUNCTION excel_bps_membership_epoch();

-- Legacy or malformed group options never resolve to a destination.
CREATE FUNCTION excel_bps_target(data JSONB) RETURNS BIGINT LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE WHEN data->'openai_excel_bps_recovery_group_id' IS NULL THEN 0
                WHEN jsonb_typeof(data->'openai_excel_bps_recovery_group_id')='number'
                 AND data->>'openai_excel_bps_recovery_group_id' ~ '^[0-9]{1,19}$' THEN
                    CASE WHEN (data->>'openai_excel_bps_recovery_group_id')::numeric <= 9223372036854775807
                         THEN (data->>'openai_excel_bps_recovery_group_id')::bigint ELSE -1 END
                ELSE -1 END
$$;
CREATE VIEW excel_bps_grant_context AS
SELECT grant_row.*, a.credentials->>'chatgpt_account_id' AS current_workspace, a.credentials->>'chatgpt_user_id' AS current_user_id,
       (a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL
        AND a.status='active' AND a.schedulable AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>now())
        AND lower(trim(coalesce(a.credentials->>'plan_type',''))) <> 'free'
        AND lower(trim(coalesce(a.credentials->>'auth_mode',''))) NOT IN ('agentidentity','personalaccesstoken','personal_access_token')
        AND lower(trim(coalesce(a.credentials->>'openai_auth_mode',''))) NOT IN ('personalaccesstoken','personal_access_token')) AS active,
       a.extra @> '{"openai_excel_bps":true}' AS bps_enabled,
       a.extra @> '{"openai_excel_bps":false}' AS bps_disabled,
       a.extra @> '{"openai_excel_bps_auto_disable_403":true}' AS auto_disable,
       a.extra @> '{"openai_excel_bps_recovery_probe":true}' AS recovery_probe,
       excel_bps_target(a.extra) AS account_target,
       s.value::jsonb AS policy,
       concat(a.excel_config_epoch, ':', coalesce(s.excel_config_epoch,-1), ':', coalesce(dest.excel_config_epoch,-1), ':', membership.epochs) AS fence
FROM excel_bps_grants grant_row
JOIN accounts a ON a.id=grant_row.account_id
LEFT JOIN settings s ON s.key='excel_bps_policy'
LEFT JOIN groups dest ON dest.id=excel_bps_target(a.extra)
LEFT JOIN LATERAL (
    SELECT string_agg(concat(g.id,'/',g.excel_config_epoch), ',' ORDER BY g.id) AS epochs
    FROM account_groups ag JOIN groups g ON g.id=ag.group_id WHERE ag.account_id=a.id
) membership ON true;
