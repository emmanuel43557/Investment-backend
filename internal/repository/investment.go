package repository

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

type InvestmentRepository struct {
	*Queries
	pool *pgxpool.Pool
}

func NewInvestmentRepository(q *Queries, pool *pgxpool.Pool) *InvestmentRepository {
	return &InvestmentRepository{Queries: q, pool: pool}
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
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	// Lock the row.
	const selectQ = `
SELECT invested_amount, earning_rate, earned_amount, accrued_through, expires_at, status
FROM investments
WHERE id = $1::uuid
FOR UPDATE`

	row := tx.QueryRow(ctx, selectQ, investmentID)
	var investedRaw, rateRaw, earnedRaw, status string
	var accruedThrough, expiresAt time.Time
	if err = row.Scan(&investedRaw, &rateRaw, &earnedRaw, &accruedThrough, &expiresAt, &status); err != nil {
		return fmt.Errorf("lock investment row %s: %w", investmentID, err)
	}
	if status != "active" {
		// Already settled — idempotent.
		_ = tx.Rollback(ctx)
		return nil
	}

	invested, _ := decimal.NewFromString(investedRaw)
	rate, _ := decimal.NewFromString(rateRaw)
	earned, _ := decimal.NewFromString(earnedRaw)

	// Final accrual to ExpiresAt.
	p := action.Position{
		Invested:       invested,
		RatePct:        rate,
		Earned:         earned,
		AccruedThrough: accruedThrough,
		ExpiresAt:      expiresAt,
	}
	p.Accrue(expiresAt)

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

	// Credit user: principal + earnings added to total_balance.
	const creditQ = `
UPDATE users
SET total_balance = total_balance + $1::numeric
WHERE id = (SELECT user_id FROM investments WHERE id = $2::uuid)`

	payout := p.Invested.Add(p.Earned)
	if _, err = tx.Exec(ctx, creditQ, payout.String(), investmentID); err != nil {
		return fmt.Errorf("credit user for investment %s: %w", investmentID, err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit settle transaction: %w", err)
	}
	log.Printf("[Repo] Settled investment %s: payout=%s", investmentID, payout.String())
	return nil
}
