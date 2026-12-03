package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/action"
	"github.com/emmanuel43557/Investment-backend/internal/server"
)

func main() {
	fmt.Println("Hello, World!")

	svr := server.NewServer(":8080")
	// 1. Parent context listens for Ctrl+C (SIGINT) or Docker/OS stop (SIGTERM)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)

	// Load real London timezone (handles GMT and BST automatically)
	londonLoc, err := time.LoadLocation("Europe/London")
	if err != nil {
		log.Fatalf("Failed to load London location: %v", err)
	}
	
	job := action.NewStorage()

	go func() {
		defer stop()
		now := time.Now().In(londonLoc)
		log.Printf("Current London Time: %s", now.Format("15:04:05.000"))

		// Calculate exact time until the next minute on the dot (including nanoseconds)
		nextMinute := now.Truncate(time.Minute).Add(time.Minute)
		waitDuration := time.Until(nextMinute) // I want the worker to start working at exactly a minute dot, a minute of any time not a minute from when server starts
		log.Printf("Waiting %v to align with %s London time...", waitDuration.Round(time.Millisecond), nextMinute.Format("15:04:05"))
		// Use select here too so Ctrl+C cancels immediately even during the initial wait, Safe crashing and shutdown
		select {
		case <-ctx.Done():
			log.Println("Shutdown signal received before workers started.")
			return
		case <-time.After(waitDuration):
			log.Printf("Aligned! Starting workers at %s", time.Now().In(londonLoc).Format("15:04:05"))
			action.StartWorker(ctx,londonLoc,job)
		}

	}()


	go func() {
	
		if err := svr.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal("Failed to start server")
		}
	}()

	<-ctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 300 *time.Second)

	if err := svr.Shutdown(ctx); err != nil {
		log.Fatal("Failed to shutdown server")
	}
	stop()
	cancel()
}