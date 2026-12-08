package main

import (
	"context"
	"crypto/tls"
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
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	if err := database.Migrate(context.Background(), cfg); err != nil {
		log.Fatalf("failed to migrate database: %v", err)
	}

	if cfg.Redis.Addr == "" {
		log.Fatal("INDEX_REDIS.ADDR is required")
	}
	redisOptions := &redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	}
	if cfg.Redis.TLS {
		redisOptions.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	rdb := redis.NewClient(redisOptions)
	redisCtx, redisCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := rdb.Ping(redisCtx).Err(); err != nil {
		redisCancel()
		_ = rdb.Close()
		log.Fatalf("failed to connect to Redis: %v", err)
	}
	redisCancel()
	defer rdb.Close()

	svr, err := server.NewServer(
		cfg,
		time.Duration(cfg.Server.ReadTimeout)*time.Second,
		time.Duration(cfg.Server.WriteTimeout)*time.Second,
		time.Duration(cfg.Server.IdleTimeout)*time.Second,
	)
	if err != nil {
		log.Fatalf("failed to create server: %v", err)
	}
	if err != nil {
		log.Fatalf("failed to create server: %v", err)
	}

	store := action.NewStore()
	repos := repository.NewRepositories(svr)
	if cfg.Primary.Env == "local" {
		planCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := repos.Plan.EnsureLocalTestPlans(planCtx)
		cancel()
		if err != nil {
			log.Fatalf("failed to configure local test plan: %v", err)
		}
	}
	services, err := service.NewServices(svr, repos, store, cfg, rdb)
	if err != nil {
		log.Fatalf("failed to create services: %v", err)
	}
	if _, err := handler.NewHandlers(svr, services); err != nil {
		log.Fatalf("failed to configure handlers: %v", err)
	}

	worker := action.NewWorker(store, services.Investment, func(
		ctx context.Context,
		minute time.Time,
		changed []action.Position,
	) {
		userIDs := make([]string, 0, len(changed))
		seen := make(map[string]struct{}, len(changed))
		for _, position := range changed {
			if _, exists := seen[position.UserID]; exists {
				continue
			}
			seen[position.UserID] = struct{}{}
			userIDs = append(userIDs, position.UserID)
		}
		events, err := services.Investment.BalanceEvents(ctx, userIDs, minute)
		if err != nil {
			log.Printf("[Worker] Build live balance events: %v", err)
			return
		}
		services.StreamHub.BroadcastTick(events)
	}, 5)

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
