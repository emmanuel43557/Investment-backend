package handler

import (
	"github.com/emmanuel43557/Investment-backend/internal/server"
	"github.com/emmanuel43557/Investment-backend/internal/service"
)

type Handlers struct {
}

func NewHandlers(s *server.Server, services *service.Services ) *Handlers {
	return &Handlers{}
}