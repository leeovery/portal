package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

func drawnIn(t *testing.T, m Model, profile colorprofile.Profile) Model {
	t.Helper()
	return deliver(t, m, tea.ColorProfileMsg{Profile: profile})
}

// Where a theme's tint is too faint as the terminal draws it, the highlighted row has its
// bar beside the tint, before its box in a pick, in the list and a card.
func TestTheHighlightedRowHasItsBarWhereItsTintIsFaint(t *testing.T) {
	// textRow is the text of m's row that has text, as it is drawn.
	textRow := func(t *testing.T, m Model, text string) string {
		t.Helper()
		for line := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
			if strings.Contains(line, text) {
				return line
			}
		}
		t.Fatalf("no row has %q:\n%s", text, drawn(m))
		return ""
	}
	list := func(t *testing.T) Model {
		m := listModel(t, prefs.ModeByState, 120, 30, []Session{doing("alpha", agents.Shell, time.Hour), doing("bravo", agents.Shell, time.Hour)}, project.Catalog{})
		m.moveSessionCursor("alpha")
		return m
	}
	picked := func(t *testing.T) Model { m, _ := pressKeys(list(t), press('m')); return m }
	for name, tt := range map[string]struct {
		open                func(t *testing.T) Model
		text, barred, plain string
	}{
		"a session":           {list, "alpha", "▌ $ alpha", "    $ alpha"},
		"one picked":          {picked, "alpha", "▌■$ alpha", "■ $ alpha"},
		"one yet to be":       {func(t *testing.T) Model { m := picked(t); m.moveSessionCursor("bravo"); return m }, "bravo", "▌□$ bravo", "□ $ bravo"},
		"a heading":           {func(t *testing.T) Model { m := list(t); m.highlight(stateShell.line()); return m }, "SHELL", "▌ ▼ SHELL", "    ▼ SHELL"},
		"a group in its card": {func(t *testing.T) Model { return groupsStage().openGroups(t, "invoices") }, "~/code/harbour", "▌ harbour", "  harbour"},
	} {
		t.Run(name, func(t *testing.T) {
			m := tt.open(t)
			for _, slug := range theme.BuiltinSlugs() {
				th := themetest.Builtin(t, slug)
				for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
					m := drawnIn(t, m, profile)
					m.ApplyTheme(th)
					want := tt.plain
					if !th.TintTells(profile) {
						want = tt.barred
					}
					if row := textRow(t, m, tt.text); !strings.Contains(row, want) || want == tt.plain && strings.Contains(row, "▌") {
						t.Errorf("%s in %s: the row is %q, want %q", slug, profile, row, want)
					}
				}
			}
		})
	}

	t.Run("a theme in the card, which changes under it", func(t *testing.T) {
		m := drawnIn(t, themeStage{keys: theme.RawKeys{Theme: "nord"}}.open(t).Model, colorprofile.ANSI256)
		m, _ = pressKeys(m, press('t'))
		faint, clear := themetest.Builtin(t, "tokyo-night"), themetest.Builtin(t, "horizon")
		barred := func(m Model) bool { return strings.Contains(textRow(t, m, "nord "), selectorBar+" nord ") }
		for _, tt := range []struct {
			th   theme.Theme
			want bool
		}{{faint, true}, {clear, false}, {faint, true}} {
			m.ApplyTheme(tt.th)
			if got := barred(m); got != tt.want {
				t.Errorf("the card's row %q has its bar %v, want %v", textRow(t, m, "nord "), got, tt.want)
			}
		}
		if m = drawnIn(t, m, colorprofile.TrueColor); barred(m) {
			t.Errorf("told since of full colour, the card's row is %q, want no bar", textRow(t, m, "nord "))
		}
	})
}

// A terminal of full colour telling so changes nothing drawn, and is none of the user's
// doing, so what they press next means what it did.
func TestToldOfFullColourNothingChanges(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 30, orderedSessions(), orderedCatalog())
	told := drawnIn(t, m, colorprofile.TrueColor)
	if told.View().Content != m.View().Content {
		t.Errorf("the screen changed:\n%s\nwas\n%s", drawn(told), drawn(m))
	}
	if told.begun || told.keysRest() || len(told.pictures) != len(m.pictures) {
		t.Errorf("begun %v, its keys resting %v, %d pictures kept, want none of it", told.begun, told.keysRest(), len(told.pictures))
	}
}
