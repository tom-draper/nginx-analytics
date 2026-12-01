package plot

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/user"
)

func TestUserMicroHistogramFromLogsMatchesEvents(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for trial := range 200 {
		n := rng.IntN(300)
		spread := []time.Duration{0, time.Second, time.Hour, 30 * 24 * time.Hour}[trial%4]
		logs := make([]nginx.NGINXLog, n)
		for i := range logs {
			logs[i] = nginx.NGINXLog{
				IPAddress: fmt.Sprintf("10.0.0.%d", rng.IntN(20)),
				UserAgent: fmt.Sprintf("agent-%d", rng.IntN(3)),
			}
			if rng.IntN(10) > 0 {
				ts := base
				if spread > 0 {
					ts = base.Add(time.Duration(rng.Int64N(int64(spread))))
				}
				logs[i].Timestamp = &ts
			}
		}

		for _, buckets := range []int{0, 1, 50, 64, 80} {
			users := map[user.ID]struct{}{}
			var events []UserEvent
			for _, log := range logs {
				id := user.UserID(log)
				users[id] = struct{}{}
				if log.Timestamp != nil {
					events = append(events, UserEvent{Timestamp: *log.Timestamp, UserID: id})
				}
			}
			want := NewUserMicroHistogram(events, buckets)

			got, count := NewUserMicroHistogramFromLogs(logs, buckets)
			if count != len(users) {
				t.Fatalf("trial %d buckets %d: count = %d, want %d", trial, buckets, count, len(users))
			}
			if !slices.Equal(got.histogram, want.histogram) {
				t.Fatalf("trial %d buckets %d: histogram = %v, want %v", trial, buckets, got.histogram, want.histogram)
			}
		}
	}
}
