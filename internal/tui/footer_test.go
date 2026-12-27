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
		footer := renderSessionsFooter(sessionsFooterKeys(), referenceFooterWidth, th, false)
		for _, tok := range []theme.Token{th.AccentKey, th.TextMuted, th.Border} {
			if seq := tokenFgSeq(t, tok); !strings.Contains(footer, seq) {
				t.Errorf("footer missing %s %q", tok.Name, seq)
			}
		}
	})
}

func TestSessionsFooter_ColourlessDropsHueAndCanvas(t *testing.T) {
	footer := renderSessionsFooter(sessionsFooterKeys(), referenceFooterWidth, testDarkTheme(t), true)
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
		"by state":                 {func(*Model) {}, wantSessionsFooterCluster},
		"by group, on one in none": {func(m *Model) { m.sessionListMode = prefs.ModeByGroup }, "⏎ open   ␣ preview   s order   → fold   g groups   e edit project   n new   / find"},
		"nothing":                  {func(m *Model) { m.applySessions(nil) }, "n new   g groups   t theme   q quit"},
		"a filter open":            {func(m *Model) { m.sessionList.filterTo("a", list.Filtering) }, "⏎ open   ⇥ more keys   esc clear   ↑↓ move"},
		"a pick's filter open":     {func(m *Model) { m.multiSelectMode = true; m.sessionList.filterTo("a", list.Filtering) }, "⏎ browse   ↑↓ move   esc clear"},
		"no match":                 {func(m *Model) { m.sessionList.filterTo("zz", list.Filtering) }, "esc clear"},
		"none left of a filter":    {func(m *Model) { m.sessionList.filterTo("zz", list.FilterApplied) }, "/ type again   esc clear"},
		"none left, the preview": {func(m *Model) {
			m.sessionList.filterTo("zz", list.FilterApplied)
			m.history = newPreviewHistory(keymapParityHistory{})
			m.preview.open(true)
		}, "␣ close preview   / type again   esc close preview"},
		"none left, one group": {func(m *Model) {
			m.alone = groupAlone{on: true, name: "acme"}
			m.sessionList.filterTo("zz", list.FilterApplied)
		}, "/ type again   esc clear"},
		"none left, picking": {func(m *Model) { m.multiSelectMode = true; m.sessionList.filterTo("zz", list.FilterApplied) }, "⏎ open   esc cancel"},
		"a filter kept":      {func(m *Model) { m.sessionList.filterTo("a", list.FilterApplied) }, "⏎ open   ␣ preview   z snooze   / type again   esc clear   r rename   k kill   m pick several"},
		"picking":            {func(m *Model) { m.multiSelectMode = true }, "⏎ open   m pick   ␣ preview   ↑↓ move   esc cancel"},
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
	m.history = newPreviewHistory(keymapParityHistory{})
	return m
}

// acts reports whether key does anything of use to m: more than a box that says there
// is no session here.
func acts(m Model, key tea.KeyPressMsg) bool {
	was := drawn(m)
	after, cmd := pressKeys(m, key)
	is := drawn(after)
	_, whatever := pressKeys(m, press('x')) // An open preview is read again after any key.
	empty := m.previewForm() == previewNowhere && strings.Contains(is, previewNoSession)
	return cmd != nil && whatever == nil || after.Selected() != "" || is != was && !empty
}

// By group the footer names the keys that work on the line the cursor is on, as the
// keys themselves have it, and says what → would do there.
func TestSessionsFooter_ByGroupNamesWhatWorksOnTheLine(t *testing.T) {
	pressOf := func(key string) tea.KeyPressMsg {
		switch key {
		case "⏎":
			return keyEnter
		case "→":
			return keyRight
		case previewKeyGlyph:
			return keySpaceMsg()
		}
		return press([]rune(key)[0])
	}
	acme, asleep := lineID{lineGroup, "acme"}, lineID{lineAsleep, "acme"}
	for name, tt := range map[string]struct {
		line         lineID
		folded, open bool
		fold         string
	}{
		"a group's heading":              {line: acme, fold: "fold"},
		"a folded group's":               {line: acme, folded: true, fold: "open group"},
		"the heading over those in none": {line: lineID{lineGroup, ""}, fold: "fold"},
		"a group's asleep sessions":      {line: asleep, fold: "open asleep"},
		"those, listed":                  {line: asleep, open: true, fold: "fold asleep"},
		"a session":                      {line: lineID{lineSession, "alpha"}, fold: "fold"},
		"an asleep session":              {line: lineID{lineSession, "bravo"}, open: true, fold: "fold"},
		"a session in no group":          {line: lineID{lineSession, "spare"}, fold: "fold"},
	} {
		for shown, opens := range map[string]bool{"": false, ", the preview open": true} {
			t.Run(name+shown, func(t *testing.T) {
				m := foldedList(t, 173)
				m.changeFolds(func(f folds) folds { return f.withFolded("acme", tt.folded).withAsleepOpen("acme", tt.open) })
				m.rebuildSessionList()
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
					if e.Key == "→" && e.Action != tt.fold {
						t.Errorf("→ is called %q, want %q", e.Action, tt.fold)
					}
				}
				for _, key := range groupedFooterKeys {
					if acts(m, pressOf(key)) && !slices.Contains(named, key) {
						t.Errorf("it names %q, and not %s, which works there", named, key)
					}
				}
				if first := map[bool]string{true: "⏎", false: "→"}[tt.line.kind == lineSession]; named[0] != first {
					t.Errorf("it leads with %s, want %s", named[0], first)
				}
				opened, _ := pressKeys(m, keyRight)
				if more := len(opened.sessionList.VisibleItems()) > len(m.sessionList.VisibleItems()); more != strings.HasPrefix(tt.fold, "open") {
					t.Errorf("→, called %q, listed more: %v", tt.fold, more)
				}
			})
		}
	}
}

func TestSessionsFooter_OnAFoldedLine(t *testing.T) {
	for _, tt := range []struct {
		name   string
		width  int
		line   lineID
		change func(*Model)
		want   string
	}{
		{"a heading", 108, lineID{lineGroup, "acme"}, func(*Model) {}, "→ fold   s order   g groups   h hide   n new   / find"},
		{"a heading, on a phone", 73, lineID{lineGroup, "acme"}, func(*Model) {}, "→ fold   s order   g groups   h hide   n new   / find"},
		{"no group's heading", 108, lineID{lineGroup, ""}, func(*Model) {}, "→ fold   s order   g groups   n new   / find"},
		{"those asleep", 73, lineID{lineAsleep, "acme"}, func(*Model) {}, "→ open asleep   s order   g groups   h hide   n new   / find"},
		{"the preview open", 108, lineID{lineAsleep, "acme"}, func(m *Model) { m.preview.open(true) }, "→ open asleep   ␣ close preview   s order   g groups   h hide   n new   / find"},
		{"in a pick", 108, lineID{lineGroup, "acme"}, func(m *Model) { m.multiSelectMode = true }, "→ fold   ⏎ open   ↑↓ move   esc cancel"},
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

// No footer names a key on a session it is of no use to: z on one asleep, nor, on one on
// its way out, what only says so. What follows closes up.
func TestSessionsFooter_NamesNoKeyOfNoUseOnTheSession(t *testing.T) {
	const open, snooze, rename, kill, between = "⏎ open", "z snooze", "r rename", "k kill", "  "
	keys := map[string]tea.KeyPressMsg{open: keyEnter, snooze: press('z'), rename: press('r'), kill: press('k')}
	sessions := map[string]struct {
		name  string
		fate  fate
		noUse []string
	}{
		"asleep":             {"bravo", stays, []string{snooze}},
		"on its way asleep":  {"spare", sleeps, []string{open, snooze}},
		"on its way out":     {"spare", dies, []string{open, snooze, rename, kill}},
		"only being renamed": {"spare", stays, nil},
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
			footer = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(footer), "   ", between), "⏎ attach", open)
			return m, strings.Split(footer, between)
		}
		for being, session := range sessions {
			t.Run(name+", "+being, func(t *testing.T) {
				_, awake := on(t, "alpha", stays)
				if !slices.Contains(awake, open) || !slices.Contains(awake, snooze) {
					t.Fatalf("on one awake the footer names %q", awake)
				}
				m, named := on(t, session.name, session.fate)
				want := slices.DeleteFunc(slices.Clone(awake), func(hint string) bool { return slices.Contains(session.noUse, hint) })
				if len(named) < len(want) || !slices.Equal(named[:len(want)], want) || tt.wide && len(named) != len(want) {
					t.Errorf("the footer goes from %q to %q, want %q", awake, named, want)
				}
				for hint, key := range keys {
					after, _ := pressKeys(m, key)
					does := after.Selected() != "" || after.modal != modalNone || len(after.acts) != len(m.acts)
					if slices.Contains(named, hint) && !does {
						t.Errorf("it names %q, which only says %q", hint, after.flashText)
					}
				}
			})
		}
	}
}

// With the box open and nothing typed the cursor may still be on a line that is no
// session's, which Enter opens nothing from, as it does from a session on its way out.
func TestSessionsFooter_TheBoxNamesOpenOnlyOnASession(t *testing.T) {
	for _, tt := range []struct {
		line lineID
		want string
	}{
		{lineID{lineGroup, "acme"}, "⇥ more keys   esc clear   ↑↓ move"},
		{lineID{lineAsleep, "acme"}, "⇥ more keys   esc clear   ↑↓ move"},
		{lineID{lineSession, "alpha"}, "⏎ open   ⇥ more keys   esc clear   ↑↓ move"},
		{lineID{lineSession, "spare"}, "⇥ more keys   esc clear   ↑↓ move"},
	} {
		m := foldedList(t, 108)
		m.acts = []*sessionAct{{session: Session{Name: "spare"}, fate: dies}}
		m.highlight(tt.line)
		m, _ = pressKeys(m, keySlash)
		if m.highlighted() == nil || idOf(m.highlighted()) != tt.line || !m.sessionList.SettingFilter() {
			t.Fatalf("the box open, the cursor is on %v, want %v", m.highlighted(), tt.line)
		}
		if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); got != tt.want {
			t.Errorf("on %v the footer names %q, want %q", tt.line, got, tt.want)
		}
		if entered, _ := pressKeys(m, keyEnter); (entered.Selected() != "") != strings.HasPrefix(tt.want, "⏎") {
			t.Errorf("on %v Enter opens %q", tt.line, entered.Selected())
		}
	}
}

// On a phone the box still names the way out of it to the keys, and the matches it
// is left for what is most wanted of one.
func TestSessionsFooter_FindingOnAPhoneKeepsWhatMattersMost(t *testing.T) {
	for _, tt := range []struct {
		width int
		state list.FilterState
		want  string
	}{
		{73, list.Filtering, "⏎ open   ⇥ more keys   esc clear   ↑↓ move"},
		{50, list.Filtering, "⏎ open   ⇥ more keys   esc clear"},
		{73, list.FilterApplied, "⏎ open   ␣ preview   z snooze   / type again   esc clear"},
		{50, list.FilterApplied, "⏎ open   ␣ preview   z snooze"},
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
	for key, want := range map[rune]modalState{'r': modalRename, 'k': modalKillConfirm} {
		if asked, _ := pressKeys(m, press(key)); asked.modal != want {
			t.Errorf("%c opened modal %v, want %v", key, asked.modal, want)
		}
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
		footer := renderSessionsFooter(sessionsKeymap(), referenceFooterWidth, th, false)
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

	if got := lipgloss.Height(renderSessionsFooter(nil, w, testDarkTheme(t), false)); footerRows != 2 || got != footerRows {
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
