package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

func enterNoMatches(t *testing.T, th theme.Theme, query string) Model {
	t.Helper()
	m := filteringTestModel(t, th)
	m = pressSlash(t, m)
	m = typeKeys(t, m, query)
	if m.sessionList.FilterState() != list.Filtering {
		t.Fatalf("precondition: filter state = %v, want Filtering (input-active)", m.sessionList.FilterState())
	}
	if got := len(m.sessionList.VisibleItems()); got != 0 {
		t.Fatalf("precondition: %d visible items for query %q, want 0 (no matches)", got, query)
	}
	return m
}

func TestNoMatches_RendersGlyphMessageHint(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		m := enterNoMatches(t, th, "zzqx")
		vis := ansi.Strip(m.View().Content)

		for _, want := range []string{
			noMatchesGlyph,
			`No sessions match "zzqx"`,
			"to widen the search",
			"esc to clear",
		} {
			if !strings.Contains(vis, want) {
				t.Errorf("[%v] no-matches body missing %q:\n%s", themeLabel(th), want, vis)
			}
		}
		if strings.Contains(vis, "backspace to widen") {
			t.Errorf("[%v] widen hint must use the ⌫ glyph, not the word 'backspace':\n%s", themeLabel(th), vis)
		}
	}
}

func TestNoMatches_InterpolatesQueryVerbatimWithLiteralQuotes(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "qz - x")
	vis := ansi.Strip(m.View().Content)

	want := `No sessions match "qz - x"`
	if !strings.Contains(vis, want) {
		t.Errorf("no-matches message did not interpolate the query verbatim with literal quotes; want %q:\n%s", want, vis)
	}

	embed := formatNoMatchesMessage(`say "hi"`)
	if w := `No sessions match "say "hi""`; embed != w {
		t.Errorf("embedded-quote query not interpolated verbatim; got %q, want %q (literal quotes, not %%q)", embed, w)
	}
	if strings.Contains(embed, `\"`) {
		t.Errorf("embedded-quote message appears to use %%q escaping (found \\\"); want literal straight quotes: %q", embed)
	}
}

func TestNoMatches_FooterStaysInputActiveForm(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "zzqx")
	vis := ansi.Strip(m.View().Content)

	for _, want := range []string{"esc clear", "? help"} {
		if !strings.Contains(vis, want) {
			t.Errorf("no-matches footer missing input-active entry %q:\n%s", want, vis)
		}
	}
	if strings.Contains(vis, "browse") {
		t.Errorf("no-matches footer names no key to browse with (no results to browse):\n%s", vis)
	}
	if strings.Contains(vis, "move") || strings.Contains(vis, "open") {
		t.Errorf("no-matches footer must NOT be the list-active footer:\n%s", vis)
	}
	if strings.Contains(vis, "order") {
		t.Errorf("no-matches footer must replace the standard footer (found 'order'):\n%s", vis)
	}
}

func TestNoMatches_DoesNotRenderWhenResultsExist(t *testing.T) {
	m := filteringTestModel(t, testDarkTheme(t))
	m = pressSlash(t, m)
	m = typeKeys(t, m, "fen")
	if got := len(m.sessionList.VisibleItems()); got == 0 {
		t.Fatalf("precondition: query %q matched zero sessions, want >0", "fen")
	}
	vis := ansi.Strip(m.View().Content)

	if strings.Contains(vis, noMatchesGlyph) || strings.Contains(vis, "No sessions match") {
		t.Errorf("no-matches state rendered while results exist:\n%s", vis)
	}
	if !strings.Contains(vis, "fen") {
		t.Errorf("expected matching session rows in the body:\n%s", vis)
	}
}

func TestNoMatches_NotRenderedWithoutActiveQuery(t *testing.T) {
	m := filteringTestModel(t, testDarkTheme(t))
	m.applySessions(nil)
	if m.sessionList.FilterState() != list.Unfiltered {
		t.Fatalf("precondition: filter state = %v, want Unfiltered", m.sessionList.FilterState())
	}
	vis := ansi.Strip(m.View().Content)

	if strings.Contains(vis, noMatchesGlyph) || strings.Contains(vis, "No sessions match") {
		t.Errorf("no-matches state must NOT render without an active query (empty-sessions is a distinct state):\n%s", vis)
	}
}

func TestNoMatches_OnlyRendersWithActiveNonEmptyQueryAndZeroItems(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "zzqx")
	if !m.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=true for active non-empty query with zero items")
	}

	withResults := filteringTestModel(t, testDarkTheme(t))
	withResults = pressSlash(t, withResults)
	withResults = typeKeys(t, withResults, "fen")
	if withResults.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=false when the query matches results")
	}

	empty := filteringTestModel(t, testDarkTheme(t))
	empty.applySessions(nil)
	if empty.sessionListNoMatches() {
		t.Errorf("expected sessionListNoMatches()=false without an active query (empty-sessions, not no-matches)")
	}
}

func TestNoMatches_ColourRoles(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		body := renderNoMatchesBody("zzqx", noMatchesHint, filteringReskinWidth, 20, th, false)

		if seq := tokenFgSeq(t, th.TextFaint); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches glyph missing text.faint SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
		if seq := tokenFgSeq(t, th.TextPrimary); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches message missing text.primary SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
		if seq := tokenFgSeq(t, th.TextMuted); !strings.Contains(body, seq) {
			t.Errorf("[%v] no-matches hint missing text.muted SGR %q:\n%s", themeLabel(th), seq, escSeq(body))
		}
	}
}

func TestNoMatches_QueryWhittledToEmptyExitsState(t *testing.T) {
	m := enterNoMatches(t, testDarkTheme(t), "z")
	if !m.sessionListNoMatches() {
		t.Fatalf("precondition: expected no-matches state for query %q", "z")
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	out := updated.(Model)
	if out.sessionListNoMatches() {
		t.Errorf("query whittled to empty must exit the no-matches state; filter value = %q", out.sessionList.FilterValue())
	}
}

// takesTheMatch is each way a filter whose keys are the list's loses its last match.
var takesTheMatch = map[string]func(p *runningPicker){
	"a kill": func(p *runningPicker) { p.press(killKeys...) },
	"a snooze": func(p *runningPicker) {
		p.sessionSnoozer = &snoozerStub{ended: func(name string) { _ = p.KillSession(name) }}
		p.press(keyRune('z'))
	},
	"a rename":           func(p *runningPicker) { p.press(keyRune('r'), keyBackspace, keyEnter) },
	"a change elsewhere": func(p *runningPicker) { p.relisted(p.sessions[1:]) },
}

// ledgerFound has the picker found by the one session it matches, the keys the list's,
// then lose it by lose.
func ledgerFound(t *testing.T, lose func(p *runningPicker), test func(t *testing.T, p *runningPicker)) {
	t.Helper()
	sessions := []Session{{Name: "notes-a1", Label: "ledger"}, {Name: "bravo"}, {Name: "carol"}}
	running(t, prefs.ModeByState, sessions, nil, func(t *testing.T, p *runningPicker) {
		p.moveTo(t, "bravo")
		p.filter("ledger")
		if got := p.cursorOn(); got != "notes-a1" || p.sessionList.SettingFilter() {
			t.Fatalf("setup: the cursor on %q, the box open %v; want notes-a1 and the keys the list's", got, p.sessionList.SettingFilter())
		}
		lose(p)
		p.settle()
		if !p.sessionListNoMatches() {
			t.Fatalf("setup: %q still match", visibleSessionNames(p.Model))
		}
		test(t, p)
	})
}

func TestAFilterThatLosesItsLastMatchKeepsTheListsKeys(t *testing.T) {
	for name, lose := range takesTheMatch {
		t.Run(name, func(t *testing.T) {
			ledgerFound(t, lose, func(t *testing.T, p *runningPicker) {
				if m, cmd := pressKeys(p.Model, keyRune('q')); !quits(cmd) {
					t.Errorf("q didn't quit, the filter reading %q", m.sessionList.FilterValue())
				}
				view := strings.Join(screen(p.Model), "\n")
				for _, want := range []string{`No sessions match "ledger"`, "/ to type again · esc to clear"} {
					if !strings.Contains(view, want) {
						t.Errorf("the screen doesn't say %q:\n%s", want, view)
					}
				}
				if got, want := footerOf(p.Model), "/ type again   esc clear"; !strings.HasPrefix(strings.TrimSpace(got), want+"  ") {
					t.Errorf("the footer names %q, want %q", got, want)
				}

				m, _ := pressKeys(p.Model, keyEsc)
				back := "bravo" // Which it began on.
				if name == "a rename" {
					back = "notes-a1"
				}
				if got := selectedSessionName(t, m); m.finding() || got != back {
					t.Errorf("Esc leaves it finding %v, on %q; want the list, on %s", m.finding(), got, back)
				}
				if m, _ = pressKeys(p.Model, keyRune('/'), keyRune('q')); m.sessionList.FilterValue() != "ledgerq" {
					t.Errorf("/ then q has the filter read %q, want the q after what was typed", m.sessionList.FilterValue())
				}
				if m, _ = pressKeys(p.Model, keyRune('n')); m.modal != modalNewSession {
					t.Errorf("n opened %v, want the new-session card", m.modal)
				}
				if m, _ = pressKeys(p.Model, keyRune('?')); m.modal != modalHelp {
					t.Errorf("? opened %v, want help", m.modal)
				}
			})
		})
	}
}

// A key that needs a session does nothing there, nor does one no filter leaves anything to
// do: h, s, g and →.
func TestAFilterThatLostItsLastMatchHasNothingToActOn(t *testing.T) {
	m := foldedList(t, 160)
	m.sessionList.filterTo("alpha", list.FilterApplied)
	for _, key := range []tea.KeyPressMsg{keyEnter, spaceKey, press('z'), press('r'), press('k'), press('e'), press('m')} {
		if !acts(m, key) {
			t.Fatalf("setup: %s does nothing on a match", key)
		}
	}
	m = listed(t, m, m.sessions[1:])
	if !m.sessionListNoMatches() {
		t.Fatal("setup: something matches")
	}
	for _, key := range []tea.KeyPressMsg{keyEnter, spaceKey, press('z'), press('r'), press('k'), press('e'), press('m'), press('h'), press('s'), press('g'), keyRight, keyUp, keyDown} {
		if after, _ := pressKeys(m, key); acts(m, key) || after.multiSelectMode || after.modal != modalNone {
			t.Errorf("%s does something with nothing found", key)
		}
	}
}

// A match that comes back is highlighted by none of the user's doing, so the keys rest.
func TestAMatchThatComesBackIsHighlighted(t *testing.T) {
	sessions := workingSessions(5)
	p := watchedList(t, sessions...)
	p.Model, _ = pressKeys(p.Model, keySlash, press('3'), keyTab)
	p.Model = listed(t, p.Model, without(sessions, "s03"))
	*p.now = p.now.Add(time.Minute)
	p.Model = listed(t, p.Model, sessions)
	requireCursorRow(t, p.Model, "s03")
	requireKeysRest(t, p.Model)
	*p.now = p.now.Add(moveSettle)
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "s03" {
		t.Errorf("a moment later Enter opened %q, want s03", m.Selected())
	}
}

// Esc is for the pick, so nothing says it clears the filter.
func TestAPickWhoseFilterLostItsLastMatch(t *testing.T) {
	sessions := workingSessions(3)
	p := watchedList(t, sessions...)
	p.Model, _ = pressKeys(p.Model, press('m'), keySlash, press('1'), keyEnter)
	p.Model = listed(t, p.Model, without(sessions, "s01"))
	view := strings.Join(screen(p.Model), "\n")
	if !strings.Contains(view, noMatchesPickHint) || strings.Contains(view, "to clear") {
		t.Errorf("want the screen to say %q and no more:\n%s", noMatchesPickHint, view)
	}
	if m, _ := pressKeys(p.Model, keySlash); !m.sessionList.SettingFilter() {
		t.Error("/ didn't open the box again")
	}
	if m, _ := pressKeys(p.Model, keyEsc); m.multiSelectMode || !m.finding() {
		t.Errorf("Esc leaves it picking %v, finding %v; want the filter alone", m.multiSelectMode, m.finding())
	}
}

// Taking away a filter that has lost its last match goes back to the match the user left
// the highlight on, wherever they put it there from, if that is on the list still.
func TestAFilterThatLostItsLastMatchGoesBackToTheMatchTheUserLeft(t *testing.T) {
	arrowedInTheBox := []tea.KeyPressMsg{keyDown, keyTab}
	arrowedAfterTab := []tea.KeyPressMsg{keyTab, keyDown}
	unlabelled := func(names ...string) func([]Session) []Session {
		return func(sessions []Session) []Session {
			sessions = slices.Clone(sessions)
			for i := range sessions {
				if slices.Contains(names, sessions[i].Name) {
					sessions[i].Label = ""
				}
			}
			return sessions
		}
	}
	ended := func(names ...string) func([]Session) []Session {
		return func(sessions []Session) []Session {
			return slices.DeleteFunc(slices.Clone(sessions), func(s Session) bool { return slices.Contains(names, s.Name) })
		}
	}
	all := []string{"s01", "s02", "s03"}
	for name, tt := range map[string]struct {
		keys  []tea.KeyPressMsg
		lose  []func([]Session) []Session
		then  []tea.KeyPressMsg
		to    string
		rests bool
	}{
		"arrowed in the box":                     {arrowedInTheBox, []func([]Session) []Session{unlabelled(all...)}, nil, "s02", false},
		"arrowed after tab":                      {arrowedAfterTab, []func([]Session) []Session{unlabelled(all...)}, nil, "s02", false},
		"taken there by a snooze":                {[]tea.KeyPressMsg{keyTab, press('z')}, []func([]Session) []Session{unlabelled(all...)}, nil, "s02", false},
		"arrowed nowhere, where tab left it":     {[]tea.KeyPressMsg{keyTab}, []func([]Session) []Session{unlabelled(all...)}, nil, "s01", false},
		"its box opened again":                   {arrowedAfterTab, []func([]Session) []Session{unlabelled(all...)}, []tea.KeyPressMsg{keySlash}, "s02", false},
		"the one arrowed to losing it first":     {arrowedAfterTab, []func([]Session) []Session{unlabelled("s02"), unlabelled(all...)}, nil, "s02", false},
		"the one arrowed to ended":               {arrowedAfterTab, []func([]Session) []Session{ended("s02"), unlabelled(all...)}, nil, "s04", true},
		"every one ended, arrowed to in the box": {arrowedInTheBox, []func([]Session) []Session{ended(all...)}, nil, "s04", true},
	} {
		t.Run(name, func(t *testing.T) {
			sessions := workingSessions(6)
			for i := range sessions[1:4] {
				sessions[i+1].Label = "ledger " + sessions[i+1].Name
			}
			p := watchedList(t, sessions...)
			p.sessionSnoozer = &snoozerStub{}
			p.moveSessionCursor("s04")
			p.Model, _ = pressKeys(p.Model, slices.Concat([]tea.KeyPressMsg{keySlash, press('l'), press('e'), press('d')}, tt.keys)...)
			for _, lose := range tt.lose {
				sessions = lose(sessions)
				p.Model = listed(t, p.Model, sessions)
			}
			if !p.sessionListNoMatches() {
				t.Fatal("setup: something matches")
			}
			*p.now = p.now.Add(time.Minute)
			m, _ := pressKeys(p.Model, append(tt.then, keyEsc)...)
			if got := selectedSessionName(t, m); got != tt.to {
				t.Errorf("esc went back to %s, want %s", got, tt.to)
			}
			if m.keysRest() != tt.rests {
				t.Errorf("the keys rest: %v, want %v", m.keysRest(), tt.rests)
			}
		})
	}
}
