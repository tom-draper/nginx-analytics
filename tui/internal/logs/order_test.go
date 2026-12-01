package logs

import (
	"testing"
	"time"

	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/period"
)

func logAt(t time.Time) nginx.NGINXLog {
	return nginx.NGINXLog{IPAddress: "1.1.1.1", Timestamp: &t}
}

func timestamps(logs []nginx.NGINXLog) []time.Time {
	out := make([]time.Time, len(logs))
	for i, log := range logs {
		if log.Timestamp != nil {
			out[i] = *log.Timestamp
		}
	}
	return out
}

func assertChronological(t *testing.T, logs []nginx.NGINXLog) {
	t.Helper()
	ts := timestamps(logs)
	for i := 1; i < len(ts); i++ {
		if ts[i].Before(ts[i-1]) {
			t.Fatalf("logs not chronological at %d: %v before %v", i, ts[i], ts[i-1])
		}
	}
}

func TestSortByTimestampOrdersRotatedFiles(t *testing.T) {
	base := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	// Mimic directory read order: access.log (newest), access.log.1, access.log.2.gz (oldest).
	logs := []nginx.NGINXLog{
		logAt(base.Add(48 * time.Hour)), logAt(base.Add(49 * time.Hour)),
		logAt(base.Add(24 * time.Hour)), logAt(base.Add(25 * time.Hour)),
		{IPAddress: "2.2.2.2"},
		logAt(base), logAt(base.Add(time.Hour)),
	}
	SortByTimestamp(logs)
	if logs[0].Timestamp != nil {
		t.Fatalf("expected log without timestamp first")
	}
	assertChronological(t, logs[1:])
	if !logs[len(logs)-1].Timestamp.Equal(base.Add(49 * time.Hour)) {
		t.Fatalf("expected newest log last, got %v", logs[len(logs)-1].Timestamp)
	}
}

func TestMergeSortedAppendsNewerLogs(t *testing.T) {
	base := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	existing := []nginx.NGINXLog{logAt(base), logAt(base.Add(time.Minute))}
	merged := MergeSorted(existing, []nginx.NGINXLog{logAt(base.Add(3 * time.Minute)), logAt(base.Add(2 * time.Minute))})
	if len(merged) != 4 {
		t.Fatalf("expected 4 logs, got %d", len(merged))
	}
	assertChronological(t, merged)
}

func TestMergeSortedInterleavesOlderLogs(t *testing.T) {
	base := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	existing := []nginx.NGINXLog{logAt(base), logAt(base.Add(2 * time.Minute)), logAt(base.Add(4 * time.Minute))}
	merged := MergeSorted(existing, []nginx.NGINXLog{logAt(base.Add(3 * time.Minute)), logAt(base.Add(time.Minute))})
	if len(merged) != 5 {
		t.Fatalf("expected 5 logs, got %d", len(merged))
	}
	assertChronological(t, merged)
	if !existing[1].Timestamp.Equal(base.Add(2 * time.Minute)) {
		t.Fatalf("existing slice was modified")
	}
}

func TestTrimOldestKeepsNewest(t *testing.T) {
	base := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	logs := []nginx.NGINXLog{logAt(base), logAt(base.Add(time.Hour)), logAt(base.Add(2 * time.Hour))}
	trimmed := TrimOldest(logs, 2)
	if len(trimmed) != 2 || !trimmed[0].Timestamp.Equal(base.Add(time.Hour)) {
		t.Fatalf("expected two newest logs, got %v", timestamps(trimmed))
	}
	if got := TrimOldest(logs, 5); len(got) != 3 {
		t.Fatalf("expected no trimming under limit, got %d", len(got))
	}
}

func TestFilterSortedLogsMatchesFilterLogs(t *testing.T) {
	now := time.Now()
	var logs []nginx.NGINXLog
	logs = append(logs, nginx.NGINXLog{IPAddress: "no-time"})
	for _, age := range []time.Duration{40 * 24 * time.Hour, 8 * 24 * time.Hour, 3 * time.Hour, 30 * time.Minute, time.Minute} {
		ts := now.Add(-age)
		logs = append(logs, nginx.NGINXLog{Timestamp: &ts})
	}
	SortByTimestamp(logs)

	for _, p := range []period.Period{period.Period24Hours, period.Period1Week, period.Period30Days, period.PeriodAllTime} {
		want := FilterLogs(logs, p)
		got := FilterSortedLogs(logs, p)
		if len(got) != len(want) {
			t.Fatalf("%v: got %d logs, want %d", p, len(got), len(want))
		}
		for i := range got {
			if !got[i].Timestamp.Equal(*want[i].Timestamp) {
				t.Fatalf("%v: log %d differs", p, i)
			}
		}
	}
}
