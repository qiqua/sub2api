CREATE TABLE IF NOT EXISTS bps_exit_pools (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    mode TEXT NOT NULL,
    -- Retain deleted member IDs so the admin can see and replace missing exits.
    proxy_ids BIGINT[] NOT NULL,
    lease_seconds INTEGER NOT NULL,
    CHECK (array_ndims(proxy_ids) = 1 AND array_lower(proxy_ids, 1) = 1),
    CHECK (cardinality(proxy_ids) BETWEEN 1 AND 64),
    CHECK (array_position(proxy_ids, NULL) IS NULL AND 0 < ALL(proxy_ids)),
    CHECK ((mode = 'fixed' AND cardinality(proxy_ids) = 1 AND lease_seconds = 0)
        OR (mode = 'lease' AND lease_seconds BETWEEN 1 AND 86400)
        OR (mode = 'per_request' AND lease_seconds = 0))
);
