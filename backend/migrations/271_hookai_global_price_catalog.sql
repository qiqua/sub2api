-- 271_hookai_global_price_catalog.sql
-- 单行乐观锁版本（revision）串行化手工改价、外部源核对与多节点价卡热更新。
CREATE TABLE IF NOT EXISTS global_price_catalog (
    id smallint PRIMARY KEY CHECK (id = 1),
    revision bigint NOT NULL DEFAULT 0,
    source_url text NOT NULL DEFAULT '',
    check_minutes integer NOT NULL DEFAULT 0,
    active jsonb,
    manual jsonb NOT NULL DEFAULT '{}',
    pending jsonb,
    review_sources jsonb,
    active_hash text NOT NULL DEFAULT '',
    pending_hash text NOT NULL DEFAULT '',
    checked_at timestamptz,
    applied_at timestamptz,
    check_result text NOT NULL DEFAULT ''
);

INSERT INTO global_price_catalog (id) VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS global_price_catalog_audit (
    revision bigint PRIMARY KEY,
    actor_id bigint NOT NULL,
    action text NOT NULL,
    changes jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
