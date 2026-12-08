package service

import (
	"context"
	"fmt"

	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/emmanuel43557/Investment-backend/internal/wallet"
	"github.com/shopspring/decimal"
)

var ErrInvalidDepositAmount = fmt.Errorf("invalid deposit amount")

type DepositService struct {
	repository *repository.DepositRepository
	provider   wallet.Provider
}

func NewDepositService(repo *repository.DepositRepository, provider wallet.Provider) (*DepositService, error) {
	if repo == nil {
		return nil, fmt.Errorf("deposit repository is required")
	}
	return &DepositService{repository: repo, provider: provider}, nil
}

func (s *DepositService) CreateAddress(ctx context.Context, userID, asset, network, amountUSD string) (*repository.DepositAddress, error) {
	amount, err := decimal.NewFromString(amountUSD)
	if err != nil || !amount.IsPositive() || amount.Exponent() < -18 {
		return nil, ErrInvalidDepositAmount
	}
	if s.provider == nil {
		return nil, fmt.Errorf("deposit provider is not configured")
	}

	address, providerRef, cryptoAmount, err := s.provider.CreateDepositAddress(ctx, userID, asset, network, amount.String())
	if err != nil {
		return nil, fmt.Errorf("create provider deposit address: %w", err)
	}
	if address == "" || providerRef == "" || cryptoAmount == "" {
		return nil, fmt.Errorf("deposit provider returned incomplete payment details")
	}
	cryptoAmountValue, err := decimal.NewFromString(cryptoAmount)
	if err != nil || !cryptoAmountValue.IsPositive() || cryptoAmountValue.Exponent() < -18 {
		return nil, fmt.Errorf("deposit provider returned an invalid crypto amount")
	}
	stored, err := s.repository.CreateAddress(ctx, repository.DepositAddress{
		UserID:       userID,
		Asset:        asset,
		Network:      network,
		Address:      address,
		ProviderRef:  providerRef,
		QuotedAmount: amount.String(),
		CryptoAmount: cryptoAmountValue.String(),
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *DepositService) ProcessBTCPayInvoiceSettled(
	ctx context.Context,
	invoiceID string,
	rawBody []byte,
) (string, bool, error) {
	if invoiceID == "" {
		return "", false, fmt.Errorf("invoice ID is required")
	}
	return s.repository.CreditInvoice(ctx, invoiceID, "InvoiceSettled", rawBody)
}

func (s *DepositService) GetDeposit(ctx context.Context, userID, depositID string) (*repository.Deposit, error) {
	return s.repository.GetDeposit(ctx, userID, depositID)
}

func (s *DepositService) ListDeposits(ctx context.Context, userID, cursor string, limit int) ([]repository.Deposit, error) {
	if limit <= 0 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	return s.repository.ListDeposits(ctx, userID, cursor, limit)
}
