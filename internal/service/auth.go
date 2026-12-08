package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/auth"
	"github.com/emmanuel43557/Investment-backend/internal/config"
	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const nonceTTL = 5 * time.Minute

type AuthService struct {
	users    *repository.UserRepository
	sessions *repository.SessionRepository
	redis    *redis.Client
	config   config.AuthConfig
}

type AuthResult struct {
	User         *repository.User
	Session      *repository.Session
	AccessToken  string
	RefreshToken string
}

func NewAuthService(users *repository.UserRepository, sessions *repository.SessionRepository, rdb *redis.Client, cfg config.AuthConfig) (*AuthService, error) {
	if users == nil || sessions == nil || rdb == nil {
		return nil, fmt.Errorf("auth repositories and Redis client are required")
	}
	if cfg.Domain == "" || cfg.URI == "" || cfg.ChainID <= 0 || len(cfg.JWTSecret) < 32 {
		return nil, fmt.Errorf("auth domain, URI, positive chain ID, and JWT secret of at least 32 bytes are required")
	}
	return &AuthService{users: users, sessions: sessions, redis: rdb, config: cfg}, nil
}

func (s *AuthService) IssueNonce(ctx context.Context, address string) (string, error) {
	address = auth.NormalizeAddress(address)
	if address == "" {
		return "", fmt.Errorf("invalid wallet address")
	}

	nonce, err := auth.GenerateNonce()
	if err != nil {
		return "", err
	}
	message := auth.SIWEMessage{
		Domain:   s.config.Domain,
		Address:  address,
		URI:      s.config.URI,
		ChainID:  s.config.ChainID,
		Nonce:    nonce,
		IssuedAt: time.Now().UTC(),
	}.Build()
	if err := s.redis.Set(ctx, nonceKey(address), message, nonceTTL).Err(); err != nil {
		return "", fmt.Errorf("store sign-in nonce: %w", err)
	}
	return message, nil
}

func (s *AuthService) Verify(ctx context.Context, message, signature string, remoteAddr, userAgent string) (*AuthResult, error) {
	address, err := siweAddress(message)
	if err != nil {
		return nil, err
	}
	key := nonceKey(address)
	expected, err := s.redis.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("sign-in message expired or already used")
	}
	if err != nil {
		return nil, fmt.Errorf("read sign-in nonce: %w", err)
	}
	if expected != message {
		return nil, fmt.Errorf("sign-in message does not match the issued nonce")
	}

	valid, err := auth.VerifySignature(message, signature, address)
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, fmt.Errorf("wallet signature does not match the message address")
	}

	consumed, err := s.redis.GetDel(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("sign-in message expired or already used")
	}
	if err != nil {
		return nil, fmt.Errorf("consume sign-in nonce: %w", err)
	}
	if consumed != message {
		return nil, fmt.Errorf("sign-in message expired or already used")
	}

	user, err := s.users.UpsertByAddress(ctx, address, s.config.ChainID)
	if err != nil {
		return nil, err
	}
	if user.Status != "active" {
		return nil, fmt.Errorf("user account is not active")
	}

	refreshToken, refreshHash, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	ip, _, splitErr := net.SplitHostPort(remoteAddr)
	if splitErr != nil {
		ip = remoteAddr
	}
	familyID := uuid.NewString()
	session, err := s.sessions.CreateSession(ctx, repository.Session{
		UserID:      user.ID,
		FamilyID:    familyID,
		RefreshHash: refreshHash,
		IP:          ip,
		UserAgent:   userAgent,
		ExpiresAt:   time.Now().Add(auth.RefreshTokenTTL),
	})
	if err != nil {
		return nil, err
	}
	accessToken, err := auth.IssueAccessToken(user.ID, user.WalletAddress, session.ID, s.config.JWTSecret)
	if err != nil {
		_ = s.sessions.RevokeByID(ctx, session.ID, user.ID)
		return nil, err
	}

	return &AuthResult{
		User:         user,
		Session:      session,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (*AuthResult, error) {
	if refreshToken == "" {
		return nil, fmt.Errorf("refresh token is required")
	}
	newToken, newHash, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	session, err := s.sessions.RotateRefreshToken(
		ctx,
		auth.HashRefreshToken(refreshToken),
		newHash,
		time.Now().Add(auth.RefreshTokenTTL),
	)
	if err != nil {
		return nil, err
	}
	user, err := s.users.GetByID(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	if user.Status != "active" {
		return nil, fmt.Errorf("user account is not active")
	}
	accessToken, err := auth.IssueAccessToken(user.ID, user.WalletAddress, session.ID, s.config.JWTSecret)
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: user, Session: session, AccessToken: accessToken, RefreshToken: newToken}, nil
}

func (s *AuthService) Logout(ctx context.Context, sessionID, userID string) error {
	if sessionID == "" || userID == "" {
		return fmt.Errorf("session and user IDs are required")
	}
	return s.sessions.RevokeByID(ctx, sessionID, userID)
}

func (s *AuthService) LogoutAll(ctx context.Context, userID string) error {
	return s.sessions.RevokeAllForUser(ctx, userID)
}

func (s *AuthService) ListSessions(ctx context.Context, userID string) ([]repository.Session, error) {
	return s.sessions.ListByUser(ctx, userID)
}

func (s *AuthService) GetUser(ctx context.Context, userID string) (*repository.User, error) {
	return s.users.GetByID(ctx, userID)
}

func (s *AuthService) RevokeSession(ctx context.Context, sessionID, userID string) error {
	return s.sessions.RevokeByID(ctx, sessionID, userID)
}

func nonceKey(address string) string {
	return "auth:siwe:nonce:" + strings.ToLower(address)
}

func siweAddress(message string) (string, error) {
	lines := strings.Split(message, "\n")
	if len(lines) < 2 {
		return "", fmt.Errorf("malformed sign-in message")
	}
	address := auth.NormalizeAddress(strings.TrimSpace(lines[1]))
	if address == "" {
		return "", fmt.Errorf("sign-in message has an invalid wallet address")
	}
	return address, nil
}
