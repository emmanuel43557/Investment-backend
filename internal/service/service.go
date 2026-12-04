package service

import (
	"context"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/emmanuel43557/Investment-backend/internal/server"
)

type Services struct {
	Investment *InvestmentService
}

type InvestmentService struct {
	repo  *repository.InvestmentRepository
	Store *action.Store // exposed so handlers can call Store.Add/Remove after commits
}

func NewServices(_ *server.Server, repos *repository.Repositories, store *action.Store) (*Services, error) {
	return &Services{
		Investment: &InvestmentService{
			repo:  repos.Investment,
			Store: store,
		},
	}, nil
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
