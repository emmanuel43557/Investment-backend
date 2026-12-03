package action

import (
	"context"
	"log"
	"time"
)

var dummyDataStamp = time.Now()
var expiry = dummyDataStamp.Add(30 * 24 * time.Hour)
var ShortTime = time.Second // Test interval: minute work every second.
var LongTime = time.Minute  // Test interval: hourly work every minute.

var UserDetail = map[string]*UserDetails{
	"usr_001": {ID: "usr_001", InvestedAmount: 1000.00, EarnedAmount: 15.50, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_002": {ID: "usr_002", InvestedAmount: 2500.00, EarnedAmount: 42.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_003": {ID: "usr_003", InvestedAmount: 500.00, EarnedAmount: 5.25, EarningRate: 0.0010, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_004": {ID: "usr_004", InvestedAmount: 10000.00, EarnedAmount: 250.00, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_005": {ID: "usr_005", InvestedAmount: 750.00, EarnedAmount: 9.80, EarningRate: 0.0012, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_006": {ID: "usr_006", InvestedAmount: 3200.00, EarnedAmount: 64.00, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_007": {ID: "usr_007", InvestedAmount: 1500.00, EarnedAmount: 22.50, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_008": {ID: "usr_008", InvestedAmount: 4800.00, EarnedAmount: 96.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_009": {ID: "usr_009", InvestedAmount: 600.00, EarnedAmount: 6.00, EarningRate: 0.0010, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_010": {ID: "usr_010", InvestedAmount: 12000.00, EarnedAmount: 360.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_011": {ID: "usr_011", InvestedAmount: 950.00, EarnedAmount: 11.40, EarningRate: 0.0012, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_012": {ID: "usr_012", InvestedAmount: 5500.00, EarnedAmount: 110.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_013": {ID: "usr_013", InvestedAmount: 2100.00, EarnedAmount: 31.50, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_014": {ID: "usr_014", InvestedAmount: 800.00, EarnedAmount: 8.80, EarningRate: 0.0011, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_015": {ID: "usr_015", InvestedAmount: 15000.00, EarnedAmount: 450.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_016": {ID: "usr_016", InvestedAmount: 3000.00, EarnedAmount: 54.00, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_017": {ID: "usr_017", InvestedAmount: 1200.00, EarnedAmount: 14.40, EarningRate: 0.0012, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_018": {ID: "usr_018", InvestedAmount: 6700.00, EarnedAmount: 167.50, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_019": {ID: "usr_019", InvestedAmount: 450.00, EarnedAmount: 4.50, EarningRate: 0.0010, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_020": {ID: "usr_020", InvestedAmount: 8900.00, EarnedAmount: 222.50, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_021": {ID: "usr_021", InvestedAmount: 1750.00, EarnedAmount: 26.25, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_022": {ID: "usr_022", InvestedAmount: 4100.00, EarnedAmount: 73.80, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_023": {ID: "usr_023", InvestedAmount: 250.00, EarnedAmount: 2.50, EarningRate: 0.0010, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_024": {ID: "usr_024", InvestedAmount: 9200.00, EarnedAmount: 230.00, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_025": {ID: "usr_025", InvestedAmount: 3600.00, EarnedAmount: 64.80, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_026": {ID: "usr_026", InvestedAmount: 1400.00, EarnedAmount: 19.60, EarningRate: 0.0014, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_027": {ID: "usr_027", InvestedAmount: 7800.00, EarnedAmount: 195.00, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_028": {ID: "usr_028", InvestedAmount: 520.00, EarnedAmount: 5.72, EarningRate: 0.0011, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_029": {ID: "usr_029", InvestedAmount: 20000.00, EarnedAmount: 600.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_030": {ID: "usr_030", InvestedAmount: 1100.00, EarnedAmount: 13.20, EarningRate: 0.0012, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_031": {ID: "usr_031", InvestedAmount: 4900.00, EarnedAmount: 98.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_032": {ID: "usr_032", InvestedAmount: 2800.00, EarnedAmount: 42.00, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_033": {ID: "usr_033", InvestedAmount: 650.00, EarnedAmount: 7.15, EarningRate: 0.0011, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_034": {ID: "usr_034", InvestedAmount: 11500.00, EarnedAmount: 345.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_035": {ID: "usr_035", InvestedAmount: 3900.00, EarnedAmount: 70.20, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_036": {ID: "usr_036", InvestedAmount: 1600.00, EarnedAmount: 24.00, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_037": {ID: "usr_037", InvestedAmount: 8400.00, EarnedAmount: 210.00, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_038": {ID: "usr_038", InvestedAmount: 300.00, EarnedAmount: 3.00, EarningRate: 0.0010, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_039": {ID: "usr_039", InvestedAmount: 5100.00, EarnedAmount: 102.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_040": {ID: "usr_040", InvestedAmount: 2250.00, EarnedAmount: 33.75, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_041": {ID: "usr_041", InvestedAmount: 900.00, EarnedAmount: 10.80, EarningRate: 0.0012, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_042": {ID: "usr_042", InvestedAmount: 13500.00, EarnedAmount: 405.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_043": {ID: "usr_043", InvestedAmount: 4400.00, EarnedAmount: 79.20, EarningRate: 0.0018, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_044": {ID: "usr_044", InvestedAmount: 1850.00, EarnedAmount: 27.75, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_045": {ID: "usr_045", InvestedAmount: 7100.00, EarnedAmount: 177.50, EarningRate: 0.0025, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_046": {ID: "usr_046", InvestedAmount: 580.00, EarnedAmount: 6.38, EarningRate: 0.0011, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_047": {ID: "usr_047", InvestedAmount: 16500.00, EarnedAmount: 495.00, EarningRate: 0.0030, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_048": {ID: "usr_048", InvestedAmount: 2950.00, EarnedAmount: 44.25, EarningRate: 0.0015, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_049": {ID: "usr_049", InvestedAmount: 1300.00, EarnedAmount: 16.90, EarningRate: 0.0013, ExpiresAt: expiry, Stamp: dummyDataStamp},
	"usr_050": {ID: "usr_050", InvestedAmount: 6200.00, EarnedAmount: 124.00, EarningRate: 0.0020, ExpiresAt: expiry, Stamp: dummyDataStamp},
}

// Trying to figure out how to implement a worker that will run every 1 minute its work will include increasing the earned amount of every user by the earning rate to the invested amount
// + other operations that will signify the completeion of the cycle. this is done every 1 minute.
// this is done every 1 minute. The worker will run in the background and will not block the main thread. The worker will be started when the server starts and will be stopped when the server stops.

// Time to be used is the london time zone. The worker will run every 1 minute and will increase the earned amount of every user by the earning rate to the invested amount. The worker will also check if the user has expired and will remove the user from the storage if the user has expired. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount.
// It will also clear the jobs/map every 1 hour to fetch new data from the datbase and to update database will the new values of the last 1 hour because --
// i dont want to be querying the database every 1 minute because it will be expensive and will slow down the server. so i will be querying the database every 1 hour and will be updating the database every 1 hour. The worker will run every 1 minute and will increase the earned amount of every user by the earning rate to the invested amount. The worker will also check if the user has expired and will remove the user from the storage if the user has expired. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount. The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount.
// The worker will also check if the user has reached the maximum earning amount and will remove the user from the storage if the user has reached the maximum earning amount.

func StartWorker(ctx context.Context, londonLoc *time.Location, job *Storage) {
	tickerMinute := time.NewTicker(1 * ShortTime) // 1-minute ticker for minute work
	defer tickerMinute.Stop()

	hourlyTimer := time.NewTimer(timeUntilNextLongTime(time.Now()))
	defer hourlyTimer.Stop()

	var hourlyTicker *time.Ticker
	var hourlyTicks <-chan time.Time
	defer func() {
		if hourlyTicker != nil {
			hourlyTicker.Stop()
		}
	}()

	runJobs(ctx, time.Now().In(londonLoc), job)

	for {
		select {
		case <-ctx.Done():
			// Signal received: stop the worker cleanly
			log.Println("[Worker] Stop signal received. Exiting worker loop.")
			return

		case t := <-hourlyTimer.C:
			hourlyTicker = time.NewTicker(LongTime) // 1-hour ticker for hourly work
			hourlyTicks = hourlyTicker.C
			runJobs(ctx, t.In(londonLoc), job)

		case t := <-hourlyTicks:
			runJobs(ctx, t.In(londonLoc), job)

		case t := <-tickerMinute.C:
			londonTime := t.In(londonLoc)
			if isLongTimeBoundary(londonTime) {
				continue
			}
			runJobs(ctx, londonTime, job)
		}
	}
}

func timeUntilNextLongTime(now time.Time) time.Duration {
	return now.Truncate(LongTime).Add(LongTime).Sub(now)
}

func isLongTimeBoundary(t time.Time) bool {
	return t.Sub(t.Truncate(LongTime)) < ShortTime
}

func runJobs(ctx context.Context, londonTime time.Time, job *Storage) {
	job.runMu.Lock()
	defer job.runMu.Unlock()

	stamp := time.Now()
	job.setStamp(stamp)

	if !job.isInitialized() || isLongTimeBoundary(londonTime) {
		log.Printf("[1-HOUR JOB] Running at %s London time", londonTime.Format("15:04:05"))
		doHourlyWork(ctx, job)
	}

	// Run the 1-minute job every minute on the dot (e.g., 12:01:00, 12:02:00)
	log.Printf("[1-MIN JOB]  Running at %s London time", londonTime.Format("15:04:05"))
	doMinuteWork(ctx, job, stamp)
}

func doMinuteWork(ctx context.Context, job *Storage, stamp time.Time) {
	// Simulate work that can also be aborted early if ctx is cancelled mid-run
	select {
	case <-ctx.Done():
		log.Println("[1-MIN JOB]  Aborted mid-work due to shutdown!")
		return
	default: // Replace with your Storage map update logic
		job.IncreaseEarnedAmount(stamp)
		log.Printf("[1-MIN JOB] Finished at %s", stamp.Format("15:04:05.000"))
	}
}

func doHourlyWork(ctx context.Context, job *Storage) {
	// Replace with your 1-hour DB refresh / expired user cleanup logic
	users := make([]*UserDetails, 0, len(UserDetail))
	for _, user := range UserDetail {
		users = append(users, user)
	}
	job.BulkUpsert(users)
	log.Println("[1-HOUR JOB] Finished hourly cleanup/sync.")
	log.Printf("tasks Inside the map after hourly refetch: %d", len(job.users))
}
