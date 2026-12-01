package cards

import (
	"strings"
	"testing"

	"github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"
	"github.com/tom-draper/nginx-analytics/tui/internal/logs/period"
)

func searchLogs(paths ...string) []nginx.NGINXLog {
	status := 200
	logs := make([]nginx.NGINXLog, 0, len(paths))
	for _, path := range paths {
		logs = append(logs, nginx.NGINXLog{Method: "GET", Path: path, Referrer: path, Status: &status})
	}
	return logs
}

func TestEndpointsCardSearchNarrowsSelection(t *testing.T) {
	logs := searchLogs("/home", "/home", "/home", "/atlas/a", "/atlas/a", "/about", "/ATLAS/b")
	card := NewEndpointsCard(logs, period.Period30Days)
	card.EnterSelectMode()
	card.SelectDown()

	card.AppendSearch("at")
	card.AppendSearch("las")

	if card.selectedIndex != 0 {
		t.Fatalf("expected search to reset selection, got %d", card.selectedIndex)
	}
	if got := card.GetSelectedEndpoint().Path; got != "/atlas/a" {
		t.Fatalf("expected first match /atlas/a, got %s", got)
	}
	card.SelectDown()
	card.SelectDown()
	if got := card.GetSelectedEndpoint().Path; got != "/ATLAS/b" {
		t.Fatalf("expected case-insensitive match /ATLAS/b as last row, got %s", got)
	}

	rendered := card.RenderContent(40, 5)
	if !strings.Contains(rendered, "/ atlas") {
		t.Fatalf("expected query line, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "/home") {
		t.Fatalf("expected non-matching rows hidden, got:\n%s", rendered)
	}
	if lines := strings.Count(rendered, "\n") + 1; lines != 5 {
		t.Fatalf("expected 5 lines, got %d", lines)
	}

	card.BackspaceSearch()
	if card.SearchQuery() != "atla" {
		t.Fatalf("expected backspace to drop one character, got %q", card.SearchQuery())
	}
	if !card.ClearSearch() || card.ClearSearch() {
		t.Fatal("expected ClearSearch to report only a non-empty query")
	}
	if !card.IsInSelectMode() {
		t.Fatal("expected clearing the search to stay in select mode")
	}
}

func TestEndpointsCardSearchWithoutMatches(t *testing.T) {
	card := NewEndpointsCard(searchLogs("/home"), period.Period30Days)
	card.EnterSelectMode()
	card.AppendSearch("zzz")

	if card.HasSelection() || card.GetSelectedEndpoint() != nil {
		t.Fatal("expected no selection without matches")
	}
	if rendered := card.RenderContent(40, 4); !strings.Contains(rendered, "No matches") {
		t.Fatalf("expected no matches message, got:\n%s", rendered)
	}
}

func TestSearchClearedOnExitSelectMode(t *testing.T) {
	cards := []interface {
		SelectableCard
		SearchableCard
	}{
		NewEndpointsCard(searchLogs("/a"), period.Period30Days),
		NewReferrersCard(searchLogs("/a"), period.Period30Days),
		NewVersionCard(searchLogs("/v1/a"), period.Period30Days),
		NewDeviceCard(searchLogs("/a"), period.Period30Days),
	}
	for _, card := range cards {
		card.EnterSelectMode()
		card.AppendSearch("x")
		card.ExitSelectMode()
		if card.SearchQuery() != "" {
			t.Fatalf("%T kept query %q after exiting select mode", card, card.SearchQuery())
		}
	}
}

func TestReferrersCardSearchKeepsSelectionVisible(t *testing.T) {
	logs := searchLogs("https://a.example", "https://b.example", "https://c.example", "https://d.example", "https://e.example")
	card := NewReferrersCard(logs, period.Period30Days)
	card.EnterSelectMode()
	card.AppendSearch("example")
	for range 4 {
		card.SelectDown()
	}

	rendered := card.RenderContent(40, 3)
	if !strings.Contains(rendered, "e.example") {
		t.Fatalf("expected selected referrer visible, got:\n%s", rendered)
	}
	if got := card.GetSelectedReferrer().Referrer; got != "https://e.example" {
		t.Fatalf("expected e.example selected, got %s", got)
	}
}

func TestTrimLastRune(t *testing.T) {
	if got := trimLastRune("café"); got != "caf" {
		t.Fatalf("got %q", got)
	}
	if got := trimLastRune(""); got != "" {
		t.Fatalf("got %q", got)
	}
}
