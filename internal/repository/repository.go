package repository

import (
	"context"
	"fmt"

	"github.com/emmanuel43557/Investment-backend/internal/server"
	"github.com/jackc/pgx/v5"
)

type Repositories struct {
	server     *server.Server
	Investment *InvestmentRepository
	User       *UserRepository
	Session    *SessionRepository
	Plan       *PlanRepository
	Deposit    *DepositRepository
}

func NewRepositories(s *server.Server) *Repositories {
	q := New(s.DB.Pool)
	return &Repositories{
		server:     s,
		Investment: NewInvestmentRepository(q, s.DB.Pool),
		User:       NewUserRepository(q, s.DB.Pool),
		Session:    NewSessionRepository(q, s.DB.Pool),
		Plan:       NewPlanRepository(q),
		Deposit:    NewDepositRepository(q, s.DB.Pool),
	}
}

func (r *Repositories) WithTx(tx pgx.Tx) *Repositories {
	qTx := New(tx)
	return &Repositories{
		server:     r.server,
		Investment: NewInvestmentRepository(qTx, r.server.DB.Pool),
		User:       NewUserRepository(qTx, r.server.DB.Pool),
		Session:    NewSessionRepository(qTx, r.server.DB.Pool),
		Plan:       NewPlanRepository(qTx),
		Deposit:    NewDepositRepository(qTx, r.server.DB.Pool),
	}
}

func (r *Repositories) ExecTx(ctx context.Context, fn func(*Repositories) error) error {
	tx, err := r.server.DB.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	err = fn(r.WithTx(tx))
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
