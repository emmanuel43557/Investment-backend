-- sessions: one row per device/login
CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id    UUID NOT NULL,                        -- refresh token family; rotate on use, revoke on reuse
    refresh_hash VARCHAR(64) NOT NULL UNIQUE,          -- SHA-256 of the opaque refresh token
    ip           INET,
    user_agent   TEXT,
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sessions_user ON sessions(user_id) WHERE revoked_at IS NULL;

-- plans: investment products
CREATE TABLE plans (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name             VARCHAR(100) NOT NULL,
    rate_pct         NUMERIC(18, 10) NOT NULL CHECK (rate_pct >= 0),  -- percent per minute
    duration_minutes INT NOT NULL CHECK (duration_minutes > 0),
    min_amount       NUMERIC(36, 18) NOT NULL CHECK (min_amount > 0),
    max_amount       NUMERIC(36, 18) NOT NULL CHECK (max_amount >= min_amount),
    active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- add plan_id to investments
ALTER TABLE investments
    ADD COLUMN plan_id UUID REFERENCES plans(id),
    ADD COLUMN accrued_through TIMESTAMPTZ NOT NULL DEFAULT date_trunc('minute', NOW());

ALTER TABLE investments DROP COLUMN IF EXISTS last_synced_at;

-- deposit_addresses: one address per user per asset/network
CREATE TABLE deposit_addresses (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    asset          VARCHAR(20) NOT NULL,   -- e.g. 'BTC', 'USDT'
    network        VARCHAR(20) NOT NULL,   -- e.g. 'bitcoin', 'tron'
    address        VARCHAR(100) NOT NULL,
    provider_ref   VARCHAR(200),           -- BTCPay invoice/address ID
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, asset, network)
);

-- deposits: one row per confirmed on-chain payment
CREATE TABLE deposits (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id),
    deposit_address_id UUID REFERENCES deposit_addresses(id),
    provider_event_id VARCHAR(200) NOT NULL UNIQUE,  -- idempotency: provider's payment ID
    asset             VARCHAR(20) NOT NULL,
    network           VARCHAR(20) NOT NULL,
    amount            NUMERIC(36, 18) NOT NULL CHECK (amount > 0),
    tx_hash           VARCHAR(100),
    status            VARCHAR(20) NOT NULL DEFAULT 'pending'
                          CHECK (status IN ('pending','confirmed','credited','failed')),
    credited_at       TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_deposits_user ON deposits(user_id);

-- notifications: in-app activity feed
CREATE TABLE notifications (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type       VARCHAR(50) NOT NULL,
    payload    JSONB NOT NULL DEFAULT '{}',
    read_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_notifications_user ON notifications(user_id, created_at DESC);

-- idempotency_keys: prevent double-submit on investments
CREATE TABLE idempotency_keys (
    key          VARCHAR(100) NOT NULL,
    user_id      UUID NOT NULL REFERENCES users(id),
    request_hash VARCHAR(64) NOT NULL,
    response     JSONB,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (key, user_id)
);

---- create above / drop below ----

DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS deposits;
DROP TABLE IF EXISTS deposit_addresses;
ALTER TABLE investments DROP COLUMN IF EXISTS accrued_through;
ALTER TABLE investments DROP COLUMN IF EXISTS plan_id;
ALTER TABLE investments ADD COLUMN IF NOT EXISTS last_synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
DROP TABLE IF EXISTS plans;
DROP TABLE IF EXISTS sessions;
