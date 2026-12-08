-- sessions: one row per device/login
CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id    UUID NOT NULL,
    refresh_hash VARCHAR(64) NOT NULL UNIQUE,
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

-- user state used by account freeze and admin controls
ALTER TABLE users
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'frozen'));

-- Investment accrual state is added by 002_accrued_through.sql.
-- Only add the plan relationship here.
ALTER TABLE investments
    ADD COLUMN plan_id UUID REFERENCES plans(id);

-- Double-entry ledger. The service verifies balanced postings within each transaction.
CREATE TABLE accounts (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID REFERENCES users(id) ON DELETE CASCADE,
    account_type VARCHAR(30) NOT NULL,
    asset        VARCHAR(20) NOT NULL,
    balance      NUMERIC(36, 18) NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, account_type, asset)
);
CREATE UNIQUE INDEX idx_accounts_system
    ON accounts(account_type, asset) WHERE user_id IS NULL;

CREATE TABLE ledger_entries (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tx_id      UUID NOT NULL,
    account_id UUID NOT NULL REFERENCES accounts(id),
    amount     NUMERIC(36, 18) NOT NULL CHECK (amount <> 0),
    idem_key   VARCHAR(100),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tx_id, account_id),
    UNIQUE (idem_key, account_id)
);
CREATE INDEX idx_ledger_entries_tx ON ledger_entries(tx_id);
CREATE INDEX idx_ledger_entries_account_created
    ON ledger_entries(account_id, created_at DESC);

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

-- Provider events are persisted before asynchronous processing and deduplicated.
CREATE TABLE webhook_events (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_event_id VARCHAR(200) NOT NULL UNIQUE,
    event_type        VARCHAR(100) NOT NULL,
    raw_body          JSONB NOT NULL,
    received_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at      TIMESTAMPTZ,
    processing_error  TEXT
);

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

-- Transactional outbox for notifications and external side effects.
CREATE TABLE outbox (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic        VARCHAR(100) NOT NULL,
    payload      JSONB NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    attempts     INT NOT NULL DEFAULT 0
);
CREATE INDEX idx_outbox_pending ON outbox(created_at) WHERE processed_at IS NULL;

---- create above / drop below ----

DROP TABLE IF EXISTS outbox;
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS deposits;
DROP TABLE IF EXISTS deposit_addresses;
DROP TABLE IF EXISTS webhook_events;
DROP TABLE IF EXISTS ledger_entries;
DROP TABLE IF EXISTS accounts;
ALTER TABLE investments DROP COLUMN IF EXISTS plan_id;
ALTER TABLE users DROP COLUMN IF EXISTS status;
DROP TABLE IF EXISTS plans;
DROP TABLE IF EXISTS session_refresh_tokens;
DROP TABLE IF EXISTS sessions;
