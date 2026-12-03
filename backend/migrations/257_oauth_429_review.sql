CREATE TABLE oauth_429_config (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    config jsonb NOT NULL DEFAULT '{}',
    compact_fallback text NOT NULL DEFAULT '',
    valid_since timestamptz NOT NULL DEFAULT clock_timestamp()
);
INSERT INTO oauth_429_config DEFAULT VALUES;

CREATE TABLE oauth_429_account_epochs (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    epoch bigint NOT NULL DEFAULT 1,
    review_not_before timestamptz,
    valid_since timestamptz NOT NULL DEFAULT clock_timestamp()
);
INSERT INTO oauth_429_account_epochs(account_id) SELECT id FROM accounts;

-- One rolling sample window per physical account and resolved model. The
-- generation remains latched across idle periods until pressure actually falls.
CREATE TABLE oauth_429_windows (
    account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    model text NOT NULL CHECK (length(model) BETWEEN 1 AND 256),
    revision bigint NOT NULL,
    epoch bigint NOT NULL,
    generation bigint NOT NULL DEFAULT 0,
    armed boolean NOT NULL DEFAULT true,
    samples jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_array_length(samples) <= 200),
    PRIMARY KEY (account_id, model)
);
CREATE TABLE oauth_429_request_dedup (
    account_id bigint NOT NULL,
    model text NOT NULL,
    request_hash text NOT NULL CHECK (length(request_hash) = 64),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (account_id, model, request_hash),
    FOREIGN KEY (account_id, model) REFERENCES oauth_429_windows ON DELETE CASCADE
);
CREATE INDEX oauth_429_dedup_expiry ON oauth_429_request_dedup(account_id, model, expires_at);

-- Each trigger has its own audit record, retained even after account deletion.
-- due_at is the next time a worker must inspect a row, including lease expiry.
CREATE TABLE oauth_429_tasks (
    trigger_id uuid PRIMARY KEY,
    account_id bigint NOT NULL,
    model text NOT NULL,
    generation bigint NOT NULL,
    triggered_at timestamptz NOT NULL,
    due_at timestamptz,
    data jsonb NOT NULL,
    CHECK (data->>'state' IN ('pending','running','complete','cancelled')),
    UNIQUE (account_id,model,generation)
);
CREATE UNIQUE INDEX oauth_429_one_active ON oauth_429_tasks(account_id,model) WHERE due_at IS NOT NULL;
CREATE INDEX oauth_429_due ON oauth_429_tasks(due_at,trigger_id) WHERE due_at IS NOT NULL;
CREATE INDEX oauth_429_history ON oauth_429_tasks(triggered_at DESC,trigger_id DESC);

-- Invalidation may race a dispatched request. Record the unknown outcome and
-- release the lease, without ever allowing the same reservation to be replayed.
CREATE FUNCTION oauth_429_cancel(payload jsonb, reason text) RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    n integer;
BEGIN
    n := CASE WHEN jsonb_typeof(payload->'runs') = 'array' THEN jsonb_array_length(payload->'runs') ELSE 0 END;
    IF n > 0 AND payload->'runs'->(n-1)->>'verdict' = 'started' THEN
        payload := jsonb_set(payload, ARRAY['runs',(n-1)::text], (payload->'runs'->(n-1)) ||
            jsonb_build_object('verdict','unknown','finished_at',clock_timestamp()));
    END IF;
    RETURN (payload - 'lease' - 'lease_until') || jsonb_build_object('state','cancelled','reason',reason);
END $$;

CREATE FUNCTION oauth_429_bump_epoch(id bigint) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    UPDATE oauth_429_account_epochs SET epoch = epoch + 1,
        valid_since = GREATEST(clock_timestamp(),valid_since + interval '1 microsecond') WHERE account_id = id;
    UPDATE oauth_429_tasks SET due_at = NULL, data = oauth_429_cancel(data, 'account_changed')
        WHERE account_id = id AND due_at IS NOT NULL;
END $$;

CREATE FUNCTION oauth_429_account_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO oauth_429_account_epochs(account_id) VALUES(NEW.id);
    ELSIF TG_OP = 'DELETE' THEN
        PERFORM oauth_429_bump_epoch(OLD.id);
    ELSE
        PERFORM oauth_429_bump_epoch(NEW.id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER oauth_429_account_lifetime AFTER INSERT OR DELETE ON accounts
    FOR EACH ROW EXECUTE FUNCTION oauth_429_account_changed();
CREATE TRIGGER oauth_429_account_fence AFTER UPDATE ON accounts FOR EACH ROW WHEN (
    (OLD.platform,OLD.type,OLD.status,OLD.schedulable,OLD.deleted_at,OLD.parent_account_id,OLD.proxy_id,
     OLD.auto_pause_on_expired,OLD.expires_at,OLD.credentials,OLD.concurrency,
     OLD.extra->'openai_passthrough',OLD.extra->'openai_oauth_passthrough',OLD.extra->'openai_passthrough_model_filter',
     OLD.extra->'openai_compact_mode',OLD.extra->'openai_compact_supported')
    IS DISTINCT FROM
    (NEW.platform,NEW.type,NEW.status,NEW.schedulable,NEW.deleted_at,NEW.parent_account_id,NEW.proxy_id,
     NEW.auto_pause_on_expired,NEW.expires_at,NEW.credentials,NEW.concurrency,
     NEW.extra->'openai_passthrough',NEW.extra->'openai_oauth_passthrough',NEW.extra->'openai_passthrough_model_filter',
     NEW.extra->'openai_compact_mode',NEW.extra->'openai_compact_supported')
) EXECUTE FUNCTION oauth_429_account_changed();

CREATE FUNCTION oauth_429_binding_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN PERFORM oauth_429_bump_epoch(OLD.account_id); END IF;
    IF TG_OP = 'INSERT' OR (TG_OP = 'UPDATE' AND OLD.account_id <> NEW.account_id) THEN
        PERFORM oauth_429_bump_epoch(NEW.account_id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER oauth_429_group_fence AFTER INSERT OR UPDATE OR DELETE ON account_groups
    FOR EACH ROW EXECUTE FUNCTION oauth_429_binding_changed();

CREATE FUNCTION oauth_429_proxy_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    account bigint;
BEGIN
    FOR account IN SELECT id FROM accounts WHERE proxy_id = NEW.id ORDER BY id LOOP
        PERFORM oauth_429_bump_epoch(account);
    END LOOP;
    RETURN NULL;
END $$;
CREATE TRIGGER oauth_429_proxy_fence AFTER UPDATE ON proxies FOR EACH ROW WHEN (
    (OLD.protocol,OLD.host,OLD.port,OLD.username,OLD.password,OLD.status,OLD.deleted_at,OLD.expires_at,OLD.fallback_mode,OLD.backup_proxy_id)
    IS DISTINCT FROM
    (NEW.protocol,NEW.host,NEW.port,NEW.username,NEW.password,NEW.status,NEW.deleted_at,NEW.expires_at,NEW.fallback_mode,NEW.backup_proxy_id)
) EXECUTE FUNCTION oauth_429_proxy_changed();
