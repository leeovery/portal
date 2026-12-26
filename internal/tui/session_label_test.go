package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/leeovery/portal/internal/prefs"
)

func rowNames(items []list.Item) []string {
	var names []string
	for _, si := range sessionsAmong(items) {
		names = append(names, si.Session.Name)
	}
	return names
}

func TestFilterMatchesLabels(t *testing.T) {
	sessions := []Session{
		{Name: "api-x7Kd9a", Label: "checkout flow"},
		{Name: "web-Qm3pLz"},
	}
	for _, tc := range []struct{ query, want string }{
		{"checkout", "api-x7Kd9a"},
		{"x7Kd9a", "api-x7Kd9a"},
		{"Qm3pLz", "web-Qm3pLz"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			m := newRebuildTestModel(t, prefs.ModeByState, sessions, nil)
			m.rebuildSessionList()

			m.sessionList.filterTo(tc.query, list.FilterApplied)

			if got := rowNames(m.sessionList.VisibleItems()); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("filter %q left %v, want [%s]", tc.query, got, tc.want)
			}
		})
	}
}

func TestSearchMatchesLabels(t *testing.T) {
	sessions := []Session{
		{Name: "api-x7Kd9a", Label: "checkout flow"},
		{Name: "web-Qm3pLz", Label: "landing page"},
		{Name: "checkout-Hq7wNe"},
	}

	m := ingestLanding(t, Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, Search: &SearchForm{Term: "checkout"}}), sessions, nil)

	if got, want := rowNames(m.sessionList.VisibleItems()), []string{"api-x7Kd9a", "checkout-Hq7wNe"}; !slices.Equal(got, want) {
		t.Errorf("search narrowed to %v, want %v", got, want)
	}
}

func TestPreviewHeaderShowsTheLabel(t *testing.T) {
	long := strings.Repeat("checkout flow ", 10)
	sessions := []Session{{Name: "api-x7Kd9a", Label: long}, {Name: "web-Qm3pLz", Label: "landing page"}}
	history := historyFor(t, "hi", sessions)
	m := openPreviewOn(t, modelWithSeams(t, sessions, history))

	header := previewHeaderLine(t, m)

	if !strings.Contains(header, "checkout flow checkout") || !strings.Contains(header, "…") {
		t.Errorf("preview header = %q, want the label cut to fit", header)
	}
	if strings.Contains(header, "api-x7Kd9a") {
		t.Errorf("preview header = %q, want the label, not the name", header)
	}
	if w := lipgloss.Width(header); w > 80 {
		t.Errorf("preview header is %d cells, wider than the 80-cell screen", w)
	}
	if got := historyCalls(history); !slices.Equal(got, []string{"api-x7Kd9a"}) {
		t.Errorf("history read for %v, want the session's name", got)
	}

	updated, step := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	updated, read := asModel(t, updated).Update(step())
	m = landRead(t, asModel(t, updated), read)
	if header := previewHeaderLine(t, m); !strings.Contains(header, "landing page") {
		t.Errorf("stepped preview header = %q, want the next session's label", header)
	}
	if got := historyCalls(history); !slices.Equal(got, []string{"api-x7Kd9a", "web-Qm3pLz"}) {
		t.Errorf("history read for %v, want each session's name", got)
	}
}

func previewHeaderLine(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
		if strings.Contains(line, previewMarker) {
			return line
		}
	}
	t.Fatalf("no preview header in:\n%s", ansi.Strip(m.View().Content))
	return ""
}
