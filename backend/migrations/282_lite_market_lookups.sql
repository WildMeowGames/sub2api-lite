-- Short-lived checkpoints for read-only public catalogue requests. The
-- permanent history remains in lite_activity and lite_order_quotes.
CREATE TABLE lite_market_lookups (
    link text PRIMARY KEY,
    revision bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object')
);
CREATE INDEX lite_market_lookup_expiry ON lite_market_lookups(expires_at);
