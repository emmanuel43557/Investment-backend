package repository

import (
	"context"
	"fmt"
)

type Plan struct {
	ID              string
	Name            string
	RatePct         string
	DurationMinutes int
	MinAmount       string
	MaxAmount       string
	Active          bool
}

type PlanRepository struct {
	*Queries
}

func NewPlanRepository(q *Queries) *PlanRepository {
	return &PlanRepository{Queries: q}
}

func (r *PlanRepository) EnsureLocalTestPlans(ctx context.Context) error {
	const q = `
WITH retired AS (
    UPDATE plans
    SET active = FALSE
    WHERE id = '00000000-0000-4000-8000-000000000001'
      AND name = 'Local test plan (0.1%/minute)'
    RETURNING id
)
INSERT INTO plans (
    id, name, rate_pct, duration_minutes, min_amount, max_amount, active
)
VALUES (
    '00000000-0000-4000-8000-000000000002',
    'Local test plan - 1 week',
    0.1,
    10080,
    1,
    1000,
    TRUE
), (
    '00000000-0000-4000-8000-000000000003',
    'Local test plan - 2 weeks',
    0.1,
    20160,
    1,
    1000,
    TRUE
), (
    '00000000-0000-4000-8000-000000000004',
    'Local test plan - 1 month (30 days)',
    0.1,
    43200,
    1,
    1000,
    TRUE
), (
    '00000000-0000-4000-8000-000000000005',
    'Local test plan - 3 months (90 days)',
    0.1,
    129600,
    1,
    1000,
    TRUE
)
ON CONFLICT (id) DO UPDATE
SET name = EXCLUDED.name,
    rate_pct = EXCLUDED.rate_pct,
    duration_minutes = EXCLUDED.duration_minutes,
    min_amount = EXCLUDED.min_amount,
    max_amount = EXCLUDED.max_amount,
    active = TRUE`
	if _, err := r.db.Exec(ctx, q); err != nil {
		return fmt.Errorf("ensure local test plan: %w", err)
	}
	return nil
}

func (r *PlanRepository) ListActive(ctx context.Context) ([]Plan, error) {
	const q = `
SELECT id::text, name, rate_pct::text, duration_minutes,
       min_amount::text, max_amount::text, active
FROM plans
WHERE active
ORDER BY duration_minutes, name`

	rows, err := r.db.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list active plans: %w", err)
	}
	defer rows.Close()

	var plans []Plan
	for rows.Next() {
		var plan Plan
		if err := rows.Scan(
			&plan.ID,
			&plan.Name,
			&plan.RatePct,
			&plan.DurationMinutes,
			&plan.MinAmount,
			&plan.MaxAmount,
			&plan.Active,
		); err != nil {
			return nil, fmt.Errorf("scan active plan: %w", err)
		}
		plans = append(plans, plan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active plans: %w", err)
	}
	return plans, nil
}

func (r *PlanRepository) GetActive(ctx context.Context, id string) (*Plan, error) {
	const q = `
SELECT id::text, name, rate_pct::text, duration_minutes,
       min_amount::text, max_amount::text, active
FROM plans
WHERE id = $1::uuid AND active`

	var plan Plan
	if err := r.db.QueryRow(ctx, q, id).Scan(
		&plan.ID,
		&plan.Name,
		&plan.RatePct,
		&plan.DurationMinutes,
		&plan.MinAmount,
		&plan.MaxAmount,
		&plan.Active,
	); err != nil {
		return nil, fmt.Errorf("get active plan: %w", err)
	}
	return &plan, nil
}
