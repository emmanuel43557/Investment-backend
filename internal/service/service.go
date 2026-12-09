package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/emmanuel43557/Investment-backend/internal/config"
	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/emmanuel43557/Investment-backend/internal/server"
	"github.com/emmanuel43557/Investment-backend/internal/stream"
	"github.com/emmanuel43557/Investment-backend/internal/wallet"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

var ErrInvalidInvestmentStatus = fmt.Errorf("invalid investment status")

type Services struct {
	Investment          *InvestmentService
	StreamHub           *stream.Hub
	Auth                *AuthService
	Plans               *PlanService
	Deposits            *DepositService
	Redis               *redis.Client
	Environment         string
	CORSAllowedOrigins  []string
	BTCPayWebhookSecret string
	JWTSecret           string
	CookieSecure        bool
}

type InvestmentService struct {
	repo  *repository.InvestmentRepository
	users *repository.UserRepository
	Store *action.Store
}

func NewServices(
	_ *server.Server,
	repos *repository.Repositories,
	store *action.Store,
	cfg *config.Config,
	rdb *redis.Client,
) (*Services, error) {
	if cfg == nil || repos == nil || store == nil {
		return nil, fmt.Errorf("config, repositories, and investment store are required")
	}
	authService, err := NewAuthService(repos.User, repos.Session, rdb, cfg.Auth)
	if err != nil {
		return nil, err
	}
	planService, err := NewPlanService(repos.Plan)
	if err != nil {
		return nil, err
	}
	var provider wallet.Provider
	if cfg.BTCPay.BaseURL != "" && cfg.BTCPay.StoreID != "" && cfg.BTCPay.APIKey != "" {
		provider = wallet.NewBTCPayClient(
			cfg.BTCPay.BaseURL,
			cfg.BTCPay.StoreID,
			cfg.BTCPay.APIKey,
			cfg.Primary.Env,
		)
	} else {
		log.Printf(
			"[BTCPay] deposit provider disabled: base_url_set=%t store_id_set=%t api_key_set=%t",
			cfg.BTCPay.BaseURL != "",
			cfg.BTCPay.StoreID != "",
			cfg.BTCPay.APIKey != "",
		)
	}
	depositService, err := NewDepositService(repos.Deposit, provider)
	if err != nil {
		return nil, err
	}
	return &Services{
		Investment:          &InvestmentService{repo: repos.Investment, users: repos.User, Store: store},
		StreamHub:           stream.NewHub(),
		Auth:                authService,
		Plans:               planService,
		Deposits:            depositService,
		Redis:               rdb,
		Environment:         cfg.Primary.Env,
		CORSAllowedOrigins:  cfg.Server.CORSAllowedOrigins,
		BTCPayWebhookSecret: cfg.BTCPay.WebhookSecret,
		JWTSecret:           cfg.Auth.JWTSecret,
		CookieSecure:        cfg.Primary.Env != "local",
	}, nil
}

func (s *InvestmentService) BalanceEvents(
	ctx context.Context,
	userIDs []string,
	asOf time.Time,
) (map[string]stream.BalanceEvent, error) {
	uniqueIDs := make([]string, 0, len(userIDs))
	wanted := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if _, exists := wanted[userID]; exists {
			continue
		}
		wanted[userID] = struct{}{}
		uniqueIDs = append(uniqueIDs, userID)
	}

	balances, err := s.users.Balances(ctx, uniqueIDs)
	if err != nil {
		return nil, err
	}

	type positionTotals struct {
		invested decimal.Decimal
		earned   decimal.Decimal
	}
	totals := make(map[string]positionTotals, len(uniqueIDs))
	for _, position := range s.Store.Snapshot() {
		if _, exists := wanted[position.UserID]; !exists {
			continue
		}
		total := totals[position.UserID]
		total.invested = total.invested.Add(position.Invested)
		total.earned = total.earned.Add(position.Earned)
		totals[position.UserID] = total
	}

	events := make(map[string]stream.BalanceEvent, len(uniqueIDs))
	for _, userID := range uniqueIDs {
		availableRaw, exists := balances[userID]
		if !exists {
			return nil, fmt.Errorf("balance not found for user %s", userID)
		}
		available, err := decimal.NewFromString(availableRaw)
		if err != nil {
			return nil, fmt.Errorf("parse available balance for user %s: %w", userID, err)
		}
		total := totals[userID]
		events[userID] = stream.BalanceEvent{
			Available: available.String(),
			Invested:  total.invested.String(),
			Earned:    total.earned.String(),
			Total:     available.Add(total.invested).Add(total.earned).String(),
			AsOf:      asOf.UTC().Format(time.RFC3339),
		}
	}
	return events, nil
}

// LoadActive implements action.Repo.
func (s *InvestmentService) LoadActive(ctx context.Context) ([]action.Position, error) {
	return s.repo.LoadActive(ctx)
}

// FlushPositions implements action.Repo.
func (s *InvestmentService) FlushPositions(ctx context.Context, positions []action.Position) error {
	return s.repo.FlushPositions(ctx, positions)
}

// SettleMatured implements action.Repo.
func (s *InvestmentService) SettleMatured(ctx context.Context, investmentID string) error {
	return s.repo.SettleMatured(ctx, investmentID)
}

func (s *InvestmentService) Create(
	ctx context.Context,
	userID, planID, amountRaw, idempotencyKey string,
) (*repository.Investment, error) {
	amount, err := decimal.NewFromString(amountRaw)
	if err != nil || !amount.IsPositive() || amount.Exponent() < -18 {
		return nil, repository.ErrInvalidInvestment
	}
	request := userID + "\x00" + planID + "\x00" + amount.String()
	sum := sha256.Sum256([]byte(request))
	investment, err := s.repo.Create(
		ctx, userID, planID, amount.String(), idempotencyKey, hex.EncodeToString(sum[:]),
	)
	if err != nil {
		return nil, err
	}
	if investment.Status == "active" {
		if _, exists := s.Store.Get(investment.ID); !exists {
			invested, parseErr := decimal.NewFromString(investment.InvestedAmount)
			if parseErr != nil {
				return nil, fmt.Errorf("parse investment principal from repository: %w", parseErr)
			}
			rate, parseErr := decimal.NewFromString(investment.EarningRate)
			if parseErr != nil {
				return nil, fmt.Errorf("parse investment rate from repository: %w", parseErr)
			}
			earned, parseErr := decimal.NewFromString(investment.EarnedAmount)
			if parseErr != nil {
				return nil, fmt.Errorf("parse investment earnings from repository: %w", parseErr)
			}
			s.Store.Add(action.Position{
				ID:             investment.ID,
				UserID:         investment.UserID,
				Invested:       invested,
				RatePct:        rate,
				Earned:         earned,
				AccruedThrough: investment.AccruedThrough,
				ExpiresAt:      investment.ExpiresAt,
			})
		}
	}
	return investment, nil
}

func (s *InvestmentService) List(
	ctx context.Context,
	userID, status, cursor string,
	limit int,
) ([]repository.Investment, error) {
	if status != "" && status != "active" && status != "matured" && status != "redeemed" {
		return nil, ErrInvalidInvestmentStatus
	}
	investments, err := s.repo.ListByUser(ctx, userID, status, cursor, limit)
	if err != nil {
		return nil, err
	}
	for i := range investments {
		s.applyLiveEarnings(&investments[i])
	}
	return investments, nil
}

func (s *InvestmentService) Get(ctx context.Context, userID, investmentID string) (*repository.Investment, error) {
	investment, err := s.repo.GetByUser(ctx, userID, investmentID)
	if err != nil {
		return nil, err
	}
	s.applyLiveEarnings(investment)
	return investment, nil
}

func (s *InvestmentService) applyLiveEarnings(investment *repository.Investment) {
	if investment.Status != "active" {
		return
	}
	position, ok := s.Store.Get(investment.ID)
	if !ok {
		return
	}
	investment.EarnedAmount = position.Earned.String()
	investment.AccruedThrough = position.AccruedThrough
}
