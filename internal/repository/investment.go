package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

var (
	ErrInsufficientBalance   = errors.New("insufficient balance")
	ErrInvalidInvestment     = errors.New("invalid investment")
	ErrIdempotencyConflict   = errors.New("idempotency key reused with different request")
	ErrIdempotencyInProgress = errors.New("idempotent request is still in progress")
)

type InvestmentRepository struct {
	*Queries
	pool *pgxpool.Pool
}

type Investment struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	PlanID         string    `json:"plan_id"`
	InvestedAmount string    `json:"invested_amount"`
	EarnedAmount   string    `json:"earned_amount"`
	EarningRate    string    `json:"earning_rate"`
	Status         string    `json:"status"`
	StartedAt      time.Time `json:"started_at"`
	AccruedThrough time.Time `json:"accrued_through"`
	ExpiresAt      time.Time `json:"expires_at"`
}

func NewInvestmentRepository(q *Queries, pool *pgxpool.Pool) *InvestmentRepository {
	return &InvestmentRepository{Queries: q, pool: pool}
}

// Create atomically reserves available funds, creates the investment and records
// the balanced ledger transfer. Replays with the same idempotency key return the
// original response.
func (r *InvestmentRepository) Create(
	ctx context.Context,
	userID, planID, amountRaw, idempotencyKey, requestHash string,
) (*Investment, error) {
	amount, err := decimal.NewFromString(amountRaw)
	if err != nil || !amount.IsPositive() {
		return nil, ErrInvalidInvestment
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin investment transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
INSERT INTO idempotency_keys (key, user_id, request_hash)
VALUES ($1, $2::uuid, $3)
ON CONFLICT (key, user_id) DO NOTHING`, idempotencyKey, userID, requestHash)
	if err != nil {
		return nil, fmt.Errorf("claim investment idempotency key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var existingHash string
		var response []byte
		err := tx.QueryRow(ctx, `
SELECT request_hash, response
FROM idempotency_keys
WHERE key = $1 AND user_id = $2::uuid
FOR UPDATE`, idempotencyKey, userID).Scan(&existingHash, &response)
		if err != nil {
			return nil, fmt.Errorf("read investment idempotency record: %w", err)
		}
		if existingHash != requestHash {
			return nil, ErrIdempotencyConflict
		}
		if len(response) == 0 {
			return nil, ErrIdempotencyInProgress
		}
		var investment Investment
		if err := json.Unmarshal(response, &investment); err != nil {
			return nil, fmt.Errorf("decode idempotent investment response: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("commit idempotent investment lookup: %w", err)
		}
		return &investment, nil
	}

	var balanceRaw, userStatus string
	if err := tx.QueryRow(ctx, `
SELECT total_balance::text, COALESCE(status, 'active')
FROM users
WHERE id = $1::uuid
FOR UPDATE`, userID).Scan(&balanceRaw, &userStatus); err != nil {
		return nil, fmt.Errorf("lock investment user: %w", err)
	}
	availableBalance, err := decimal.NewFromString(balanceRaw)
	if err != nil {
		return nil, fmt.Errorf("parse user available balance: %w", err)
	}
	if amount.GreaterThan(availableBalance) {
		return nil, ErrInsufficientBalance
	}
	if userStatus != "active" {
		return nil, fmt.Errorf("%w: user is not active", ErrInvalidInvestment)
	}

	var rateRaw, minRaw, maxRaw string
	var durationMinutes int
	if err := tx.QueryRow(ctx, `
SELECT rate_pct::text, min_amount::text, max_amount::text, duration_minutes
FROM plans
WHERE id = $1::uuid AND active
FOR SHARE`, planID).Scan(&rateRaw, &minRaw, &maxRaw, &durationMinutes); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: active plan not found", ErrInvalidInvestment)
		}
		return nil, fmt.Errorf("load active investment plan: %w", err)
	}
	minAmount, err := decimal.NewFromString(minRaw)
	if err != nil {
		return nil, fmt.Errorf("parse plan minimum amount: %w", err)
	}
	maxAmount, err := decimal.NewFromString(maxRaw)
	if err != nil {
		return nil, fmt.Errorf("parse plan maximum amount: %w", err)
	}
	if amount.LessThan(minAmount) || amount.GreaterThan(maxAmount) {
		return nil, fmt.Errorf("%w: amount is outside plan limits", ErrInvalidInvestment)
	}

	// Seed accounts from the legacy available-balance column when first used.
	if _, err := tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
SELECT id, 'available', 'USD', total_balance FROM users WHERE id = $1::uuid
ON CONFLICT (user_id, account_type, asset) DO NOTHING`, userID); err != nil {
		return nil, fmt.Errorf("initialize available ledger account: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
VALUES ($1::uuid, 'invested', 'USD', 0)
ON CONFLICT (user_id, account_type, asset) DO NOTHING`, userID); err != nil {
		return nil, fmt.Errorf("initialize invested ledger account: %w", err)
	}

	tag, err = tx.Exec(ctx, `
UPDATE users
SET total_balance = total_balance - $1::numeric
WHERE id = $2::uuid AND total_balance >= $1::numeric`, amount.String(), userID)
	if err != nil {
		return nil, fmt.Errorf("reserve available balance: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrInsufficientBalance
	}

	var availableAccountID, investedAccountID string
	if err := tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance - $1::numeric
WHERE user_id = $2::uuid AND account_type = 'available' AND asset = 'USD'
  AND balance >= $1::numeric
RETURNING id::text`, amount.String(), userID).Scan(&availableAccountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInsufficientBalance
		}
		return nil, fmt.Errorf("debit available ledger account: %w", err)
	}
	if err := tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance + $1::numeric
WHERE user_id = $2::uuid AND account_type = 'invested' AND asset = 'USD'
RETURNING id::text`, amount.String(), userID).Scan(&investedAccountID); err != nil {
		return nil, fmt.Errorf("credit invested ledger account: %w", err)
	}

	var txID string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&txID); err != nil {
		return nil, fmt.Errorf("create investment ledger transaction id: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO ledger_entries (tx_id, account_id, amount, idem_key)
VALUES ($1::uuid, $2::uuid, -$3::numeric, $4),
       ($1::uuid, $5::uuid,  $3::numeric, $4)`,
		txID, availableAccountID, amount.String(), idempotencyKey, investedAccountID); err != nil {
		return nil, fmt.Errorf("record investment ledger transfer: %w", err)
	}

	var investment Investment
	if err := tx.QueryRow(ctx, `
INSERT INTO investments (
	user_id, plan_id, invested_amount, earning_rate, earned_amount,
	status, expires_at, accrued_through
)
VALUES (
	$1::uuid, $2::uuid, $3::numeric, $4::numeric, 0,
	'active', NOW() + ($5::int * INTERVAL '1 minute'),
	date_trunc('minute', NOW())
)
RETURNING id::text, user_id::text, plan_id::text,
	invested_amount::text, earned_amount::text, earning_rate::text,
	status, started_at, accrued_through, expires_at`,
		userID, planID, amount.String(), rateRaw, durationMinutes).Scan(
		&investment.ID, &investment.UserID, &investment.PlanID,
		&investment.InvestedAmount, &investment.EarnedAmount, &investment.EarningRate,
		&investment.Status, &investment.StartedAt, &investment.AccruedThrough, &investment.ExpiresAt,
	); err != nil {
		return nil, fmt.Errorf("create investment record: %w", err)
	}
	response, err := json.Marshal(investment)
	if err != nil {
		return nil, fmt.Errorf("encode investment idempotency response: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE idempotency_keys
SET response = $1::jsonb
WHERE key = $2 AND user_id = $3::uuid`, string(response), idempotencyKey, userID); err != nil {
		return nil, fmt.Errorf("save investment idempotency response: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit investment transaction: %w", err)
	}
	return &investment, nil
}

func (r *InvestmentRepository) ListByUser(
	ctx context.Context,
	userID, status, cursor string,
	limit int,
) ([]Investment, error) {
	const q = `
SELECT id::text, user_id::text, COALESCE(plan_id::text, ''), invested_amount::text,
       earned_amount::text, earning_rate::text, status, started_at,
       accrued_through, expires_at
FROM investments
WHERE user_id = $1::uuid
  AND ($2 = '' OR status = $2)
  AND ($3::uuid IS NULL OR (started_at, id) < (
      SELECT started_at, id FROM investments
      WHERE id = $3::uuid AND user_id = $1::uuid
  ))
ORDER BY started_at DESC, id DESC
LIMIT $4`

	rows, err := r.db.Query(ctx, q, userID, status, investmentCursorID(cursor), limit)
	if err != nil {
		return nil, fmt.Errorf("list user investments: %w", err)
	}
	defer rows.Close()

	investments := make([]Investment, 0)
	for rows.Next() {
		var investment Investment
		if err := rows.Scan(
			&investment.ID, &investment.UserID, &investment.PlanID,
			&investment.InvestedAmount, &investment.EarnedAmount,
			&investment.EarningRate, &investment.Status, &investment.StartedAt,
			&investment.AccruedThrough, &investment.ExpiresAt,
		); err != nil {
			return nil, fmt.Errorf("scan user investment: %w", err)
		}
		investments = append(investments, investment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user investments: %w", err)
	}
	return investments, nil
}

func investmentCursorID(cursor string) any {
	if cursor == "" {
		return nil
	}
	return cursor
}

func (r *InvestmentRepository) GetByUser(ctx context.Context, userID, investmentID string) (*Investment, error) {
	const q = `
SELECT id::text, user_id::text, COALESCE(plan_id::text, ''), invested_amount::text,
       earned_amount::text, earning_rate::text, status, started_at,
       accrued_through, expires_at
FROM investments
WHERE user_id = $1::uuid AND id = $2::uuid`

	var investment Investment
	if err := r.db.QueryRow(ctx, q, userID, investmentID).Scan(
		&investment.ID, &investment.UserID, &investment.PlanID,
		&investment.InvestedAmount, &investment.EarnedAmount,
		&investment.EarningRate, &investment.Status, &investment.StartedAt,
		&investment.AccruedThrough, &investment.ExpiresAt,
	); err != nil {
		return nil, fmt.Errorf("get user investment: %w", err)
	}
	return &investment, nil
}

// LoadActive loads all active investments from DB into Position structs.
// No expiry filter — unsettled matured positions are loaded so the worker can settle them.
func (r *InvestmentRepository) LoadActive(ctx context.Context) ([]action.Position, error) {
	const q = `
SELECT
    i.id::text,
    i.user_id::text,
    u.wallet_address,
    i.invested_amount,
    i.earning_rate,
    i.earned_amount,
    i.accrued_through,
    i.expires_at
FROM investments i
INNER JOIN users u ON u.id = i.user_id
WHERE i.status = 'active'`

	rows, err := r.db.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("load active investments: %w", err)
	}
	defer rows.Close()

	var positions []action.Position
	for rows.Next() {
		var p action.Position
		var investedRaw, rateRaw, earnedRaw string
		if err := rows.Scan(
			&p.ID,
			&p.UserID,
			&p.WalletAddress,
			&investedRaw,
			&rateRaw,
			&earnedRaw,
			&p.AccruedThrough,
			&p.ExpiresAt,
		); err != nil {
			return nil, fmt.Errorf("scan position: %w", err)
		}
		var parseErr error
		if p.Invested, parseErr = decimal.NewFromString(investedRaw); parseErr != nil {
			return nil, fmt.Errorf("parse invested_amount for investment %s: %w", p.ID, parseErr)
		}
		if p.RatePct, parseErr = decimal.NewFromString(rateRaw); parseErr != nil {
			return nil, fmt.Errorf("parse earning_rate for investment %s: %w", p.ID, parseErr)
		}
		if p.Earned, parseErr = decimal.NewFromString(earnedRaw); parseErr != nil {
			return nil, fmt.Errorf("parse earned_amount for investment %s: %w", p.ID, parseErr)
		}
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active investments: %w", err)
	}

	log.Printf("[Repo] Loaded %d active positions.", len(positions))
	return positions, nil
}

// FlushPositions batches all positions into a single UPDATE using unnest.
// The AND accrued_through < v.through guard makes it monotonic:
// a stale or duplicate flush can never roll the DB backwards.
func (r *InvestmentRepository) FlushPositions(ctx context.Context, positions []action.Position) error {
	if len(positions) == 0 {
		return nil
	}

	ids := make([]string, len(positions))
	earned := make([]string, len(positions))
	through := make([]time.Time, len(positions))
	for i, p := range positions {
		ids[i] = p.ID
		earned[i] = p.Earned.String()
		through[i] = p.AccruedThrough
	}

	const q = `
UPDATE investments i
SET
    earned_amount   = v.earned::numeric,
    accrued_through = v.through
FROM unnest($1::text[], $2::text[], $3::timestamptz[]) AS v(id, earned, through)
WHERE i.id        = v.id::uuid
  AND i.status    = 'active'
  AND i.accrued_through < v.through`

	tag, err := r.pool.Exec(ctx, q, ids, earned, through)
	if err != nil {
		return fmt.Errorf("flush positions: %w", err)
	}
	log.Printf("[Repo] FlushPositions updated %d rows.", tag.RowsAffected())
	return nil
}

// SettleMatured finalises one investment atomically:
//  1. Locks the row and runs a final Accrue to ExpiresAt.
//  2. Sets status = 'matured', writes final earned_amount and accrued_through.
//  3. Credits the user's total_balance (principal + earnings).
//
// Idempotent: if the row is already matured the function returns nil.
func (r *InvestmentRepository) SettleMatured(ctx context.Context, investmentID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin settle transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the row.
	const selectQ = `
SELECT user_id::text, invested_amount, earning_rate, earned_amount,
       accrued_through, expires_at, status
FROM investments
WHERE id = $1::uuid
FOR UPDATE`

	row := tx.QueryRow(ctx, selectQ, investmentID)
	var userID string
	var investedRaw, rateRaw, earnedRaw, status string
	var accruedThrough, expiresAt time.Time
	if err = row.Scan(&userID, &investedRaw, &rateRaw, &earnedRaw, &accruedThrough, &expiresAt, &status); err != nil {
		return fmt.Errorf("lock investment row %s: %w", investmentID, err)
	}
	if status != "active" {
		// Already settled — idempotent.
		return nil
	}

	invested, err := decimal.NewFromString(investedRaw)
	if err != nil {
		return fmt.Errorf("parse invested amount for %s: %w", investmentID, err)
	}
	rate, err := decimal.NewFromString(rateRaw)
	if err != nil {
		return fmt.Errorf("parse earning rate for %s: %w", investmentID, err)
	}
	earned, err := decimal.NewFromString(earnedRaw)
	if err != nil {
		return fmt.Errorf("parse earned amount for %s: %w", investmentID, err)
	}

	// Final accrual to ExpiresAt.
	p := action.Position{
		Invested:       invested,
		RatePct:        rate,
		Earned:         earned,
		AccruedThrough: accruedThrough,
		ExpiresAt:      expiresAt,
	}
	p.Accrue(expiresAt)

	// Lazily create accounts for legacy positions that predate the ledger.
	if _, err = tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
SELECT id, 'available', 'USD', total_balance FROM users WHERE id = $1::uuid
ON CONFLICT (user_id, account_type, asset) DO NOTHING`, userID); err != nil {
		return fmt.Errorf("initialize available account for settlement: %w", err)
	}
	if _, err = tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
SELECT $1::uuid, 'invested', 'USD', COALESCE(SUM(invested_amount), 0)
FROM investments
WHERE user_id = $1::uuid AND status = 'active'
ON CONFLICT (user_id, account_type, asset) DO NOTHING`, userID); err != nil {
		return fmt.Errorf("initialize invested account for settlement: %w", err)
	}
	if _, err = tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
VALUES (NULL, 'earnings_expense', 'USD', 0)
ON CONFLICT DO NOTHING`); err != nil {
		return fmt.Errorf("initialize earnings account for settlement: %w", err)
	}

	// Update investment row.
	const updateQ = `
UPDATE investments
SET earned_amount   = $1::numeric,
    accrued_through = $2,
    status          = 'matured'
WHERE id = $3::uuid`

	if _, err = tx.Exec(ctx, updateQ, p.Earned.String(), p.AccruedThrough, investmentID); err != nil {
		return fmt.Errorf("update investment %s: %w", investmentID, err)
	}

	payout := p.Invested.Add(p.Earned)
	var availableAccountID, investedAccountID string
	if err = tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance + $1::numeric
WHERE user_id = $2::uuid AND account_type = 'available' AND asset = 'USD'
RETURNING id::text`, payout.String(), userID).Scan(&availableAccountID); err != nil {
		return fmt.Errorf("credit available account for settlement: %w", err)
	}
	if err = tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance - $1::numeric
WHERE user_id = $2::uuid AND account_type = 'invested' AND asset = 'USD'
RETURNING id::text`, p.Invested.String(), userID).Scan(&investedAccountID); err != nil {
		return fmt.Errorf("debit invested account for settlement: %w", err)
	}

	var txID string
	if err = tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&txID); err != nil {
		return fmt.Errorf("create settlement ledger transaction id: %w", err)
	}
	if _, err = tx.Exec(ctx, `
INSERT INTO ledger_entries (tx_id, account_id, amount)
VALUES ($1::uuid, $2::uuid, $3::numeric),
       ($1::uuid, $4::uuid, -$5::numeric)`,
		txID, availableAccountID, payout.String(), investedAccountID, p.Invested.String()); err != nil {
		return fmt.Errorf("record principal settlement ledger entries: %w", err)
	}
	if p.Earned.IsPositive() {
		var earningsAccountID string
		if err = tx.QueryRow(ctx, `
SELECT id::text FROM accounts
WHERE user_id IS NULL AND account_type = 'earnings_expense' AND asset = 'USD'`).Scan(&earningsAccountID); err != nil {
			return fmt.Errorf("load earnings account for settlement: %w", err)
		}
		if _, err = tx.Exec(ctx, `
INSERT INTO ledger_entries (tx_id, account_id, amount)
VALUES ($1::uuid, $2::uuid, -$3::numeric)`,
			txID, earningsAccountID, p.Earned.String()); err != nil {
			return fmt.Errorf("record earnings settlement ledger entry: %w", err)
		}
		if _, err = tx.Exec(ctx, `
UPDATE accounts SET balance = balance - $1::numeric WHERE id = $2::uuid`,
			p.Earned.String(), earningsAccountID); err != nil {
			return fmt.Errorf("update earnings account for settlement: %w", err)
		}
	}

	// Credit user: principal and earned amount become available.
	const creditQ = `
UPDATE users
SET total_balance = total_balance + $1::numeric
WHERE id = $2::uuid`

	tag, err := tx.Exec(ctx, creditQ, payout.String(), userID)
	if err != nil {
		return fmt.Errorf("credit user for investment %s: %w", investmentID, err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("credit user for investment %s: user not found", investmentID)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit settle transaction: %w", err)
	}
	log.Printf("[Repo] Settled investment %s: payout=%s", investmentID, payout.String())
	return nil
}
