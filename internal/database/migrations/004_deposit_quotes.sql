ALTER TABLE deposit_addresses
    ADD COLUMN quoted_amount NUMERIC(36, 18),
    ADD COLUMN crypto_amount NUMERIC(36, 18);

ALTER TABLE deposit_addresses
    DROP CONSTRAINT deposit_addresses_user_id_asset_network_key;

CREATE UNIQUE INDEX idx_deposit_addresses_provider_ref
    ON deposit_addresses(provider_ref)
    WHERE provider_ref IS NOT NULL;

---- create above / drop below ----

DROP INDEX IF EXISTS idx_deposit_addresses_provider_ref;

ALTER TABLE deposit_addresses
    ADD CONSTRAINT deposit_addresses_user_id_asset_network_key
    UNIQUE (user_id, asset, network);

ALTER TABLE deposit_addresses
    DROP COLUMN crypto_amount,
    DROP COLUMN quoted_amount;
