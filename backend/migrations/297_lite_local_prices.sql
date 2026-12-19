-- Each observation is tied to its product URL. A manual refresh can happen
-- between scheduled observations, even when the quoted price hasn't changed.
CREATE TABLE IF NOT EXISTS procurement_prices (
    product text NOT NULL,
    url text NOT NULL,
    recorded_at timestamptz NOT NULL,
    page_offset integer NOT NULL,
    interval_minutes smallint NOT NULL,
    merchant text NOT NULL,
    price numeric,
    currency text NOT NULL,
    stock integer,
    available boolean NOT NULL,
    PRIMARY KEY (product, url, recorded_at)
);

CREATE INDEX IF NOT EXISTS procurement_prices_market
    ON procurement_prices (product, recorded_at DESC) WHERE page_offset = 0;

INSERT INTO settings (key,value,updated_at) VALUES ('procurement_interval_minutes','10',now())
ON CONFLICT (key) DO NOTHING;
