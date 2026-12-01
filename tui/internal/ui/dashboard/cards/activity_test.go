package cards

import (
	"testing"
	"time"
)

func TestFillTimeRangeMatchesBucketsAcrossLocations(t *testing.T) {
	interval := time.Hour
	logTime := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	points := []point[int]{{timestamp: nearestBucket(logTime, interval), value: 7}}

	// The range comes from time.Now() and period.Start(), which use a
	// different location from the parsed log timestamps.
	zone := time.FixedZone("range", 0)
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, zone)
	end := time.Date(2026, 12, 1, 12, 0, 0, 0, zone)

	filled := fillTimeRange(points, start, end, 0, interval)
	total := 0
	for _, p := range filled {
		total += p.value
	}
	if len(filled) != 5 || total != 7 {
		t.Fatalf("got %d buckets with total %d, want 5 buckets with total 7", len(filled), total)
	}
}
