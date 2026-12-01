package logs

import (
	"slices"
	"sort"

	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/period"
)

// compareTimestamp orders logs oldest first. Logs without a timestamp sort
// before all others so period filters can skip them as a prefix.
func compareTimestamp(a, b nginx.NGINXLog) int {
	switch {
	case a.Timestamp == nil && b.Timestamp == nil:
		return 0
	case a.Timestamp == nil:
		return -1
	case b.Timestamp == nil:
		return 1
	}
	return a.Timestamp.Compare(*b.Timestamp)
}

// SortByTimestamp sorts logs chronologically, oldest first. Log files are
// read in name order (access.log, access.log.1, access.log.2.gz, ...), which
// is not chronological, so everything that assumes ordering relies on this.
func SortByTimestamp(logs []nginx.NGINXLog) {
	slices.SortStableFunc(logs, compareTimestamp)
}

// MergeSorted adds incoming logs to chronologically sorted existing logs and
// returns the sorted result. It never reorders elements of existing in place,
// so slices previously taken from it stay valid.
func MergeSorted(existing, incoming []nginx.NGINXLog) []nginx.NGINXLog {
	if len(incoming) == 0 {
		return existing
	}
	SortByTimestamp(incoming)
	if len(existing) == 0 || compareTimestamp(existing[len(existing)-1], incoming[0]) <= 0 {
		return append(existing, incoming...)
	}

	merged := make([]nginx.NGINXLog, 0, len(existing)+len(incoming))
	i, j := 0, 0
	for i < len(existing) && j < len(incoming) {
		if compareTimestamp(incoming[j], existing[i]) < 0 {
			merged = append(merged, incoming[j])
			j++
		} else {
			merged = append(merged, existing[i])
			i++
		}
	}
	merged = append(merged, existing[i:]...)
	return append(merged, incoming[j:]...)
}

// TrimOldest drops the oldest logs from sorted logs so at most limit remain.
// The result is copied so the dropped entries can be garbage collected.
func TrimOldest(logs []nginx.NGINXLog, limit int) []nginx.NGINXLog {
	if limit <= 0 || len(logs) <= limit {
		return logs
	}
	return slices.Clone(logs[len(logs)-limit:])
}

// FilterSortedLogs returns the logs within the period from chronologically
// sorted logs. It matches FilterLogs but returns a subslice rather than a copy.
func FilterSortedLogs(logs []nginx.NGINXLog, p period.Period) []nginx.NGINXLog {
	start := p.Start()
	i := sort.Search(len(logs), func(i int) bool {
		t := logs[i].Timestamp
		return t != nil && t.After(start)
	})
	return logs[i:]
}
