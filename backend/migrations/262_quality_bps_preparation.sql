-- A rule can request independent consent without owning any routing field.
ALTER TABLE quality_bps_policy_state
    ADD COLUMN authorization_requested boolean NOT NULL DEFAULT false;
