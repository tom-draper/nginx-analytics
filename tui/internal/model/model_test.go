package model

import (
	"fmt"
	"testing"
	"time"

	parse "github.com/tom-draper/nginx-analytics/agent/pkg/logs"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/period"
	c "github.com/tom-draper/nginx-analytics/tui/internal/ui/dashboard/cards"
)

// Run with -race: card updates happen concurrently.
func TestUpdateCardDataConcurrently(t *testing.T) {
	now := time.Now()
	agents := []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Safari/604.1",
		"curl/8.0",
	}
	logs := make([]nginx.NGINXLog, 2000)
	for i := range logs {
		ts := now.Add(-time.Duration(len(logs)-i) * time.Minute)
		status := []int{200, 304, 404, 500}[i%4]
		size := i
		logs[i] = nginx.NGINXLog{
			IPAddress:    fmt.Sprintf("10.0.0.%d", i%50),
			Timestamp:    &ts,
			Method:       "GET",
			Path:         fmt.Sprintf("/p/%d", i%20),
			HTTPVersion:  "HTTP/1.1",
			Status:       &status,
			ResponseSize: &size,
			Referrer:     "-",
			UserAgent:    agents[i%len(agents)],
		}
	}

	dm := &DataManager{logs: logs}
	cardMap := NewCardFactory().CreateCards(logs, period.Period24Hours, parse.LogSizes{}, "", "")
	cards := make([]c.Card, 0, len(cardMap))
	for _, card := range cardMap {
		cards = append(cards, *card)
	}
	dm.collectCalculatableCards(cards)
	if len(dm.calculatable) == 0 {
		t.Fatal("no calculatable cards")
	}

	for _, p := range []period.Period{period.Period1Hour, period.Period24Hours, period.PeriodAllTime} {
		dm.updateCardData(dm.getCurrentLogs(p), p)
	}
}
