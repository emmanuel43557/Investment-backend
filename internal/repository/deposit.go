package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

type DepositAddress struct {
	ID           string    `json:"id"`
	UserID       string    `json:"-"`
	Asset        string    `json:"asset"`
	Network      string    `json:"network"`
	Address      string    `json:"address"`
	ProviderRef  string    `json:"-"`
	QuotedAmount string    `json:"quoted_amount"`
	CryptoAmount string    `json:"crypto_amount"`
	CreatedAt    time.Time `json:"created_at"`
}

type Deposit struct {
	ID         string
	UserID     string
	Asset      string
	Network    string
	Amount     string
	TxHash     string
	Status     string
	CreditedAt *time.Time
	CreatedAt  time.Time
}

type DepositRepository struct {
	*Queries
	pool *pgxpool.Pool
}

func NewDepositRepository(q *Queries, pool *pgxpool.Pool) *DepositRepository {
	return &DepositRepository{Queries: q, pool: pool}
}

func (r *DepositRepository) CreateAddress(ctx context.Context, address DepositAddress) (*DepositAddress, error) {
	const q = `
INSERT INTO deposit_addresses (
    user_id, asset, network, address, provider_ref, quoted_amount, crypto_amount
)
VALUES ($1::uuid, $2, $3, $4, NULLIF($5, ''), $6::numeric, $7::numeric)
RETURNING id::text, user_id::text, asset, network, address,
          COALESCE(provider_ref, ''), quoted_amount::text,
          crypto_amount::text, created_at`

	var stored DepositAddress
	if err := r.db.QueryRow(ctx, q,
		address.UserID,
		address.Asset,
		address.Network,
		address.Address,
		address.ProviderRef,
		address.QuotedAmount,
		address.CryptoAmount,
	).Scan(
		&stored.ID,
		&stored.UserID,
		&stored.Asset,
		&stored.Network,
		&stored.Address,
		&stored.ProviderRef,
		&stored.QuotedAmount,
		&stored.CryptoAmount,
		&stored.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("create deposit address: %w", err)
	}
	return &stored, nil
}

func (r *DepositRepository) CreditInvoice(
	ctx context.Context,
	invoiceID, eventType string,
	rawBody []byte,
) (string, bool, error) {
	if !json.Valid(rawBody) {
		return "", false, fmt.Errorf("webhook body is not valid JSON")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", false, fmt.Errorf("begin deposit credit transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID, addressID, asset, network, amountRaw string
	err = tx.QueryRow(ctx, `
SELECT id::text, user_id::text, asset, network,
       COALESCE(quoted_amount::text, '')
FROM deposit_addresses
WHERE provider_ref = $1
FOR UPDATE`, invoiceID).Scan(&addressID, &userID, &asset, &network, &amountRaw)
	if err != nil {
		return "", false, fmt.Errorf("find deposit address for invoice %s: %w", invoiceID, err)
	}
	amount, err := decimal.NewFromString(amountRaw)
	if err != nil || !amount.IsPositive() || amount.Exponent() < -18 {
		return "", false, fmt.Errorf("invoice %s has no valid USD quote", invoiceID)
	}

	var depositID string
	err = tx.QueryRow(ctx, `
INSERT INTO deposits (
    user_id, deposit_address_id, provider_event_id, asset, network,
    amount, status, credited_at
)
VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::numeric, 'credited', NOW())
ON CONFLICT (provider_event_id) DO NOTHING
RETURNING id::text`,
		userID, addressID, invoiceID, asset, network, amount.String(),
	).Scan(&depositID)
	if err == pgx.ErrNoRows {
		if err := tx.Commit(ctx); err != nil {
			return "", false, fmt.Errorf("commit duplicate deposit event: %w", err)
		}
		return userID, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("record confirmed deposit: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO webhook_events (provider_event_id, event_type, raw_body, processed_at)
VALUES ($1, $2, $3::jsonb, NOW())
ON CONFLICT (provider_event_id) DO NOTHING`,
		invoiceID, eventType, string(rawBody)); err != nil {
		return "", false, fmt.Errorf("record processed deposit webhook: %w", err)
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
SELECT id, 'available', 'USD', total_balance
FROM users
WHERE id = $1::uuid
ON CONFLICT (user_id, account_type, asset) DO NOTHING`, userID); err != nil {
		return "", false, fmt.Errorf("initialize available deposit account: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO accounts (user_id, account_type, asset, balance)
VALUES (NULL, 'deposit_clearing', 'USD', 0)
ON CONFLICT DO NOTHING`); err != nil {
		return "", false, fmt.Errorf("initialize deposit clearing account: %w", err)
	}

	var availableAccountID, clearingAccountID string
	if err := tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance + $1::numeric
WHERE user_id = $2::uuid AND account_type = 'available' AND asset = 'USD'
RETURNING id::text`, amount.String(), userID).Scan(&availableAccountID); err != nil {
		return "", false, fmt.Errorf("credit available deposit account: %w", err)
	}
	if err := tx.QueryRow(ctx, `
UPDATE accounts
SET balance = balance - $1::numeric
WHERE user_id IS NULL AND account_type = 'deposit_clearing' AND asset = 'USD'
RETURNING id::text`, amount.String()).Scan(&clearingAccountID); err != nil {
		return "", false, fmt.Errorf("debit deposit clearing account: %w", err)
	}

	var txID string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&txID); err != nil {
		return "", false, fmt.Errorf("create deposit ledger transaction ID: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO ledger_entries (tx_id, account_id, amount, idem_key)
VALUES ($1::uuid, $2::uuid, $3::numeric, $4),
       ($1::uuid, $5::uuid, -$3::numeric, $4)`,
		txID, availableAccountID, amount.String(), "btcpay:"+invoiceID, clearingAccountID); err != nil {
		return "", false, fmt.Errorf("record deposit ledger entries: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE users
SET total_balance = total_balance + $1::numeric
WHERE id = $2::uuid`, amount.String(), userID); err != nil {
		return "", false, fmt.Errorf("update user balance for deposit: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", false, fmt.Errorf("commit deposit credit: %w", err)
	}
	return userID, true, nil
}

func (r *DepositRepository) GetDeposit(ctx context.Context, userID, depositID string) (*Deposit, error) {
	const q = `
SELECT id::text, user_id::text, asset, network, amount::text,
       COALESCE(tx_hash, ''), status, credited_at, created_at
FROM deposits
WHERE user_id = $1::uuid AND id = $2::uuid`

	var deposit Deposit
	if err := r.db.QueryRow(ctx, q, userID, depositID).Scan(
		&deposit.ID,
		&deposit.UserID,
		&deposit.Asset,
		&deposit.Network,
		&deposit.Amount,
		&deposit.TxHash,
		&deposit.Status,
		&deposit.CreditedAt,
		&deposit.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("get deposit: %w", err)
	}
	return &deposit, nil
}

func (r *DepositRepository) ListDeposits(ctx context.Context, userID, beforeID string, limit int) ([]Deposit, error) {
	const q = `
SELECT id::text, user_id::text, asset, network, amount::text,
       COALESCE(tx_hash, ''), status, credited_at, created_at
FROM deposits
WHERE user_id = $1::uuid
  AND ($2::uuid IS NULL OR (created_at, id) < (
      SELECT created_at, id FROM deposits WHERE id = $2::uuid AND user_id = $1::uuid
  ))
ORDER BY created_at DESC, id DESC
LIMIT $3`

	var cursor any
	if beforeID != "" {
		cursor = beforeID
	}
	rows, err := r.db.Query(ctx, q, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("list deposits: %w", err)
	}
	defer rows.Close()

	var deposits []Deposit
	for rows.Next() {
		var deposit Deposit
		if err := rows.Scan(
			&deposit.ID,
			&deposit.UserID,
			&deposit.Asset,
			&deposit.Network,
			&deposit.Amount,
			&deposit.TxHash,
			&deposit.Status,
			&deposit.CreditedAt,
			&deposit.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan deposit: %w", err)
		}
		deposits = append(deposits, deposit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate deposits: %w", err)
	}
	return deposits, nil
}

func (r *DepositRepository) StoreWebhookEvent(ctx context.Context, eventID, eventType string, rawBody []byte) (bool, error) {
	if !json.Valid(rawBody) {
		return false, fmt.Errorf("webhook body is not valid JSON")
	}
	const q = `
INSERT INTO webhook_events (provider_event_id, event_type, raw_body)
VALUES ($1, $2, $3::jsonb)
ON CONFLICT (provider_event_id) DO NOTHING`

	tag, err := r.db.Exec(ctx, q, eventID, eventType, string(rawBody))
	if err != nil {
		return false, fmt.Errorf("store webhook event: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
