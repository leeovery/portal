package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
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

// Amber is for what warns. What informs, or names what the list is showing, has the
// primary accent's bar and the selection's tint, and 1.1.5's two rows with colours of
// their own keep them, on the canvas with no bar.
func TestEachBandIsInTheColoursOfItsKind(t *testing.T) {
	th := testDarkTheme(t)
	on := func(fg, bg theme.Token) string {
		return lipgloss.NewStyle().Foreground(fg.Color()).Background(bg.Color()).Render("x")
	}
	in := func(fg, bg theme.Token) string { return strings.TrimSuffix(on(fg, bg), "x\x1b[m") }
	informs := []string{in(th.AccentPrimary, th.BgSelection) + noticeBarGlyph, in(th.TextOnSelection, th.BgSelection)}
	warns := []string{in(th.AccentAttention, th.BgAttention) + noticeBarGlyph, in(th.TextOnAttention, th.BgAttention) + flashWarningGlyph}
	flat := func(set func(*Model)) func(t *testing.T) Model {
		return func(t *testing.T) Model {
			m := resizedTo(t, NewModelWithSessions(workingSessions(3)), 120, 40)
			set(&m)
			return m
		}
	}
	for name, tt := range map[string]struct {
		m    func(t *testing.T) Model
		says string
		in   []string
		bare bool
	}{
		"no groups yet": {m: func(t *testing.T) Model { return resizedTo(t, byGroupWithoutGroups(t), 120, 40) }, says: noGroupsSignpostText, in: informs},
		"one group shown alone": {
			m:    func(t *testing.T) Model { return groupsStage().alone(t, "queue", "harbour") },
			says: "Showing harbour only.", in: informs,
		},
		"the restart": {m: func(t *testing.T) Model {
			m, _ := stoppedList(t, prefs.ModeByState, 120, 40, restartedAt(testNow), ran("idler", agents.Waiting, time.Hour))
			return m
		}, says: "This Mac restarted", in: informs},
		"one opening":        {m: flat(func(m *Model) { m.opening.name, m.opening.said = "s00", true }), says: "Opening s00…", in: informs},
		"what is under way":  {m: flat(func(m *Model) { m.setInfoFlash(noticeOf("", "s00", " is being killed.")) }), says: "s00 is being killed.", in: informs},
		"a flash":            {m: flat(func(m *Model) { m.setFlash("a flash") }), says: "a flash", in: warns},
		"a failure":          {m: flat(func(m *Model) { m.failures.add(errors.New("a failure")) }), says: "a failure", in: warns},
		"a start-up warning": {m: flat(func(m *Model) { m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"a warning"}}} }), says: "a warning", in: warns},
		"a session gone in a pick": {
			m: flat(func(m *Model) {
				m.multiSelectMode, m.selectedSessions = true, markedSet("s00")
				m.raiseAbortBanner(spawn.PreflightResult{Gone: []string{"s01"}})
			}),
			says: "is gone — nothing opened",
			in:   []string{in(th.StateDestructive, th.Canvas) + flashWarningGlyph, in(th.StateDestructive, th.Canvas) + "'s01' is gone", in(th.TextMuted, th.Canvas) + escDismissHint},
			bare: true,
		},
		"an unsupported terminal": {
			m: func(t *testing.T) Model {
				return resizedTo(t, unsupportedResolvedModel(t, appleTerminalIdentity()), 120, 40)
			},
			says: "unsupported terminal — Apple Terminal",
			in: []string{
				in(th.AccentAttention, th.Canvas) + flashWarningGlyph, in(th.AccentAttention, th.Canvas) + unsupportedLabel, in(th.TextMuted, th.Canvas) + " — Apple Terminal",
				headerStyle(th.AccentKey, th, false).Hyperlink(unsupportedDocsURL).Render(unsupportedDocsHint),
			},
			bare: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := tt.m(t)
			m.themeState.active = th
			band := m.renderActiveNoticeBand()
			if !strings.Contains(ansi.Strip(band), tt.says) {
				t.Fatalf("the band says %q, want %q", ansi.Strip(band), tt.says)
			}
			for _, want := range tt.in {
				if !strings.Contains(band, want) {
					t.Errorf("the band holds no %q:\n%q", want, band)
				}
			}
			if barred := strings.Contains(band, noticeBarGlyph); barred == tt.bare {
				t.Errorf("the band has a bar %v, want %v", barred, !tt.bare)
			}
		})
	}
}
