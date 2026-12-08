package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type UserRepository struct {
	*Queries
	pool *pgxpool.Pool
}

func NewUserRepository(q *Queries, pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{Queries: q, pool: pool}
}

type User struct {
	ID            string
	WalletAddress string
	ChainID       int
	TotalBalance  string
	Status        string
	CreatedAt     time.Time
	LastLoginAt   *time.Time
}

// UpsertByAddress inserts a new user or returns the existing one.
func (r *UserRepository) UpsertByAddress(ctx context.Context, address string, chainID int) (*User, error) {
	const q = `
INSERT INTO users (wallet_address, chain_id)
VALUES ($1, $2)
ON CONFLICT (wallet_address) DO UPDATE
    SET last_login_at = NOW()
RETURNING id::text, wallet_address, chain_id, total_balance::text,
          COALESCE(status, 'active') AS status, created_at, last_login_at`

	row := r.db.QueryRow(ctx, q, address, chainID)
	var u User
	if err := row.Scan(&u.ID, &u.WalletAddress, &u.ChainID, &u.TotalBalance,
		&u.Status, &u.CreatedAt, &u.LastLoginAt); err != nil {
		return nil, fmt.Errorf("upsert user: %w", err)
	}
	return &u, nil
}

// GetByID returns a user by primary key.
func (r *UserRepository) GetByID(ctx context.Context, id string) (*User, error) {
	const q = `
SELECT id::text, wallet_address, chain_id, total_balance::text,
       COALESCE(status, 'active'), created_at, last_login_at
FROM users WHERE id = $1::uuid`

	row := r.db.QueryRow(ctx, q, id)
	var u User
	if err := row.Scan(&u.ID, &u.WalletAddress, &u.ChainID, &u.TotalBalance,
		&u.Status, &u.CreatedAt, &u.LastLoginAt); err != nil {
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return &u, nil
}

// Balance returns the user's available total_balance from DB.
func (r *UserRepository) Balance(ctx context.Context, userID string) (string, error) {
	var bal string
	err := r.db.QueryRow(ctx, `SELECT total_balance::text FROM users WHERE id = $1::uuid`, userID).Scan(&bal)
	if err != nil {
		return "", fmt.Errorf("get balance: %w", err)
	}
	return bal, nil
}

func (r *UserRepository) Balances(ctx context.Context, userIDs []string) (map[string]string, error) {
	balances := make(map[string]string, len(userIDs))
	if len(userIDs) == 0 {
		return balances, nil
	}

	rows, err := r.db.Query(ctx, `
SELECT u.id::text, u.total_balance::text
FROM unnest($1::text[]) AS requested(user_id)
JOIN users u ON u.id = requested.user_id::uuid`, userIDs)
	if err != nil {
		return nil, fmt.Errorf("get user balances: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var userID, balance string
		if err := rows.Scan(&userID, &balance); err != nil {
			return nil, fmt.Errorf("scan user balance: %w", err)
		}
		balances[userID] = balance
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user balances: %w", err)
	}
	return balances, nil
}
