package action

import (
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// Position is one active investment in memory, keyed by investment ID.
type Position struct {
	ID             string
	UserID         string
	WalletAddress  string
	Invested       decimal.Decimal
	RatePct        decimal.Decimal // percent per minute, e.g. 0.0015
	Earned         decimal.Decimal // total earned as of AccruedThrough
	AccruedThrough time.Time       // UTC, minute-aligned
	ExpiresAt      time.Time       // UTC, minute-aligned
}

// Accrue pays whole minutes from AccruedThrough up to min(now, ExpiresAt).
// Idempotent: calling it twice for the same instant gives the same total.
// Self-healing: a late or post-crash call catches up all missed minutes at once.
// Returns true when the investment term is complete.
func (p *Position) Accrue(now time.Time) (matured bool) {
	target := now.UTC().Truncate(time.Minute)
	if !target.Before(p.ExpiresAt) {
		target = p.ExpiresAt
		matured = true
	}
	if target.After(p.AccruedThrough) {
		mins := decimal.NewFromInt(int64(target.Sub(p.AccruedThrough) / time.Minute))
		perMin := p.Invested.Mul(p.RatePct).Shift(-2) // exact: x * rate / 100
		p.Earned = p.Earned.Add(perMin.Mul(mins))
		p.AccruedThrough = target
	}
	return matured
}

// Store holds all active positions in memory.
type Store struct {
	mu  sync.RWMutex
	pos map[string]*Position // keyed by investment ID
}

func NewStore() *Store {
	return &Store{pos: make(map[string]*Position)}
}

// Get returns a copy of the position. Safe for concurrent reads.
func (s *Store) Get(id string) (Position, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pos[id]
	if !ok {
		return Position{}, false
	}
	return *p, true
}

// Add inserts or replaces a position. Called by the service layer after a new investment is committed.
func (s *Store) Add(p Position) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos[p.ID] = &p
}

// Remove deletes a position. Called after settlement or withdrawal is committed.
func (s *Store) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pos, id)
}

// LoadAll replaces the entire store. Used on boot and optional hourly drift repair.
func (s *Store) LoadAll(positions []Position) {
	fresh := make(map[string]*Position, len(positions))
	for i := range positions {
		p := positions[i]
		fresh[p.ID] = &p
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos = fresh
}

// Snapshot returns value copies of all positions. Safe for flushing to DB.
func (s *Store) Snapshot() []Position {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Position, 0, len(s.pos))
	for _, p := range s.pos {
		out = append(out, *p)
	}
	return out
}

// Len returns the number of positions currently in the store.
func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.pos)
}

// AccrueAll advances every position to now.
// Returns value copies of positions that changed and positions that matured.
// Matured positions are NOT removed here — removal happens after settlement succeeds.
func (s *Store) AccrueAll(now time.Time) (changed, matured []Position) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.pos {
		before := p.AccruedThrough
		done := p.Accrue(now)
		if p.AccruedThrough.After(before) {
			changed = append(changed, *p)
		}
		if done {
			matured = append(matured, *p)
		}
	}
	return changed, matured
}
