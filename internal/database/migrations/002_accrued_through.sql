-- Replace last_synced_at with accrued_through.
-- accrued_through is the exact UTC minute up to which earned_amount has been computed.
-- The pair (earned_amount, accrued_through) is always consistent.

ALTER TABLE investments
    ADD COLUMN accrued_through TIMESTAMPTZ NOT NULL
        DEFAULT date_trunc('minute', NOW());

-- Backfill existing rows from last_synced_at
UPDATE investments
SET accrued_through = date_trunc('minute', last_synced_at);

ALTER TABLE investments DROP COLUMN last_synced_at;

---- create above / drop below ----

ALTER TABLE investments
    ADD COLUMN last_synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE investments
SET last_synced_at = accrued_through;

ALTER TABLE investments DROP COLUMN accrued_through;
