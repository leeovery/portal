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
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

const referenceFooterWidth = 120

func footerVisible(s string) string {
	return ansi.Strip(s)
}

func TestSessionsFooter_TokenColours(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		footer := renderSessionsFooter(hintsOf(sessionsFooterKeys()), th.Border, referenceFooterWidth, th, false)
		for _, tok := range []theme.Token{th.AccentKey, th.TextMuted, th.Border} {
			if seq := tokenFgSeq(t, tok); !strings.Contains(footer, seq) {
				t.Errorf("footer missing %s %q", tok.Name, seq)
			}
		}
		if got := inkedAs(t, footer, th.AccentPrimary); got != "?" {
			t.Errorf("%q is in accent.primary, want the help key alone", got)
		}
		if strings.Contains(footer, "\x1b[1;") {
			t.Errorf("the footer has something bold: %q", escSeq(footer))
		}
	})
}

func TestSessionsFooter_ColourlessDropsHueAndCanvas(t *testing.T) {
	footer := renderSessionsFooter(hintsOf(sessionsFooterKeys()), testDarkTheme(t).Border, referenceFooterWidth, testDarkTheme(t), true)
	if !strings.Contains(footerVisible(footer), wantSessionsFooterCluster) {
		t.Errorf("colourless footer reads %q, want the same keys", footerVisible(footer))
	}
	if frameHasAnyForegroundSGR(t, footer) || frameHasAnyBackgroundSGR(t, footer) {
		t.Errorf("colourless footer carries colour: %q", escSeq(footer))
	}
}

// What the footer names of each view of the page.
func TestSessionsFooter_NamesTheKeysOfWhatIsShown(t *testing.T) {
	at := func(t *testing.T, change func(m *Model)) string {
		t.Helper()
		m := listModel(t, prefs.ModeByState, 160, 30, pointerSessions("alpha", "bravo"), project.Catalog{})
		change(&m)
		cluster, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m)))
		return cluster
	}
	for name, tt := range map[string]struct {
		change func(m *Model)
		want   string
	}{
		"by state": {func(*Model) {}, wantSessionsFooterCluster},
		"by group, on a heading": {func(m *Model) {
			m.sessionListMode = prefs.ModeByGroup
			m.rebuildSessionList()
			m.highlight(groupLine(""))
		}, "⏎ fold · / filter · s switch view · n new · t theme · g groups"},
		"most recent":          {func(m *Model) { m.sessionListMode = prefs.ModeMostRecent }, wantSessionsFooterCluster},
		"all":                  {func(m *Model) { m.sessionListMode = prefs.ModeAll }, wantSessionsFooterCluster},
		"nothing":              {func(m *Model) { m.applySessions(nil) }, "n new · g groups · t theme · q quit"},
		"a filter open":        {func(m *Model) { m.sessionList.filterTo("a", list.Filtering) }, "type to filter · ↵ / ↓ browse results · esc clear"},
		"a pick's filter open": {func(m *Model) { m.multiSelectMode = true; m.sessionList.filterTo("a", list.Filtering) }, "type to filter · ↵ / ↓ browse results · esc clear"},
		"no match":             {func(m *Model) { m.sessionList.filterTo("zz", list.Filtering) }, "type to filter · esc clear"},
		"opened on no match":   {func(m *Model) { m.sessionList.filterTo("zz", list.FilterApplied) }, "type to filter · esc clear"},
		"a filter kept":        {func(m *Model) { m.sessionList.filterTo("a", list.FilterApplied) }, "↵ attach · ↑↓ navigate · esc clear filter · z snooze"},
		"a filter kept, the preview beside": {func(m *Model) {
			m.sessionList.filterTo("a", list.FilterApplied)
			m.history = newPreviewHistory(keymapParityHistory{})
			m.preview.open(true)
		}, "↵ attach · ↑↓ navigate · esc close preview · z snooze"},
		"picking": {func(m *Model) { m.multiSelectMode = true }, "⏎ open · m toggle · ␣ preview · esc cancel · ↑↓ navigate"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := at(t, tt.change); got != tt.want {
				t.Errorf("the footer names %q, want %q", got, tt.want)
			}
		})
	}
}

// foldedList is by group: acme, with alpha awake and bravo asleep, and spare, in no
// group. Every key has all it needs to act.
func foldedList(t *testing.T, w int) Model {
	t.Helper()
	const folder = "/code/acme"
	m := listModel(t, prefs.ModeByGroup, w, 30, []Session{{Name: "alpha", Project: folder}, {Name: "bravo", Project: folder, Asleep: true}, {Name: "spare"}}, project.Catalog{
		Projects: []project.Project{{Path: folder, Name: "api", Group: "acme"}},
		Groups:   []project.Group{{Name: "acme"}},
	})
	m.groupEditor, m.projectStore = &groupHiderStub{}, stubProjectStore{}
	m.projectEditor, m.aliasEditor = &stubProjectEditor{}, &stubAliasEditor{}
	m.sessionSnoozer, m.sessionKiller, m.sessionLabeller, m.sessionCreator = &snoozerStub{}, &killerStub{}, &recordingLabeller{}, quietCreator{}
	m.sessionRestorer = &restorerStub{}
	m.history, m.themeState.source = newPreviewHistory(keymapParityHistory{}), themesIn(t, t.TempDir())
	return m
}

// acts reports whether key does anything of use to m.
func acts(m Model, key tea.KeyPressMsg) bool {
	was := drawn(m)
	after, cmd := pressKeys(m, key)
	is := drawn(after)
	_, whatever := pressKeys(m, press('x')) // An open preview is read again after any key.
	return cmd != nil && whatever == nil || after.Selected() != "" || is != was
}

// The footer names the keys that work on the line the cursor is on, as the keys
// themselves have it, and says what ⏎ would do there.
func TestSessionsFooter_NamesWhatWorksOnTheLine(t *testing.T) {
	pressOf := func(key string) tea.KeyPressMsg {
		switch key {
		case openKeyGlyph:
			return keyEnter
		case previewKeyGlyph:
			return keySpaceMsg()
		}
		return press([]rune(key)[0])
	}
	acme, asleep := groupLine("acme"), stateAsleep.line()
	for name, tt := range map[string]struct {
		order  prefs.SessionListMode
		line   lineID
		folded bool
		enter  string
	}{
		"a group's heading":              {prefs.ModeByGroup, acme, false, "fold"},
		"a folded group's":               {prefs.ModeByGroup, acme, true, "unfold"},
		"the heading over those in none": {prefs.ModeByGroup, groupLine(""), false, "fold"},
		"a state's":                      {prefs.ModeByState, asleep, false, "fold"},
		"a folded state's":               {prefs.ModeByState, asleep, true, "unfold"},
		"a session":                      {prefs.ModeByGroup, lineID{lineSession, "alpha"}, false, "attach"},
		"an asleep session":              {prefs.ModeByGroup, lineID{lineSession, "bravo"}, false, "attach"},
		"a session in no group":          {prefs.ModeByGroup, lineID{lineSession, "spare"}, false, "attach"},
	} {
		for shown, opens := range map[string]bool{"": false, ", the preview open": true} {
			t.Run(name+shown, func(t *testing.T) {
				m := foldedList(t, 173)
				m.sessionListMode = tt.order
				m.rebuildSessionList()
				if tt.line.kind != lineSession {
					m.setFolded(tt.line, tt.folded)
				}
				if opens {
					m.preview.open(true)
				}
				if !m.highlight(tt.line) {
					t.Fatalf("there is no such line:\n%s", drawn(m))
				}
				m, _ = pressKeys(m, press('x')) // Its preview, open, is read.

				var named []string
				for _, e := range m.footerEntries() {
					named = append(named, e.Key)
					if !acts(m, pressOf(e.Key)) {
						t.Errorf("it names %s %s, which does nothing there", e.Key, e.Action)
					}
					if e.Key == "⏎" && e.Action != tt.enter {
						t.Errorf("⏎ is called %q, want %q", e.Action, tt.enter)
					}
				}
				keys := groupedFooterKeys
				if tt.order == prefs.ModeByState {
					keys = footerKeys
				}
				onHeading := tt.line.kind != lineSession
				for _, key := range keys {
					if onHeading && key == previewKeyGlyph {
						continue // It folds, as ⏎ is said to.
					}
					// m there begins a pick, marking nothing.
					if key != "m" && acts(m, pressOf(key)) && !slices.Contains(named, key) {
						t.Errorf("it names %q, and not %s, which works there", named, key)
					}
				}
				if named[0] != "⏎" {
					t.Errorf("it leads with %s, want ⏎", named[0])
				}
			})
		}
	}
}

func TestSessionsFooter_OnAHeading(t *testing.T) {
	byState := func(m *Model) { m.sessionListMode = prefs.ModeByState; m.rebuildSessionList() }
	hides := func(m *Model) { m.catalog = m.catalog.GroupHidden("acme", true); m.rebuildSessionList() }
	for _, tt := range []struct {
		name   string
		width  int
		line   lineID
		change func(*Model)
		want   string
	}{
		{"a group's", 108, groupLine("acme"), func(*Model) {}, "⏎ fold · / filter · s switch view · n new · t theme · g groups · h hide"},
		{"on a phone", 73, groupLine("acme"), func(*Model) {}, "⏎ fold · / filter · s switch view · n new · t theme · …"},
		{"no group's", 108, groupLine(""), func(*Model) {}, "⏎ fold · / filter · s switch view · n new · t theme · g groups"},
		{"folded", 108, groupLine("acme"), func(m *Model) { m.setFolded(groupLine("acme"), true) }, "⏎ unfold · / filter · s switch view · n new · t theme · g groups · h hide"},
		{"a state's", 108, stateAsleep.line(), byState, "⏎ fold · / filter · s switch view · n new · t theme · g groups"},
		{"the preview open", 108, groupLine("acme"), func(m *Model) { m.preview.open(true) }, "⏎ fold · / filter · s switch view · n new · t theme · g groups · h hide"},
		{"in a pick", 108, groupLine("acme"), func(m *Model) { m.multiSelectMode = true }, "⏎ open · esc cancel · ↑↓ navigate"},
		{"a hidden group's", 108, groupLine("acme"), hides, "⏎ unfold · h show · / filter · s switch view · n new · t theme · g groups"},
		{"a hidden group's, on a phone", 73, groupLine("acme"), hides, "⏎ unfold · h show · / filter · s switch view · n new · …"},
		{"a hidden group's, open", 108, groupLine("acme"), func(m *Model) {
			hides(m)
			m.setFolded(groupLine("acme"), false)
		}, "⏎ fold · h show · / filter · s switch view · n new · t theme · g groups"},
		{"a session of a hidden group", 173, lineID{lineSession, "alpha"}, func(m *Model) {
			hides(m)
			m.setFolded(groupLine("acme"), false)
		}, "⏎ attach · / filter · ␣ preview · s switch view · n new · t theme · m multi · e set group · g groups · h show · z snooze"},
		{"in no group, another hidden", 108, groupLine(""), hides, "⏎ fold · / filter · s switch view · n new · t theme · g groups"},
		{"every group hidden by state, the preview open", 108, lineID{}, func(m *Model) {
			m.preview.open(true)
			m.sessions = without(m.sessions, "spare")
			hides(m)
			byState(m)
		}, "/ filter · ␣ close preview · s switch view · n new · t theme · g groups"},
		{"in a pick, the preview open", 108, groupLine("acme"), func(m *Model) { m.multiSelectMode = true; m.preview.open(true) }, "⏎ open · esc close preview · ↑↓ navigate"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := foldedList(t, tt.width)
			tt.change(&m)
			m.highlight(tt.line)
			if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); got != tt.want {
				t.Errorf("the footer names %q, want %q", got, tt.want)
			}
		})
	}
}

// No footer names a key on a session it is of no use to, as on one on its way out what only
// says so, and what follows closes up. z is called what it does there.
func TestSessionsFooter_NamesNoKeyOfNoUseOnTheSession(t *testing.T) {
	const open, snooze, wake, between = "⏎ attach", "z snooze", "z wake", "  "
	keys := map[string]tea.KeyPressMsg{open: keyEnter, snooze: press('z'), wake: press('z')}
	sessions := map[string]struct {
		name  string
		fate  fate
		noUse []string
		z     string
	}{
		"asleep":             {"bravo", stays, nil, wake},
		"on its way asleep":  {"spare", sleeps, []string{open, snooze}, ""},
		"waking":             {"spare", wakes, []string{snooze}, ""},
		"on its way out":     {"spare", dies, []string{open, snooze}, ""},
		"only being renamed": {"spare", stays, nil, snooze},
	}
	for name, tt := range map[string]struct {
		width int
		shown func(m *Model)
		wide  bool
	}{
		"by state":              {173, func(m *Model) { m.sessionListMode = prefs.ModeByState }, true},
		"by state, on a phone":  {73, func(m *Model) { m.sessionListMode = prefs.ModeByState }, false},
		"most recent":           {173, func(m *Model) { m.sessionListMode = prefs.ModeMostRecent }, true},
		"beside the preview":    {173, func(m *Model) { m.sessionListMode = prefs.ModeByState; m.preview.open(true) }, true},
		"found":                 {173, func(m *Model) { m.sessionList.filterTo("a", list.FilterApplied) }, true},
		"found, on a phone":     {73, func(m *Model) { m.sessionList.filterTo("a", list.FilterApplied) }, false},
		"over the whole screen": {73, func(m *Model) { m.sessionListMode = prefs.ModeByState; m.preview.open(true) }, true},
	} {
		on := func(t *testing.T, session string, going fate) (Model, []string) {
			t.Helper()
			m := foldedList(t, tt.width)
			tt.shown(&m)
			m.rebuildSessionList()
			m.acts = []*sessionAct{{underWay: underWay{act: act{what: "spare"}, ended: make(chan struct{})}, session: Session{Name: "spare"}, fate: going}}
			if !m.highlight(lineID{lineSession, session}) {
				t.Fatalf("%s isn't listed:\n%s", session, drawn(m))
			}
			m, _ = pressKeys(m, press('x')) // Its preview, open, is read.
			rows := screen(m)
			footer := strings.TrimSuffix(strings.TrimRight(rows[len(rows)-1], " "), wantFooterHelpAnchor)
			footer = strings.TrimSuffix(strings.ReplaceAll(strings.TrimSpace(footer), footerEntrySeparator, between), between+"…")
			footer = strings.ReplaceAll(footer, foundKeyGlyph, openKeyGlyph)
			return m, strings.Split(footer, between)
		}
		for being, session := range sessions {
			t.Run(name+", "+being, func(t *testing.T) {
				_, awake := on(t, "alpha", stays)
				if !slices.Contains(awake, open) || tt.wide && !slices.Contains(awake, snooze) {
					t.Fatalf("on one awake the footer names %q", awake)
				}
				m, named := on(t, session.name, session.fate)
				want := slices.DeleteFunc(slices.Clone(awake), func(hint string) bool { return slices.Contains(session.noUse, hint) })
				if i := slices.Index(want, snooze); i >= 0 {
					want[i] = session.z
				}
				if len(named) < len(want) || !slices.Equal(named[:len(want)], want) || tt.wide && len(named) != len(want) {
					t.Errorf("the footer goes from %q to %q, want %q", awake, named, want)
				}
				for hint, key := range keys {
					after, _ := pressKeys(m, key)
					does := after.Selected() != "" || after.opening.name != "" || after.modal != modalNone || len(after.acts) != len(m.acts)
					if slices.Contains(named, hint) && !does {
						t.Errorf("it names %q, which only says %q", hint, after.flashText)
					}
				}
			})
		}
	}
}

// On a phone the box still names the way out of it, and the matches it is left for what
// is most wanted of one.
func TestSessionsFooter_FindingOnAPhoneKeepsWhatMattersMost(t *testing.T) {
	for _, tt := range []struct {
		width int
		state list.FilterState
		want  string
	}{
		{73, list.Filtering, "type to filter · ↵ / ↓ browse results · esc clear"},
		{50, list.Filtering, "type to filter · esc clear · …"},
		{73, list.FilterApplied, "↵ attach · ↑↓ navigate · esc clear filter · z snooze"},
		{50, list.FilterApplied, "↵ attach · esc clear filter · …"},
	} {
		m := listModel(t, prefs.ModeByState, tt.width, 30, pointerSessions("alpha", "bravo"), project.Catalog{})
		m.sessionList.filterTo("a", tt.state)
		if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); got != tt.want {
			t.Errorf("%d cells wide, %v, the footer names %q, want %q", tt.width, tt.state, got, tt.want)
		}
	}
}

// What the box's footer says of ⇥ and what the footer it leads to says of the rest
// is what they do.
func TestFinding_TheKeysItsFootersNameWork(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 73, 36, stepSessions("alpha", "bravo", "charlie"), project.Catalog{})
	snoozer := &snoozerStub{}
	m.sessionSnoozer, m.sessionKiller, m.sessionLabeller = snoozer, &killerStub{}, &recordingLabeller{}
	m.history = newPreviewHistory(keymapParityHistory{})
	m, _ = pressKeys(m, keySlash, press('b'), press('r'), press('z'), keyBackspace)
	if asked := snoozer.snoozed(m); len(asked) != 0 || m.sessionList.query() != "br" {
		t.Fatalf("typed in the box, z snoozed %q, the box holding %q", asked, m.sessionList.query())
	}

	m, _ = pressKeys(m, keyTab)

	if again, _ := pressKeys(m, keySlash, press('a')); again.sessionList.query() != "bra" || !again.sessionList.SettingFilter() {
		t.Errorf("/ then a has the box hold %q, open %v; want bra typed on", again.sessionList.query(), again.sessionList.SettingFilter())
	}
	if shown, _ := pressKeys(m, keySpaceMsg()); shown.preview.session != "bravo" || !previewing(shown) {
		t.Errorf("␣ previews %q, want bravo", shown.preview.session)
	}
	if asked, _ := pressKeys(m, press('r')); asked.modal != modalRename {
		t.Errorf("r opened modal %v, want the rename", asked.modal)
	}
	if killed, _ := pressKeys(m, press('k')); len(killed.acts) != 1 || killed.acts[0].session.Name != "bravo" {
		t.Errorf("k has %d things under way, want bravo killed", len(killed.acts))
	}
	if cleared, cmd := pressKeys(m, keyEsc); cleared.finding() || quits(cmd) {
		t.Error("esc left the matches up, or the picker")
	}
	m, _ = pressKeys(m, press('z'))
	if asked := snoozer.snoozed(m); !slices.Equal(asked, []string{"bravo"}) {
		t.Errorf("z snoozed %q, want bravo", asked)
	}
}

func TestSessionsFooter_PaintsCanvasNoEdgeBleed(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		footer := renderSessionsFooter(hintsOf(sessionsKeymap()), th.Border, referenceFooterWidth, th, false)
		if seq := canvasSeq(t, th); !strings.Contains(footer, seq) {
			t.Errorf("footer does not paint the canvas background sequence %q:\n%s", seq, footer)
		}
	}
}

func TestSessionsFooterHeight_SubtractedFromListBudget(t *testing.T) {
	const w, h = 120, 24
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	m.termWidth = w
	m.termHeight = h
	m.applySessions(sessions)

	if got := lipgloss.Height(renderSessionsFooter(nil, testDarkTheme(t).Border, w, testDarkTheme(t), false)); footerRows != 2 || got != footerRows {
		t.Errorf("the footer is %d rows and %d are reserved, want 2 (its rule and one row of keys)", got, footerRows)
	}

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("composed Sessions view height = %d, want <= %d (footer folded into budget)", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("filled frame height = %d, want exactly %d", got, h)
	}
}

func TestSessionsFooterHeight_CountedAtEverySizeApplySite(t *testing.T) {
	const w, h = 120, 20
	var sessions []Session
	for i := range 60 {
		sessions = append(sessions, Session{Name: nameN(i)})
	}

	m := New(fakeLister{}, WithCanvasMode(theme.MemberDark))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = updated.(Model)
	m.applySessions(sessions)

	if got := lipgloss.Height(m.viewSessionList()); got > h {
		t.Errorf("after resize+rebuild composed view height = %d, want <= %d", got, h)
	}
	if got := lipgloss.Height(m.View().Content); got != h {
		t.Errorf("after resize+rebuild filled frame height = %d, want exactly %d", got, h)
	}
}

func TestSessionsFooter_OmittedKeysStillDispatchable(t *testing.T) {
	t.Run("k still opens the kill confirm modal", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m.sessionKiller = keymapParityKiller{}
		updated, _ := m.updateSessionList(tea.KeyPressMsg{Code: 'k', Text: "k"})
		if updated.(Model).modal != modalKillConfirm {
			t.Errorf("k must still open the kill modal after the footer swap")
		}
	})
	t.Run("r still opens the rename modal", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		m.sessionLabeller = keymapParityLabeller{}
		updated, _ := m.updateSessionList(tea.KeyPressMsg{Code: 'r', Text: "r"})
		if updated.(Model).modal != modalRename {
			t.Errorf("r must still open the rename modal after the footer swap")
		}
	})
	t.Run("q still quits", func(t *testing.T) {
		m := NewModelWithSessions([]Session{{Name: "alpha"}})
		_, cmd := m.updateSessionList(tea.KeyPressMsg{Code: 'q', Text: "q"})
		if cmd == nil {
			t.Fatalf("q must still produce a quit cmd after the footer swap")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("q must still quit after the footer swap")
		}
	})
}
