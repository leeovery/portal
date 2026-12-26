package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

func TestTheHeaderNamesTheThreeOrders(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		for _, o := range orderNames {
			m := listModel(t, o.order, 120, 30, orderedSessions(), orderedCatalog())
			m.themeState.active = th
			header := m.sessionsHeader()
			if !strings.Contains(headerText(m), " by state  by group  most recent ") {
				t.Errorf("the header is %q, want all three orders", headerText(m))
			}
			before, _, _ := strings.Cut(header, " "+o.name+" ")
			chip := before[strings.LastIndex(before, "\x1b["):]
			if !strings.Contains(chip, tokenBgSeq(t, th.BgSelection)) || !strings.Contains(chip, tokenFgSeq(t, th.TextOnSelection)) {
				t.Errorf("%q is in use and not on the selection's colours: %q", o.name, escSeq(chip))
			}
			if got := strings.Count(header, tokenBgSeq(t, th.BgSelection)); got != 1 {
				t.Errorf("%d of the orders are chips, want the one in use", got)
			}
		}
	})
}

// A header row is the page's width at every width, and keeps the order in use
// where the three don't fit.
func TestTheHeaderAtEveryWidth(t *testing.T) {
	for width := 24; width <= 180; width++ {
		m := listModel(t, prefs.ModeMostRecent, width, 30, orderedSessions(), orderedCatalog())
		if got := lipgloss.Width(m.sessionsHeader()); got != m.contentWidth() {
			t.Errorf("at %d cells the header is %d wide, want %d", width, got, m.contentWidth())
		}
		if width >= 40 && !strings.Contains(headerText(m), " most recent ") {
			t.Errorf("at %d cells the header is %q, want the order in use", width, headerText(m))
		}
	}
}

func TestTheHeaderSaysWhatTheListShows(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(m *Model)
		want   string
	}{
		"a filter being typed":    {func(m *Model) { m.sessionList.filterTo("led", list.Filtering) }, "/ led"},
		"a filter applied":        {func(m *Model) { m.sessionList.filterTo("led", list.FilterApplied) }, "/ led"},
		"a pick":                  {func(m *Model) { m.multiSelectMode, m.selectedSessions = true, markedSet("draft", "hero") }, "2 selected"},
		"a pick's filter in hand": {func(m *Model) { m.multiSelectMode = true; m.sessionList.filterTo("led", list.Filtering) }, "/ led"},
		"windows opening":         {func(m *Model) { m.burstPending, m.burstDone, m.burstTotal = true, 1, 3 }, "Opening 1 of 3…"},
	} {
		t.Run(name, func(t *testing.T) {
			m := listModel(t, prefs.ModeByState, 120, 30, orderedSessions(), orderedCatalog())
			tt.change(&m)
			if got := headerText(m); !strings.Contains(got, tt.want) || strings.Contains(got, "by state") {
				t.Errorf("the header is %q, want %q in place of the orders", got, tt.want)
			}
		})
	}
}

// Text longer than the header has room for is cut in it, the box's cursor in
// view, and pushes nothing off the row.
func TestALongFilterFitsTheHeader(t *testing.T) {
	for _, state := range []list.FilterState{list.Filtering, list.FilterApplied} {
		for width := 24; width <= 120; width += 4 {
			m := listModel(t, prefs.ModeByState, width, 30, orderedSessions(), orderedCatalog())
			m.sessionList.filterTo(strings.Repeat("設計", 60)+"END", list.Filtering)
			m.sessionList.state = state
			if got := lipgloss.Width(m.sessionsHeader()); got != m.contentWidth() {
				t.Errorf("at %d cells the header is %d wide, want %d", width, got, m.contentWidth())
			}
			if state == list.Filtering && !strings.HasSuffix(strings.TrimRight(headerText(m), " "), "D") {
				t.Errorf("at %d cells the box shows %q, want what is being typed in view", width, headerText(m))
			}
		}
	}
}
