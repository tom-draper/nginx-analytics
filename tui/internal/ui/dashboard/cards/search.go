package cards

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/tom-draper/nginx-analytics/tui/internal/ui/styles"
)

// SearchableCard is a selectable list card that narrows its rows by a typed query.
type SearchableCard interface {
	AppendSearch(text string)
	BackspaceSearch()
	// ClearSearch empties the query and reports whether it was non-empty.
	ClearSearch() bool
	SearchQuery() string
}

// filterBy returns the items whose text contains query, ignoring case.
func filterBy[T any](items []T, query string, text func(T) string) []T {
	if query == "" {
		return items
	}
	q := strings.ToLower(query)
	matches := make([]T, 0)
	for _, item := range items {
		if strings.Contains(strings.ToLower(text(item)), q) {
			matches = append(matches, item)
		}
	}
	return matches
}

func trimLastRune(s string) string {
	if s == "" {
		return s
	}
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

// withSearchLine renders the query above the list when a search is active,
// giving the list one line less. It shows a message when nothing matches.
func withSearchLine(query string, matches, width, height int, render func(height int) string) string {
	if query == "" || height < 2 {
		return render(height)
	}

	queryStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true)
	line := "/ " + query
	if lipgloss.Width(line) > width {
		runes := []rune(line)
		line = string(runes[max(len(runes)-width, 0):])
	}
	header := queryStyle.Render(line)

	if matches == 0 {
		faint := lipgloss.NewStyle().Foreground(styles.LightGray)
		body := faint.Render("No matches") + strings.Repeat("\n", height-2)
		return header + "\n" + body
	}
	return header + "\n" + render(height-1)
}
