package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
)

// One band at a time: why nothing opened, then a flash, then the terminal
// Portal can't open windows in, then that there are no groups to go by.
func TestTheOneBandOfTheSessionsPage(t *testing.T) {
	const flash = `session "alpha" no longer exists`
	unsupported := func(m *Model) {
		m.detectIdentity, m.detectResolution, m.detectResolved = appleTerminalIdentity(), spawn.ResolutionUnsupported, true
	}
	picking := func(m *Model) { m.multiSelectMode, m.selectedSessions = true, markedSet("portal-abc") }
	flashed := func(m *Model) { m.setFlash(flash) }
	aborted := func(m *Model) { m.raiseAbortBanner(spawn.PreflightResult{Gone: []string{"portal-def"}}) }

	for name, tt := range map[string]struct {
		has  []func(*Model)
		want string
	}{
		"no groups":                               {nil, noGroupsSignpostText},
		"an unsupported terminal over no groups":  {[]func(*Model){unsupported}, "⚠ unsupported terminal — Apple Terminal · com.apple.Terminal see docs"},
		"a flash over an unsupported terminal":    {[]func(*Model){unsupported, flashed}, "⚠ " + flash},
		"why nothing opened over a flash":         {[]func(*Model){unsupported, picking, flashed, aborted}, "⚠ " + (spawn.PreflightResult{Gone: []string{"portal-def"}}).Message() + " esc dismiss"},
		"neither standing band as several picked": {[]func(*Model){unsupported, picking}, ""},
		"a flash as several are picked":           {[]func(*Model){picking, flashed}, "⚠ " + flash},
		"no groups where no terminal was told": {
			[]func(*Model){unsupported, func(m *Model) { m.detectIdentity = spawn.Identity{} }}, noGroupsSignpostText,
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := byGroupWithoutGroups(t)
			m.termWidth = 120
			for _, has := range tt.has {
				has(&m)
			}
			if got := strings.Join(strings.Fields(bandText(m)), " "); got != tt.want {
				t.Errorf("the band reads %q, want %q", got, tt.want)
			}
		})
	}
}

// A terminal's name too long for the row is cut, its docs always there, and
// with no colour the band says the same.
func TestTheUnsupportedBandIsOneRow(t *testing.T) {
	id := spawn.Identity{Name: "Apple Terminal", BundleID: "com.apple.Terminal"}
	for width := 30; width <= 160; width++ {
		band := renderUnsupportedBand(id, width, testDarkTheme(t), false)
		if lipgloss.Height(band) != 1 || lipgloss.Width(band) != width {
			t.Fatalf("at %d cells the band is %d by %d", width, lipgloss.Width(band), lipgloss.Height(band))
		}
		if text := ansi.Strip(band); !strings.Contains(text, unsupportedDocsHint) || !strings.Contains(text, flashWarningGlyph) {
			t.Errorf("at %d cells the band reads %q, want its glyph and its docs", width, text)
		}
		if colourless := renderUnsupportedBand(id, width, theme.Theme{}, true); ansi.Strip(colourless) != ansi.Strip(band) {
			t.Errorf("at %d cells the band without colour reads %q, want %q", width, ansi.Strip(colourless), ansi.Strip(band))
		}
	}
}
