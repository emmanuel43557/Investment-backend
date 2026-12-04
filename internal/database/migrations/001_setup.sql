-- 1. USERS TABLE: Identified strictly by their Web3 wallet address
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_address VARCHAR(42) NOT NULL UNIQUE, -- Store lowercase (e.g., 0x71c...)
    chain_id INT NOT NULL DEFAULT 1,            -- e.g., 1 (Ethereum), 56 (BSC), 137 (Polygon)
    total_balance NUMERIC(36, 18) NOT NULL DEFAULT 0, -- Available withdrawable balance
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_login_at TIMESTAMPTZ
);

CREATE INDEX idx_users_wallet ON users(wallet_address);

-- 2. AUTH NONCES: Prevents replay attacks during MetaMask/WalletConnect signature login
CREATE TABLE auth_nonces (
    wallet_address VARCHAR(42) PRIMARY KEY,
    nonce VARCHAR(64) NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

-- 3. INVESTMENTS TABLE: Maps directly to your Go `UserDetails` in-memory cache
CREATE TABLE investments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    invested_amount NUMERIC(36, 18) NOT NULL,
    earned_amount NUMERIC(36, 18) NOT NULL DEFAULT 0,
    earning_rate NUMERIC(18, 10) NOT NULL,      -- e.g., 0.0015000000 per minute
    status VARCHAR(20) NOT NULL DEFAULT 'active', -- 'active', 'completed', 'withdrawn'
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,            -- End of the investment cycle
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 1. Fast lookup for active investments (Standard composite index)
CREATE INDEX idx_investments_active 
ON investments(status, expires_at);

-- 2. Fast range lookup for users created in the past 1 hour
CREATE INDEX idx_users_created_at 
ON users(created_at DESC);


-- 4. ON-CHAIN TRANSACTIONS: Tracks deposits & payouts via tx_hash
CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    tx_hash VARCHAR(66) NOT NULL UNIQUE,        -- Blockchain transaction hash (0x...)
    chain_id INT NOT NULL,
    tx_type VARCHAR(20) NOT NULL,               -- 'deposit', 'withdrawal'
    token_symbol VARCHAR(20) NOT NULL,          -- e.g., 'USDT', 'USDC', 'ETH'
    amount NUMERIC(36, 18) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending', -- 'pending', 'confirmed', 'failed'
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
