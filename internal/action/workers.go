package action

import (
	"context"
	"log"
	"time"
)

// Repo is the persistence interface the worker needs.
type Repo interface {
	LoadActive(ctx context.Context) ([]Position, error)
	FlushPositions(ctx context.Context, positions []Position) error
	SettleMatured(ctx context.Context, investmentID string) error
}

// OnTickFunc is called after every minute tick with the positions that changed.
// Use it to push live balance updates to connected clients (e.g. SSE, WebSocket).
type OnTickFunc func(ctx context.Context, minute time.Time, changed []Position)

// Worker runs the accrual loop.
type Worker struct {
	store      *Store
	repo       Repo
	onTick     OnTickFunc
	flushEvery int // flush to DB every N minutes, e.g. 5
}

func NewWorker(store *Store, repo Repo, onTick OnTickFunc, flushEvery int) *Worker {
	if flushEvery <= 0 {
		flushEvery = 5
	}
	return &Worker{store: store, repo: repo, onTick: onTick, flushEvery: flushEvery}
}

// Run seeds the store then blocks, ticking every UTC minute boundary.
// Returns when ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	if err := w.seed(ctx); err != nil {
		log.Printf("[Worker] Failed to seed store on boot: %v", err)
		// Do not return — keep trying on the next tick so the server stays up.
	}

	for {
		next := time.Now().UTC().Truncate(time.Minute).Add(time.Minute)
		select {
		case <-ctx.Done():
			log.Println("[Worker] Context cancelled, exiting.")
			return
		case <-time.After(time.Until(next)):
		}
		w.tick(ctx, next)
	}
}

// Flush persists the current store snapshot to DB.
// Call this after Run returns during graceful shutdown.
func (w *Worker) Flush(ctx context.Context) {
	snap := w.store.Snapshot()
	if len(snap) == 0 {
		return
	}
	log.Println("[Worker] Shutdown flush...")
	if err := w.repo.FlushPositions(ctx, snap); err != nil {
		log.Printf("[Worker] Shutdown flush failed: %v", err)
		return
	}
	log.Printf("[Worker] Shutdown flush complete (%d positions).", len(snap))
}

func (w *Worker) seed(ctx context.Context) error {
	positions, err := w.repo.LoadActive(ctx)
	if err != nil {
		return err
	}
	w.store.LoadAll(positions)
	log.Printf("[Worker] Seeded store with %d active positions.", len(positions))
	return nil
}

// tick is called with the exact UTC minute boundary — never time.Now() inside.
// This makes accrual deterministic: the same minute always produces the same total.
func (w *Worker) tick(ctx context.Context, minute time.Time) {
	changed, matured := w.store.AccrueAll(minute)

	// Settle matured investments — final accrual, status update, ledger credit.
	for _, p := range matured {
		if err := w.repo.SettleMatured(ctx, p.ID); err != nil {
			// Leave in store — next tick will see it matured again and retry.
			log.Printf("[Worker] settle %s: %v (will retry)", p.ID, err)
			continue
		}
		w.store.Remove(p.ID)
		log.Printf("[Worker] Settled investment %s for user %s.", p.ID, p.UserID)
	}

	// Publish after settlement so connected clients see the current available balance.
	if w.onTick != nil && len(changed) > 0 {
		w.onTick(ctx, minute, changed)
	}

	// Periodic flush — correctness does not depend on this.
	// It only controls how stale the DB copy is between flushes.
	if minute.Minute()%w.flushEvery == 0 {
		if err := w.repo.FlushPositions(ctx, w.store.Snapshot()); err != nil {
			log.Printf("[Worker] Flush failed at %s: %v", minute.Format("15:04"), err)
		} else {
			log.Printf("[Worker] Flushed %d positions at %s.", w.store.Len(), minute.Format("15:04"))
		}
	}
}
