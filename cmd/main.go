package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/emmanuel43557/Investment-backend/internal/config"
	"github.com/emmanuel43557/Investment-backend/internal/database"
	"github.com/emmanuel43557/Investment-backend/internal/handler"
	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/emmanuel43557/Investment-backend/internal/server"
	"github.com/emmanuel43557/Investment-backend/internal/service"
)

func main() {
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	if err := database.Migrate(context.Background(), cfg); err != nil {
		log.Fatalf("failed to migrate database: %v", err)
	}

	svr, err := server.NewServer(
		cfg,
		time.Duration(cfg.Server.ReadTimeout)*time.Second,
		time.Duration(cfg.Server.WriteTimeout)*time.Second,
		time.Duration(cfg.Server.IdleTimeout)*time.Second,
	)
	if err != nil {
		log.Fatalf("failed to create server: %v", err)
	}

	store := action.NewStore()
	repos := repository.NewRepositories(svr)
	services, err := service.NewServices(svr, repos, store)
	if err != nil {
		log.Fatalf("failed to create services: %v", err)
	}
	_ = handler.NewHandlers(svr, services)

	worker := action.NewWorker(store, services.Investment, nil, 5)

	// workerDone signals that the worker goroutine has fully exited.
	workerDone := make(chan struct{})

	// Shutdown order:
	// 1. Signal received
	// 2. Stop accepting HTTP requests
	// 3. Stop worker and wait for it to exit
	// 4. Final flush
	// 5. Close DB pool (handled by server.Shutdown)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Start worker.
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()

	// Start HTTP server.
	go func() {
		if err := svr.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("failed to start server: %v", err)
		}
	}()

	// Wait for shutdown signal.
	<-ctx.Done()
	log.Println("[Main] Shutdown signal received.")

	// Step 1: stop accepting new HTTP requests.
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer httpCancel()
	if err := svr.Shutdown(httpCtx); err != nil {
		log.Printf("[Main] HTTP shutdown error: %v", err)
	}

	// Step 2: stop the worker and wait for the current tick to finish.
	cancelWorker()
	<-workerDone

	// Step 3: final flush — no HTTP requests in flight, no tick in progress.
	flushCtx, flushCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer flushCancel()
	worker.Flush(flushCtx)

	log.Println("[Main] Shutdown complete.")
}
