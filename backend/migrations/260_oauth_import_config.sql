-- One policy per OAuth platform. No account or billing data is backfilled.
CREATE TABLE IF NOT EXISTS oauth_import_configs (
    platform TEXT PRIMARY KEY,
    policy JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(policy) = 'object')
);
