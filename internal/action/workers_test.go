package action

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// --- helpers ---

func mustDecimal(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return d
}

func newTestPosition(id string, invested, ratePct string, accruedThrough, expiresAt time.Time) Position {
	return Position{
		ID:             id,
		UserID:         "user_" + id,
		Invested:       mustDecimal(invested),
		RatePct:        mustDecimal(ratePct),
		AccruedThrough: accruedThrough,
		ExpiresAt:      expiresAt,
	}
}

// --- Accrue ---

func TestAccrue_PaysWholeMinutes(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p := newTestPosition("inv_001", "1000", "0.1", base, base.Add(2*time.Hour))

	p.Accrue(base.Add(3 * time.Minute))

	// 1000 * 0.1 / 100 = 1 per minute * 3 = 3
	want := mustDecimal("3")
	if !p.Earned.Equal(want) {
		t.Errorf("earned = %s, want %s", p.Earned, want)
	}
	if !p.AccruedThrough.Equal(base.Add(3 * time.Minute)) {
		t.Errorf("AccruedThrough = %v, want %v", p.AccruedThrough, base.Add(3*time.Minute))
	}
}

func TestAccrue_Idempotent(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p := newTestPosition("inv_001", "1000", "0.1", base, base.Add(2*time.Hour))

	now := base.Add(5 * time.Minute)
	p.Accrue(now)
	first := p.Earned

	// Call again with the same time — must not change anything.
	p.Accrue(now)
	if !p.Earned.Equal(first) {
		t.Errorf("second Accrue changed earned: got %s, want %s", p.Earned, first)
	}
}

func TestAccrue_LateCallCatchesUp(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p1 := newTestPosition("inv_001", "1000", "0.1", base, base.Add(2*time.Hour))
	p2 := newTestPosition("inv_002", "1000", "0.1", base, base.Add(2*time.Hour))

	// p1: called every minute for 5 minutes.
	for i := 1; i <= 5; i++ {
		p1.Accrue(base.Add(time.Duration(i) * time.Minute))
	}

	// p2: called once, 5 minutes late.
	p2.Accrue(base.Add(5 * time.Minute))

	if !p1.Earned.Equal(p2.Earned) {
		t.Errorf("late call earned %s, per-minute earned %s — must be equal", p2.Earned, p1.Earned)
	}
}

func TestAccrue_NeverPaysPassExpiresAt(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	expires := base.Add(3 * time.Minute)
	p := newTestPosition("inv_001", "1000", "0.1", base, expires)

	matured := p.Accrue(base.Add(10 * time.Minute))

	if !matured {
		t.Error("expected matured=true")
	}
	// Only 3 minutes paid, not 10.
	want := mustDecimal("3")
	if !p.Earned.Equal(want) {
		t.Errorf("earned = %s, want %s (must not pay past ExpiresAt)", p.Earned, want)
	}
	if !p.AccruedThrough.Equal(expires) {
		t.Errorf("AccruedThrough = %v, want %v", p.AccruedThrough, expires)
	}
}

// --- Store ---

func TestStore_GetReturnsCopy(t *testing.T) {
	s := NewStore()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p := newTestPosition("inv_001", "1000", "0.1", base, base.Add(time.Hour))
	s.Add(p)

	got, ok := s.Get("inv_001")
	if !ok {
		t.Fatal("position not found")
	}
	// Mutate the copy — must not affect the store.
	got.Earned = mustDecimal("999")

	live, _ := s.Get("inv_001")
	if live.Earned.Equal(mustDecimal("999")) {
		t.Error("Get returned a pointer, not a copy — mutation affected the store")
	}
}

func TestStore_AccrueAll_Race(t *testing.T) {
	s := NewStore()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	for i := range 50 {
		id := "inv_" + string(rune('A'+i%26))
		p := newTestPosition(id, "1000", "0.1", base, base.Add(time.Hour))
		s.Add(p)
	}

	var wg sync.WaitGroup
	for i := 1; i <= 10; i++ {
		wg.Add(1)
		minute := base.Add(time.Duration(i) * time.Minute)
		go func(m time.Time) {
			defer wg.Done()
			s.AccrueAll(m)
		}(minute)
	}
	wg.Wait()
	// No assertions — just verifying no race detector errors.
}

func TestStore_LoadAll_ReplacesExisting(t *testing.T) {
	s := NewStore()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	s.Add(newTestPosition("old", "500", "0.1", base, base.Add(time.Hour)))

	s.LoadAll([]Position{
		newTestPosition("new_1", "1000", "0.1", base, base.Add(time.Hour)),
		newTestPosition("new_2", "2000", "0.2", base, base.Add(time.Hour)),
	})

	if _, ok := s.Get("old"); ok {
		t.Error("LoadAll should have replaced old positions")
	}
	if _, ok := s.Get("new_1"); !ok {
		t.Error("new_1 not found after LoadAll")
	}
	if s.Len() != 2 {
		t.Errorf("store len = %d, want 2", s.Len())
	}
}

// --- Worker ---

type mockRepo struct {
	loaded    []Position
	flushed   []Position
	settled   []string
	flushErr  error
	settleErr error
}

func (m *mockRepo) LoadActive(_ context.Context) ([]Position, error) { return m.loaded, nil }
func (m *mockRepo) FlushPositions(_ context.Context, ps []Position) error {
	m.flushed = append(m.flushed, ps...)
	return m.flushErr
}
func (m *mockRepo) SettleMatured(_ context.Context, id string) error {
	if m.settleErr != nil {
		return m.settleErr
	}
	m.settled = append(m.settled, id)
	return nil
}

func TestWorker_SettlesMaturedAndRemoves(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	expires := base.Add(2 * time.Minute)

	repo := &mockRepo{
		loaded: []Position{
			newTestPosition("inv_001", "1000", "0.1", base, expires),
		},
	}
	store := NewStore()
	w := NewWorker(store, repo, nil, 1)

	ctx := context.Background()
	if err := w.seed(ctx); err != nil {
		t.Fatal(err)
	}

	// Tick past expiry.
	w.tick(ctx, base.Add(3*time.Minute))

	if len(repo.settled) != 1 || repo.settled[0] != "inv_001" {
		t.Errorf("expected inv_001 settled, got %v", repo.settled)
	}
	if _, ok := store.Get("inv_001"); ok {
		t.Error("matured position should be removed from store after settlement")
	}
}

func TestWorker_OnTickRunsAfterMaturedSettlement(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	position := newTestPosition("inv_001", "1000", "0.1", base, base.Add(time.Minute))
	repo := &mockRepo{loaded: []Position{position}}
	store := NewStore()
	called := false
	w := NewWorker(store, repo, func(
		ctx context.Context,
		minute time.Time,
		changed []Position,
	) {
		called = true
		if ctx == nil {
			t.Error("tick context is nil")
		}
		if !minute.Equal(base.Add(2 * time.Minute)) {
			t.Errorf("tick minute = %v, want %v", minute, base.Add(2*time.Minute))
		}
		if len(changed) != 1 || changed[0].ID != position.ID {
			t.Errorf("changed positions = %v, want %s", changed, position.ID)
		}
		if _, exists := store.Get(position.ID); exists {
			t.Error("matured position remained in store when balance event was built")
		}
	}, 5)

	if err := w.seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.tick(context.Background(), base.Add(2*time.Minute))

	if !called {
		t.Fatal("expected onTick callback after settlement")
	}
}

func TestWorker_SettleFailureRetainsPosition(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	expires := base.Add(1 * time.Minute)

	repo := &mockRepo{
		loaded:    []Position{newTestPosition("inv_001", "1000", "0.1", base, expires)},
		settleErr: context.DeadlineExceeded,
	}
	store := NewStore()
	w := NewWorker(store, repo, nil, 5)

	ctx := context.Background()
	_ = w.seed(ctx)
	w.tick(ctx, base.Add(2*time.Minute))

	// Settlement failed — position must stay in store for retry.
	if _, ok := store.Get("inv_001"); !ok {
		t.Error("position should be retained in store when settlement fails")
	}
}

func TestWorker_Run_StopsOnContextCancel(t *testing.T) {
	store := NewStore()
	w := NewWorker(store, &mockRepo{}, nil, 5)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop after context cancellation")
	}
}
