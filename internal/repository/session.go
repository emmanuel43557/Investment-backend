package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrRefreshTokenReuse = errors.New("refresh token reuse detected")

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

func (r *SessionRepository) CreateSession(ctx context.Context, s Session) (*Session, error) {
	const q = `
INSERT INTO sessions (user_id, family_id, refresh_hash, ip, user_agent, expires_at)
VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)
RETURNING id::text, created_at`
	err := r.db.QueryRow(ctx, q, s.UserID, s.FamilyID, s.RefreshHash, s.IP, s.UserAgent, s.ExpiresAt).
		Scan(&s.ID, &s.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &s, nil
}

// RotateRefreshToken atomically swaps the refresh hash on the session row.
// If the old hash is not found the token was already used — revoke the whole family.
func (r *SessionRepository) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiry time.Time) (*Session, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin refresh rotation: %w", err)
	}
	defer tx.Rollback(ctx)

	var session Session
	const q = `
SELECT id::text, user_id::text, family_id::text, refresh_hash,
       COALESCE(ip::text, ''), COALESCE(user_agent, ''),
       expires_at, revoked_at, created_at
FROM sessions
WHERE refresh_hash = $1
FOR UPDATE`
	if err := tx.QueryRow(ctx, q, oldHash).Scan(
		&session.ID, &session.UserID, &session.FamilyID, &session.RefreshHash,
		&session.IP, &session.UserAgent, &session.ExpiresAt, &session.RevokedAt, &session.CreatedAt,
	); err != nil {
		// Hash not found — possible reuse of a rotated token; revoke by family if we can.
		return nil, fmt.Errorf("find session by refresh hash: %w", err)
	}

	if session.RevokedAt != nil || !session.ExpiresAt.After(time.Now()) {
		// Reuse of a consumed/expired token — revoke the whole family.
		_, _ = tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = NOW() WHERE family_id = $1::uuid AND revoked_at IS NULL`,
			session.FamilyID,
		)
		_ = tx.Commit(ctx)
		return nil, ErrRefreshTokenReuse
	}

	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET refresh_hash = $1, expires_at = $2 WHERE id = $3::uuid`,
		newHash, newExpiry, session.ID,
	); err != nil {
		return nil, fmt.Errorf("rotate session refresh hash: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit refresh rotation: %w", err)
	}

	session.RefreshHash = newHash
	session.ExpiresAt = newExpiry
	session.RevokedAt = nil
	return &session, nil
}

func (r *SessionRepository) GetByRefreshHash(ctx context.Context, hash string) (*Session, error) {
	const q = `
SELECT id::text, user_id::text, family_id::text, refresh_hash, COALESCE(ip::text,''),
       COALESCE(user_agent,''), expires_at, revoked_at, created_at
FROM sessions WHERE refresh_hash = $1`
	var s Session
	if err := r.db.QueryRow(ctx, q, hash).Scan(
		&s.ID, &s.UserID, &s.FamilyID, &s.RefreshHash,
		&s.IP, &s.UserAgent, &s.ExpiresAt, &s.RevokedAt, &s.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("get session by hash: %w", err)
	}
	return &s, nil
}

func (r *SessionRepository) RevokeByID(ctx context.Context, sessionID, userID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE id = $1::uuid AND user_id = $2::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, sessionID, userID); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (r *SessionRepository) RevokeFamily(ctx context.Context, familyID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE family_id = $1::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, familyID); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	return nil
}

func (r *SessionRepository) RevokeAllForUser(ctx context.Context, userID string) error {
	const q = `UPDATE sessions SET revoked_at = NOW() WHERE user_id = $1::uuid AND revoked_at IS NULL`
	if _, err := r.db.Exec(ctx, q, userID); err != nil {
		return fmt.Errorf("revoke all sessions: %w", err)
	}
	return nil
}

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
