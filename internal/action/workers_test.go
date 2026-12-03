package action

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestTimeUntilNextLongTime(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want time.Duration
	}{
		{
			name: "halfway through interval",
			now:  time.Date(2026, time.December, 3, 10, 30, 30, 0, time.UTC),
			want: 30 * time.Second,
		},
		{
			name: "at start of interval",
			now:  time.Date(2026, time.December, 3, 10, 30, 0, 0, time.UTC),
			want: time.Minute,
		},
		{
			name: "just before next interval",
			now:  time.Date(2026, time.December, 3, 10, 30, 59, 500_000_000, time.UTC),
			want: 500 * time.Millisecond,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := timeUntilNextLongTime(tt.now); got != tt.want {
				t.Errorf("timeUntilNextLongTime() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunJobsRunsHourlyWorkAtLongTimeBoundary(t *testing.T) {
	tests := []struct {
		name               string
		at                 time.Time
		alreadyInitialized bool
		wantHourly         bool
	}{
		{
			name:               "after boundary after startup",
			at:                 time.Date(2026, time.December, 3, 10, 59, 1, 0, time.UTC),
			alreadyInitialized: true,
			wantHourly:         false,
		},
		{
			name:       "at interval boundary",
			at:         time.Date(2026, time.December, 3, 11, 0, 0, 0, time.UTC),
			wantHourly: true,
		},
		{
			name:       "initial load between boundaries",
			at:         time.Date(2026, time.December, 3, 10, 30, 30, 0, time.UTC),
			wantHourly: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := NewStorage()
			if tt.alreadyInitialized {
				job.BulkUpsert([]*UserDetails{{ID: "usr_001"}})
			}
			runJobs(context.Background(), tt.at, job)

			_, hourlyWorkRan := job.Get("usr_002")
			if hourlyWorkRan != tt.wantHourly {
				t.Errorf("hourly work ran = %v, want %v", hourlyWorkRan, tt.wantHourly)
			}
			if tt.wantHourly {
				for _, user := range job.users {
					if !user.Stamp.Equal(job.Stamp) {
						t.Errorf("user %s stamp = %v, want shared run stamp %v", user.ID, user.Stamp, job.Stamp)
					}
				}
				for id, user := range UserDetail {
					if !user.Stamp.Equal(job.Stamp) {
						t.Errorf("dummy user %s stamp = %v, want shared run stamp %v", id, user.Stamp, job.Stamp)
					}
				}
			}
		})
	}
}

func TestIncreaseEarnedAmountProcessesUserOncePerStamp(t *testing.T) {
	user := &UserDetails{
		ID:             "usr_test",
		InvestedAmount: 1000,
		EarningRate:    0.1,
	}
	job := NewStorage()
	job.BulkUpsert([]*UserDetails{user})

	stamp := time.Date(2026, time.December, 3, 10, 2, 4, 0, time.UTC)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			job.IncreaseEarnedAmount(stamp)
		}()
	}
	workers.Wait()

	if user.EarnedAmount != 1 {
		t.Errorf("earned amount after duplicate run = %v, want 1", user.EarnedAmount)
	}
	if !user.Stamp.Equal(stamp) {
		t.Errorf("user stamp = %v, want %v", user.Stamp, stamp)
	}

	nextStamp := stamp.Add(time.Minute)
	job.IncreaseEarnedAmount(nextStamp)
	if user.EarnedAmount != 2 {
		t.Errorf("earned amount after next run = %v, want 2", user.EarnedAmount)
	}
	if !user.Stamp.Equal(nextStamp) {
		t.Errorf("user stamp after next run = %v, want %v", user.Stamp, nextStamp)
	}
}
