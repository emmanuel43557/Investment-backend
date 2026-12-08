package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/config"
	"github.com/emmanuel43557/Investment-backend/internal/database"
)

type Server struct {
	httpServer *http.Server
	DB         *database.Database
}

func NewServer(cfg *config.Config, readTimeout, writeTimeout, idleTimeout time.Duration) (*Server, error) {

	db, err := database.Connect(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}
	return &Server{
		httpServer: &http.Server{
			Addr:         ":" + cfg.Server.Port,
			ReadTimeout:  readTimeout,
			WriteTimeout: writeTimeout,
			IdleTimeout:  idleTimeout,
		},
		DB: db,
	}, nil
}

func (s *Server) SetHandler(handler http.Handler) {
	s.httpServer.Handler = handler
}

func (s *Server) Start() error {
	if s.httpServer == nil {
		return errors.New("HTTP server not initialized")
	}

	return s.httpServer.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	if err := s.httpServer.Shutdown(ctx); err != nil {
		return fmt.Errorf("failed to shutdown HTTP server: %w", err)
	}
	if s.DB != nil {
		if err := s.DB.Close(); err != nil {
			return fmt.Errorf("failed to close database: %w", err)
		}
	}

	return nil
}
