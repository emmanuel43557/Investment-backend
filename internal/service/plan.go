package service

import (
	"context"
	"fmt"

	"github.com/emmanuel43557/Investment-backend/internal/repository"
)

type PlanService struct {
	repository *repository.PlanRepository
}

func (s *PlanService) ListActive(ctx context.Context) ([]repository.Plan, error) {
	return s.repository.ListActive(ctx)
}

func (s *PlanService) GetActive(ctx context.Context, id string) (*repository.Plan, error) {
	return s.repository.GetActive(ctx, id)
}

func NewPlanService(repo *repository.PlanRepository) (*PlanService, error) {
	if repo == nil {
		return nil, fmt.Errorf("plan repository is required")
	}
	return &PlanService{repository: repo}, nil
}
