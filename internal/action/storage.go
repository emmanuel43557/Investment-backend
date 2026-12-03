package action

import (
	"log"
	"sync"
	"time"
)

type UserDetails struct {
	ID             string
	InvestedAmount float64
	EarnedAmount   float64
	EarningRate    float64
	ExpiresAt      time.Time
	Stamp          time.Time // Zero until this user is processed by a worker.
}
type Storage struct {
	// All users and their data gotten from DB will be stored in this List. This is a temporary storage for the users and their data, lifetime - 1 hour but might change every 1 minute.
	runMu       sync.Mutex
	mu          sync.RWMutex // Mutex to synchronize access to the users map, the RWMutex allows multiple readers or one writer at a time to access or modify the map details.
	users       map[string]*UserDetails
	initialized bool
	Stamp       time.Time // Shared timestamp for the current worker run.
}

func NewStorage() *Storage {
	return &Storage{
		users: make(map[string]*UserDetails),
	}
}

// Get safely reads a user (allows multiple concurrent readers)
func (s *Storage) Get(id string) (*UserDetails, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, exists := s.users[id]
	if !exists || time.Now().After(u.ExpiresAt) {
		return nil, false
	}
	return u, true
}

// Upsert safely adds or updates a user during your 1-minute sync
func (s *Storage) Upsert(u *UserDetails) {
	s.mu.Lock()
	defer s.mu.Unlock()

	u.ExpiresAt = time.Now().Add(1 * time.Hour)
	s.users[u.ID] = u
}

// BulkUpsert safely adds or updates multiple users during your 1-minute sync
func (s *Storage) BulkUpsert(users []*UserDetails) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range users {
		u.ExpiresAt = time.Now().Add(1 * time.Hour)
		s.users[u.ID] = u
	}
	s.initialized = true
}

func (s *Storage) isInitialized() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.initialized
}

func (s *Storage) setStamp(stamp time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Stamp = stamp
}

// IncreaseEarnedAmount safely increases the earned amount of every user by the earning rate to the invested amount, this is done every 1 minute
func (s *Storage) IncreaseEarnedAmount(stamp time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var workers sync.WaitGroup

	for _, u := range s.users {
		if u.Stamp.Equal(stamp) {
			if u.Stamp.Before(stamp) {
				log.Printf("Job has not yet been worked on by the previous worker, skipping user %s for this run.", u.ID)
				continue
			}
		}

		workers.Add(1)
		go func(user *UserDetails) {
			defer workers.Done()
			user.EarnedAmount += user.InvestedAmount * user.EarningRate / 100
			user.Stamp = stamp
		}(u)
	}
	workers.Wait()
}
