-- Old permission denials have no recorded wire model. They cannot authorize a paid probe.
-- A previous opt-in covered a read-only catalogue request. Require fresh consent for generation.
UPDATE accounts SET extra=jsonb_set(extra,'{openai_excel_bps_recovery_probe}','false'), updated_at=clock_timestamp()
WHERE extra @> '{"openai_excel_bps_recovery_probe":true}';
UPDATE settings SET value=jsonb_set(value::jsonb,'{recovery_probe}','false')::text, updated_at=clock_timestamp()
WHERE key='excel_bps_policy' AND (CASE WHEN key='excel_bps_policy' THEN value::jsonb END) @> '{"recovery_probe":true}';

ALTER TABLE excel_bps_grants ADD COLUMN denied_model text, ADD COLUMN probe_started boolean NOT NULL DEFAULT false;
ALTER TABLE excel_bps_events DROP CONSTRAINT excel_bps_events_event_check;
ALTER TABLE excel_bps_events ADD CHECK (event IN ('preparing','authorized','refreshed','rejected','revoked',
    'disabled_403','moved_403','probe_claimed','recovered'));

-- Missing or malformed is distinct from an explicit zero (leave all groups).
CREATE FUNCTION excel_bps_explicit_target(value jsonb) RETURNS bigint LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT CASE WHEN jsonb_typeof(value)='number' AND value::text ~ '^[0-9]{1,19}$'
                THEN CASE WHEN value::numeric <= 9223372036854775807 THEN value::bigint END END
$$;

CREATE FUNCTION excel_bps_probe_interval(data jsonb) RETURNS interval LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT make_interval(mins => CASE WHEN minutes BETWEEN 1 AND 10080 THEN minutes::integer ELSE 60 END)
    FROM (SELECT excel_bps_explicit_target(data->'openai_excel_bps_403_recovery_interval_minutes') AS minutes) opt
$$;

-- Extend the dispatch fence to the separate 403 destination, credential replacements,
-- and edits to native model routing. Epochs also distinguish edit-and-revert.
CREATE TRIGGER excel_bps_credential_epoch BEFORE UPDATE OF credentials,extra ON accounts FOR EACH ROW
    WHEN (OLD.credentials IS DISTINCT FROM NEW.credentials OR
          (OLD.extra->'openai_passthrough',OLD.extra->'openai_oauth_passthrough',OLD.extra->'openai_passthrough_model_filter')
           IS DISTINCT FROM
          (NEW.extra->'openai_passthrough',NEW.extra->'openai_oauth_passthrough',NEW.extra->'openai_passthrough_model_filter'))
    EXECUTE FUNCTION excel_bps_stamp_epoch();
CREATE TRIGGER excel_bps_hold_epoch AFTER INSERT OR UPDATE OR DELETE ON account_quality_holds
    FOR EACH ROW EXECUTE FUNCTION excel_bps_membership_epoch();

CREATE OR REPLACE VIEW excel_bps_grant_context AS
SELECT g.account_id,g.workspace_id,g.user_id,g.version,g.state,g.ciphertext,g.expires_at,g.disable_fence,g.next_probe_at,g.claim_until,
       a.credentials->>'chatgpt_account_id' AS current_workspace, a.credentials->>'chatgpt_user_id' AS current_user_id,
       (a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL
        AND a.status='active' AND a.schedulable AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>clock_timestamp())
        AND lower(trim(coalesce(a.credentials->>'plan_type',''))) <> 'free'
        AND lower(trim(coalesce(a.credentials->>'auth_mode',''))) NOT IN ('agentidentity','personalaccesstoken','personal_access_token')
        AND lower(trim(coalesce(a.credentials->>'openai_auth_mode',''))) NOT IN ('agentidentity','personalaccesstoken','personal_access_token')) AS active,
       a.extra @> '{"openai_excel_bps":true}' AS bps_enabled,
       a.extra @> '{"openai_excel_bps":false}' AS bps_disabled,
       a.extra @> '{"openai_excel_bps_auto_disable_403":true}' AS auto_disable,
       a.extra @> '{"openai_excel_bps_recovery_probe":true}' AS recovery_probe,
       excel_bps_target(a.extra) AS account_target,
       s.value::jsonb AS policy,
       concat(a.excel_config_epoch, ':', coalesce(s.excel_config_epoch,-1), ':', coalesce(dest.excel_config_epoch,-1), ':',
              membership.epochs, ':', coalesce(move_dest.excel_config_epoch,-1)) AS fence,
       g.denied_model, g.probe_started,
       a.extra @> '{"openai_excel_bps_auto_move_on_403":true}' AS auto_move,
       excel_bps_explicit_target(a.extra->'openai_excel_bps_403_target_group_id') AS move_target,
       excel_bps_probe_interval(a.extra) AS probe_interval
FROM excel_bps_grants g
JOIN accounts a ON a.id=g.account_id
LEFT JOIN settings s ON s.key='excel_bps_policy'
LEFT JOIN groups dest ON dest.id=excel_bps_target(a.extra)
LEFT JOIN groups move_dest ON move_dest.id=excel_bps_explicit_target(a.extra->'openai_excel_bps_403_target_group_id')
LEFT JOIN LATERAL (
    SELECT string_agg(concat(g.id,'/',g.excel_config_epoch), ',' ORDER BY g.id) AS epochs
    FROM account_groups ag JOIN groups g ON g.id=ag.group_id WHERE ag.account_id=a.id
) membership ON true;
