package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type SessionRepository struct {
	*Queries
	pool *pgxpool.Pool
}

func NewSessionRepository(q *Queries, pool *pgxpool.Pool) *SessionRepository {
	return &SessionRepository{Queries: q, pool: pool}
}

type Session struct {
	ID          string
	UserID      string
	FamilyID    string
	RefreshHash string
	IP          string
	UserAgent   string
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

func (r *SessionRepository) Create(ctx context.Context, s Session) error {
	const q = `
INSERT INTO sessions (user_id, family_id, refresh_hash, ip, user_agent, expires_at)
VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)`
	if _, err := r.db.Exec(ctx, q, s.UserID, s.FamilyID, s.RefreshHash, s.IP, s.UserAgent, s.ExpiresAt); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// GetByRefreshHash returns the session matching the hash, or an error if not found.
func (r *SessionRepository) GetByRefreshHash(ctx context.Context, hash string) (*Session, error) {
	const q = `
SELECT id::text, user_id::text, family_id::text, refresh_hash, COALESCE(ip::text,''),
       COALESCE(user_agent,''), expires_at, revoked_at, created_at
FROM sessions WHERE refresh_hash = $1`

	row := r.db.QueryRow(ctx, q, hash)
	var s Session
	if err := row.Scan(&s.ID, &s.UserID, &s.FamilyID, &s.RefreshHash,
		&s.IP, &s.UserAgent, &s.ExpiresAt, &s.RevokedAt, &s.CreatedAt); err != nil {
		return nil, fmt.Errorf("get session by hash: %w", err)
	}
	return &s, nil
}

// RevokeByID revokes a single session.
func (r *SessionRepository) RevokeByID(ctx context.Context, sessionID, userID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE id = $1::uuid AND user_id = $2::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, sessionID, userID); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// RevokeFamily revokes all sessions in a family (refresh token reuse detected).
func (r *SessionRepository) RevokeFamily(ctx context.Context, familyID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE family_id = $1::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, familyID); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	return nil
}

// RevokeAllForUser revokes every active session for a user (logout-all).
func (r *SessionRepository) RevokeAllForUser(ctx context.Context, userID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE user_id = $1::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, userID); err != nil {
		return fmt.Errorf("revoke all sessions: %w", err)
	}
	return nil
}

// ListByUser returns all active sessions for a user.
func (r *SessionRepository) ListByUser(ctx context.Context, userID string) ([]Session, error) {
	const q = `
SELECT id::text, user_id::text, family_id::text, refresh_hash, COALESCE(ip::text,''),
       COALESCE(user_agent,''), expires_at, revoked_at, created_at
FROM sessions
WHERE user_id = $1::uuid AND revoked_at IS NULL AND expires_at > NOW()
ORDER BY created_at DESC`

	rows, err := r.db.Query(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.UserID, &s.FamilyID, &s.RefreshHash,
			&s.IP, &s.UserAgent, &s.ExpiresAt, &s.RevokedAt, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}
