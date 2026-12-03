-- The plan/account locks used for quality completion also serialize switch ownership.
CREATE TABLE IF NOT EXISTS quality_bps_policy_state (
    plan_id BIGINT PRIMARY KEY REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    rule_epoch BIGINT NOT NULL,
    account_epoch BIGINT NOT NULL,
    evidence_model TEXT NOT NULL,
    failures INTEGER NOT NULL DEFAULT 0 CHECK (failures BETWEEN 0 AND 100),
    passes INTEGER NOT NULL DEFAULT 0 CHECK (passes BETWEEN 0 AND 100),
    before_state JSONB NOT NULL DEFAULT '{}',
    after_state JSONB NOT NULL DEFAULT '{}',
    conflict_fields TEXT[] NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_quality_bps_owned_account
    ON quality_bps_policy_state (account_id) WHERE after_state <> '{}'::jsonb;
