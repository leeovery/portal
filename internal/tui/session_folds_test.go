package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

// foldKeeper records what is folded each time it is kept.
type foldKeeper struct {
	was  prefs.Folds
	kept []prefs.Folds
	err  error
}

func (k *foldKeeper) ChangeFolds(change func(prefs.Folds) prefs.Folds) error {
	k.was = change(k.was)
	k.kept = append(k.kept, k.was)
	return k.err
}

var (
	keyH = tea.KeyPressMsg{Code: 'h', Text: "h"}
	keyG = tea.KeyPressMsg{Code: 'g', Text: "g"}
)

func byGroupModel(t *testing.T, hidden ...string) (Model, *foldKeeper, *groupHiderStub) {
	t.Helper()
	m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), orderedCatalog(hidden...))
	keeper, hider := &foldKeeper{}, &groupHiderStub{}
	m.foldPersister, m.groupEditor, m.projectStore = keeper, hider, stubProjectStore{}
	return m, keeper, hider
}

func requireOn(t *testing.T, m Model, want lineID) {
	t.Helper()
	if got := idOf(m.sessionList.SelectedItem()); got != want {
		t.Errorf("the cursor is on %+v, want %+v", got, want)
	}
}

// folding is m with Enter pressed on heading.
func folding(t *testing.T, m Model, heading lineID) Model {
	t.Helper()
	if !m.highlight(heading) {
		t.Fatalf("no heading %v in %q", heading, itemsOf(m.sessionList.Items()))
	}
	m, _ = pressKeys(m, keyEnter)
	return m
}

// headingRow is the text of heading's row.
func headingRow(t *testing.T, m Model, heading lineID) string {
	t.Helper()
	if !m.highlight(heading) {
		t.Fatalf("no heading %v in\n%s", heading, listText(m))
	}
	for line := range strings.SplitSeq(listText(m), "\n") {
		if strings.HasPrefix(line, selectorBar) {
			return strings.Replace(line, selectorBar, " ", 1)
		}
	}
	t.Fatalf("the highlight is off the list:\n%s", listText(m))
	return ""
}

const wholeByGroup = "[acme] banner dock hero ledger schema [Lumen] chart mast [] draft scratch wedge"

// By state and by group fold alike: Enter, Space or a tap on a heading, the highlight staying on
// it, and the fold kept.
func TestAHeadingFoldsAndOpens(t *testing.T) {
	const byState = "banner draft schema chart ledger hero scratch dock mast wedge"
	for name, tt := range map[string]struct {
		order       prefs.SessionListMode
		on          lineID
		text        string
		whole, want string
		kept        prefs.Folds
	}{
		"a group's": {
			prefs.ModeByGroup, groupLine("acme"), "ACME", wholeByGroup, "[acme 5] [Lumen] chart mast [] draft scratch wedge", prefs.Folds{Folded: []string{"acme"}},
		},
		"the one over those in none": {
			prefs.ModeByGroup, groupLine(""), "NO GROUP", wholeByGroup, "[acme] banner dock hero ledger schema [Lumen] chart mast [ 3]", prefs.Folds{Folded: []string{""}},
		},
		"a state's": {
			prefs.ModeByState, stateWorking.line(), "WORKING", byState, "banner draft schema [working 2] hero scratch dock mast wedge", prefs.Folds{States: []string{"working"}},
		},
		"those not answering": {
			prefs.ModeByState, stateNotAnswering.line(), "NOT ANSWERING", byState, "banner draft schema chart ledger hero scratch dock mast [not answering 1]", prefs.Folds{States: []string{"not answering"}},
		},
	} {
		for by, press := range map[string]func(*testing.T, Model) Model{
			"enter": func(t *testing.T, m Model) Model { return folding(t, m, tt.on) },
			"space": func(t *testing.T, m Model) Model {
				m.highlight(tt.on)
				m, _ = pressKeys(m, keySpace)
				return m
			},
			"a tap": func(t *testing.T, m Model) Model {
				m, cmd := tapAt(t, m, m.firstListRow()+screenRow(t, m, " "+tt.text+"  "))
				if cmd != nil && !ticks(cmd) || m.Selected() != "" {
					t.Errorf("it ran a command, opening %q", m.Selected())
				}
				return m
			},
		} {
			t.Run(name+", "+by, func(t *testing.T) {
				m, keeper, _ := byGroupModel(t)
				m.sessionListMode = tt.order
				m.rebuildSessionList()
				m = press(t, m)
				if got := itemsOf(m.sessionList.Items()); got != tt.want {
					t.Errorf("the list holds %q, want %q", got, tt.want)
				}
				requireOn(t, m, tt.on)
				if len(keeper.kept) != 1 || fmt.Sprint(keeper.kept[0]) != fmt.Sprint(tt.kept) {
					t.Errorf("kept %+v, want %+v once", keeper.kept, tt.kept)
				}
				keeper.err = errors.New("disk full")
				m = press(t, m)
				if got := itemsOf(m.sessionList.Items()); got != tt.whole {
					t.Errorf("again the list holds %q, want it as it was, %q", got, tt.whole)
				}
				requireOn(t, m, tt.on)
			})
		}
	}
}

func TestOnlyEnterAndSpaceFold(t *testing.T) {
	for _, o := range orderNames {
		m, keeper, hider := byGroupModel(t)
		m.sessionListMode = o.order
		m.rebuildSessionList()
		before := itemsOf(m.sessionList.Items())
		keys := []tea.KeyPressMsg{keyRight, keyUp, keyRight, keyLeft, press('x')}
		if o.order != prefs.ModeByGroup {
			keys = append(keys, keyH)
		}
		m, _ = pressKeys(m, keys...)
		if got := itemsOf(m.sessionList.Items()); got != before || len(keeper.kept)+len(hider.asked) != 0 {
			t.Errorf("%s: the list holds %q, %d folds kept, %d groups hidden; want nothing done", o.name, got, len(keeper.kept), len(hider.asked))
		}
	}
}

// Enter in a pick opens the marked sessions wherever the highlight is, a heading and a
// moment after the list moved among them. There a tap folds a heading.
func TestInAPickEnterOpensAndATapFolds(t *testing.T) {
	m, keeper, _ := byGroupModel(t)
	now := testNow
	m.now = func() time.Time { return now }
	m.moveSessionCursor("banner")
	m, _ = pressKeys(m, press('m'))

	m.highlight(groupLine("acme"))
	if opened, _ := pressKeys(m, keyEnter); opened.Selected() != "banner" || len(keeper.kept) != 0 {
		t.Errorf("on a heading Enter opened %q, folding %+v; want banner", opened.Selected(), keeper.kept)
	}
	m.moveSessionCursor("chart")
	moved := listed(t, m, without(orderedSessions(), "chart"))
	if opened, _ := pressKeys(moved, keyEnter); opened.Selected() != "banner" {
		t.Errorf("as the list moved Enter opened %q, want banner", opened.Selected())
	}
	m, _ = tapAt(t, m, screenRowOf(t, m, "ACME"))
	if len(keeper.kept) != 1 || m.Selected() != "" || !m.multiSelectMode || !m.IsSessionSelected("banner") {
		t.Errorf("a tap kept %+v, opened %q, picking %v; want acme folded and the pick as it was", keeper.kept, m.Selected(), m.multiSelectMode)
	}
}

// Space on a heading is never the preview's, shut or open beside the list. In a pick,
// where Enter opens what is marked, it still folds.
func TestSpaceOnAHeadingLeavesThePreviewAndAPickAsTheyAre(t *testing.T) {
	for name, tt := range map[string]struct {
		width         int
		open, picking bool
	}{
		"with room beside the list":   {width: 120},
		"on a phone":                  {width: 73},
		"with the preview open":       {width: 120, open: true},
		"in a pick":                   {width: 120, picking: true},
		"in a pick, the preview open": {width: 120, open: true, picking: true},
	} {
		t.Run(name, func(t *testing.T) {
			m, keeper, _ := byGroupModel(t)
			m.history = newPreviewHistory(keymapParityHistory{})
			m = resizedTo(t, m, tt.width, 40)
			m.moveSessionCursor("banner")
			if tt.picking {
				m, _ = pressKeys(m, press('m'))
			}
			if tt.open {
				m, _ = pressKeys(m, keySpace)
			}
			m.highlight(groupLine("acme"))
			for presses, want := range []string{"[acme 5] [Lumen] chart mast [] draft scratch wedge", wholeByGroup} {
				m, _ = pressKeys(m, keySpace)
				if got := itemsOf(m.sessionList.Items()); got != want || len(keeper.kept) != presses+1 {
					t.Errorf("pressed %d times, the list holds %q, kept %d times; want %q", presses+1, got, len(keeper.kept), want)
				}
				if previewing(m) != tt.open || m.Selected() != "" {
					t.Errorf("previewing %v, opened %q; want the preview as it was, and nothing opened", previewing(m), m.Selected())
				}
				if m.multiSelectMode != tt.picking || m.IsSessionSelected("banner") != tt.picking {
					t.Errorf("picking %v, with %v; want the pick as it was", m.multiSelectMode, m.selectedSessions)
				}
				requireOn(t, m, groupLine("acme"))
			}
			m.moveSessionCursor("banner")
			if m, _ = pressKeys(m, keySpace); previewing(m) == tt.open {
				t.Error("on a session it neither opened the preview nor closed it")
			}
		})
	}
}

// Another order that hasn't the heading highlighted starts at its top.
func TestAnotherOrderWithoutTheHeadingHighlightedStartsAtItsTop(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 100, 20, orderedSessions(), orderedCatalog())
	m.highlight(stateShell.line())
	m, _ = pressKeys(m, keyS)
	if got, want := selectedSessionName(t, m), "banner"; got != want || m.sessionList.offset != 0 {
		t.Errorf("by group it is on %s, %d lines down; want %s at the top", got, m.sessionList.offset, want)
	}
}

// What a heading says is the same in both orders: its arrow under a session's mark, its
// name in capitals over a session's, how many are under it and, folded, how many of
// those want the user.
func TestAHeadingsText(t *testing.T) {
	sessions := append(orderedSessions(), in(acmeAPI, doing("quay", agents.Asking, 0)), ran("rope", agents.Asking, 0), ran("sail", agents.Waiting, 0))
	for name, tt := range map[string]struct {
		order        prefs.SessionListMode
		on           lineID
		open, folded string
	}{
		"a group's":          {prefs.ModeByGroup, groupLine("acme"), "  ▼ ACME  6", "  ▶ ACME  6   ? 2  ← 1"},
		"with none waiting":  {prefs.ModeByGroup, groupLine("lumen"), "  ▼ LUMEN  2", "  ▶ LUMEN  2"},
		"over those in none": {prefs.ModeByGroup, groupLine(""), "  ▼ NO GROUP  5", "  ▶ NO GROUP  5   ? 1"},
		"a state's":          {prefs.ModeByState, stateAsking.line(), "  ▼ ASKING  3", "  ▶ ASKING  3"},
		"asleep":             {prefs.ModeByState, stateAsleep.line(), "  ▼ ASLEEP  4", "  ▶ ASLEEP  4"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := stoppedList(t, tt.order, 100, 60, restartedAt(testNow), sessions...)
			if got := headingRow(t, m, tt.on); got != tt.open {
				t.Errorf("open it reads %q, want %q", got, tt.open)
			}
			m = folding(t, m, tt.on)
			if got := headingRow(t, m, tt.on); got != tt.folded {
				t.Errorf("folded it reads %q, want %q", got, tt.folded)
			}
		})
	}
}

// The arrow and the name are in the heading's own colour, and what a folded one counts in
// its mark's.
func TestAHeadingsColours(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		drawn := func(order prefs.SessionListMode, on lineID, folded bool) string {
			m := listModel(t, order, 100, 40, orderedSessions(), orderedCatalog())
			m.themeState.active = th
			m.setFolded(on, folded)
			for i, line := range m.sessionList.lines() {
				if line.id == on {
					return strings.Split(listView(m), "\n")[i]
				}
			}
			t.Fatalf("no heading %v", on)
			return ""
		}
		for text, tt := range map[string]struct {
			row   string
			token theme.Token
		}{
			"▼":      {drawn(prefs.ModeByGroup, groupLine("acme"), false), th.AccentPrimary},
			"ACME":   {drawn(prefs.ModeByGroup, groupLine("acme"), false), th.AccentPrimary},
			"ASKING": {drawn(prefs.ModeByState, stateAsking.line(), false), th.AccentAttention},
			"▶":      {drawn(prefs.ModeByGroup, groupLine("acme"), true), th.AccentPrimary},
			"?":      {drawn(prefs.ModeByGroup, groupLine("acme"), true), th.AccentAttention},
			"←":      {drawn(prefs.ModeByGroup, groupLine("acme"), true), th.StatePositive},
		} {
			inked := inkedAs(t, tt.row, tt.token)
			if !strings.Contains(inked, text) {
				t.Errorf("%q is in none of what %s inks, %q", text, tt.token.Name, inked)
			}
		}
	})
}

// A folded heading's name starts where an open one's does.
func TestTheFoldArrowsAreACellEach(t *testing.T) {
	for _, arrow := range []string{openGlyph, foldedGlyph} {
		if cells := ansi.StringWidth(arrow); cells != 1 {
			t.Errorf("%q is %d cells wide, want 1", arrow, cells)
		}
	}
}

// inkedAs is the text of drawn in tok's colour, a bar where another comes between.
func inkedAs(t *testing.T, drawn string, tok theme.Token) string {
	t.Helper()
	var inked []string
	for run := range strings.SplitSeq(drawn, "\x1b[") {
		if style, text, _ := strings.Cut(run, "m"); strings.Contains(style, tokenFgSeq(t, tok)) {
			inked = append(inked, text)
		}
	}
	return strings.Join(inked, "|")
}

// A name is only drawn in capitals. Two that would then read alike are two groups still,
// and one of letters longer or wider for it is cut to its room, its count whole.
func TestAHeadingsNameInCapitals(t *testing.T) {
	groups := []string{"straße", "strasse", "ŉ", strings.Repeat("ﬃ", 60), strings.Repeat("ß", 90), strings.Repeat("設計", 40)}
	c, sessions := project.Catalog{}, []Session{}
	for i, name := range groups {
		dir := fmt.Sprintf("/code/%d", i)
		c.Projects = append(c.Projects, project.Project{Path: dir, Name: "p", Group: name})
		c.Groups = append(c.Groups, project.Group{Name: name})
		sessions = append(sessions, in(dir, doing(fmt.Sprintf("s%d", i), agents.Asking, 0)))
	}
	for width := 40; width <= 120; width += 8 {
		m := listModel(t, prefs.ModeByGroup, width, 40, sessions, c)
		for _, name := range groups {
			said := headingRow(t, m, groupLine(name))
			folded := headingRow(t, folding(t, m, groupLine(name)), groupLine(name))
			if !strings.HasSuffix(said, "  1") || !strings.HasSuffix(folded, "  1   ? 1") || strings.ToUpper(said) != said || strings.ContainsRune(said, '�') {
				t.Errorf("at %d cells %q reads %q and %q folded, want capitals and its count whole", width, name, said, folded)
			}
			if ansi.StringWidth(said) >= m.sessionList.Width() || ansi.StringWidth(folded) >= m.sessionList.Width() {
				t.Errorf("at %d cells %q's heading outgrows the list", width, name)
			}
		}
	}
	m := listModel(t, prefs.ModeByGroup, 100, 40, sessions, c)
	if got := itemsOf(folding(t, m, groupLine("straße")).sessionList.Items()); !strings.Contains(got, "[straße 1]") || !strings.Contains(got, "[strasse] s1") {
		t.Errorf("folding straße leaves %q, want strasse open", got)
	}
	m, _ = pressKeys(m, keySlash, press('s'), press('0'), keyTab)
	if row := rowWith(t, m, "s0"); !strings.Contains(row, "straße/p") {
		t.Errorf("elsewhere it reads %q, want straße as typed", row)
	}
}

// A state's fold waits for it: with nothing in it, it isn't shown, and it is folded when
// something is.
func TestAStatesFoldIsKeptWhileNothingIsInIt(t *testing.T) {
	m, keeper, _ := byGroupModel(t)
	m.sessionListMode = prefs.ModeByState
	m.rebuildSessionList()
	m = folding(t, m, stateWaiting.line())
	m = listed(t, m, without(orderedSessions(), "schema"))
	if got := listText(m); strings.Contains(got, "WAITING") {
		t.Fatalf("with none waiting the list reads\n%s", got)
	}
	m = listed(t, m, orderedSessions())
	if got := itemsOf(m.sessionList.Items()); !strings.Contains(got, "[waiting 1]") || len(keeper.kept) != 1 {
		t.Errorf("one waiting again, the list holds %q, kept %d times; want it folded still", got, len(keeper.kept))
	}
}

// A session whose state or group puts it under a folded heading leaves the cursor there,
// and the keys resting, until it has a line of its own again.
func TestTheCursorOfASessionThatFoldsAway(t *testing.T) {
	for name, tt := range map[string]struct {
		order prefs.SessionListMode
		into  lineID
		gone  Session
	}{
		"its state's": {prefs.ModeByState, stateWaiting.line(), in(acmeAPI, doing("ledger", agents.Waiting, 0))},
		"its group's": {prefs.ModeByGroup, groupLine("lumen"), in(lumenApp, doing("ledger", agents.Working, 0))},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, orderedSessions()...)
			c := orderedCatalog()
			p.sessionListMode = tt.order
			p.Model = asModel(t, dropCmd(p.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups})))
			p.Model = folding(t, p.Model, tt.into)
			p.moveSessionCursor("ledger")
			p.Model = stood(p.Model)

			m := listed(t, p.Model, append(without(orderedSessions(), "ledger"), tt.gone))
			requireOn(t, m, tt.into)
			requireKeysRest(t, m)
			*p.now = p.now.Add(moveSettle)
			back := listed(t, m, orderedSessions())
			requireOn(t, back, lineID{lineSession, "ledger"})
			requireKeysRest(t, back)

			opened, _ := pressKeys(m, keyEnter)
			requireOn(t, opened, tt.into)
			if opened.sessionList.away != (lineID{}) {
				t.Error("once the user has opened the heading, the highlight still follows the session")
			}
		})
	}
}

// The cursor goes back to a session an order folded away once one has it in
// view, until the user moves off the line it went into.
func TestTheCursorGoesBackToASessionFoldedAway(t *testing.T) {
	keyS := press('s')
	dock, line := lineID{lineSession, "dock"}, groupLine("acme")

	m := listModel(t, prefs.ModeByState, 100, 40, orderedSessions(), orderedCatalog())
	m.setFolded(line, true)
	m.moveSessionCursor("dock")
	m, _ = pressKeys(m, keyS)
	requireOn(t, m, line)
	for _, next := range []prefs.SessionListMode{prefs.ModeMostRecent, prefs.ModeAll, prefs.ModeByState} {
		m, _ = pressKeys(m, keyS)
		if m.sessionListMode != next {
			t.Fatalf("the order is %s, want %s", m.sessionListMode, next)
		}
		requireOn(t, m, dock)
	}

	t.Run("a listing meanwhile forgets nothing", func(t *testing.T) {
		m, _ := pressKeys(m, keyS)
		m = listed(t, m, orderedSessions())
		m, _ = pressKeys(m, keyS)
		requireOn(t, m, dock)
	})
	t.Run("opening the line leaves it there", func(t *testing.T) {
		m, _ := pressKeys(m, keyS, keyEnter)
		requireOn(t, m, line)
		m, _ = pressKeys(m, keyS)
		if got := selectedSessionName(t, m); got == "dock" {
			t.Error("the cursor went back to dock after the user had opened its heading")
		}
	})
	t.Run("once the user has moved, it stays where they went", func(t *testing.T) {
		m, _ := pressKeys(m, keyS, keyUp, keyDown)
		requireOn(t, m, line)
		m, _ = pressKeys(m, keyS)
		if got := selectedSessionName(t, m); got == "dock" {
			t.Error("the cursor went back to dock after the user had moved")
		}
	})
}

// With the cursor's session gone, the one after it is only where the cursor went:
// folded away as it went, it doesn't take the cursor with it when it is back.
func TestTheCursorIsNotANeighboursThatFoldedAway(t *testing.T) {
	m, _, _ := byGroupModel(t)
	m.moveSessionCursor("ledger")
	above := idOf(m.sessionList.VisibleItems()[m.sessionList.Index()-1])
	if above.kind != lineSession {
		t.Fatalf("setup: %v is above ledger, want a session", above)
	}
	m.moveSessionCursor(above.key)
	m.folds = m.folds.with(groupLine("lumen"), true)
	m.rebuildSessionList()
	m.moveSessionCursor(above.key)
	here := without(orderedSessions(), above.key)
	m = listed(t, m, append(without(here, "ledger"), in(lumenApp, doing("ledger", agents.Working, 0))))
	requireOn(t, m, lineID{lineSession, "schema"})
	m = listed(t, m, here)
	requireOn(t, m, lineID{lineSession, "schema"})
}

// What the picker opens folded is what was kept, by the groups' names, whatever
// else has changed of the groups since.
func TestFoldsAreRememberedByGroup(t *testing.T) {
	open := func(folds prefs.Folds, c project.Catalog) (Model, *foldKeeper) {
		keeper := &foldKeeper{was: folds}
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: folds, FoldPersister: keeper})
		m = resizedTo(t, m, 100, 40)
		m = listed(t, m, orderedSessions())
		return asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))), keeper
	}
	saved := prefs.Folds{Folded: []string{"lumen"}, States: []string{"asleep"}}

	m, keeper := open(saved, orderedCatalog())
	if got, want := itemsOf(m.sessionList.Items()), "[acme] banner dock hero ledger schema [Lumen 2] [] draft scratch wedge"; got != want {
		t.Errorf("opened, the list holds %q, want it folded as kept, %q", got, want)
	}
	if len(keeper.kept) != 0 {
		t.Errorf("opening kept %+v, want nothing written", keeper.kept)
	}

	t.Run("one before Lumen changes nothing", func(t *testing.T) {
		c := orderedCatalog()
		c.Projects[3].Group = "early"
		c.Groups = append(c.Groups, project.Group{Name: "early"})
		m, _ := open(saved, c)
		if got, want := itemsOf(m.sessionList.Items()), "[acme] banner dock hero ledger schema [early] draft scratch [Lumen 2] [] wedge"; got != want {
			t.Errorf("the list holds %q, want Lumen folded still, %q", got, want)
		}
	})
	t.Run("one renamed opens, and its old name is forgotten", func(t *testing.T) {
		c := orderedCatalog()
		c.Projects[2].Group, c.Groups[1].Name = "Candle", "Candle"
		m, keeper := open(saved, c)
		if got, want := itemsOf(m.sessionList.Items()), "[acme] banner dock hero ledger schema [Candle] chart mast [] draft scratch wedge"; got != want {
			t.Errorf("the list holds %q, want %q", got, want)
		}
		if len(keeper.kept) != 1 || len(keeper.kept[0].Folded) != 0 || !slices.Equal(keeper.kept[0].States, saved.States) {
			t.Errorf("kept %+v, want Lumen forgotten and the state left folded", keeper.kept)
		}
	})
	t.Run("projects that can't be read forget nothing", func(t *testing.T) {
		keeper := &foldKeeper{}
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: saved, FoldPersister: keeper})
		m = asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Err: errors.New("projects.json: malformed")})))
		if len(keeper.kept) != 0 || !m.folds[groupLine("lumen")] {
			t.Errorf("kept %+v, folded %v; want the folds as they were", keeper.kept, m.folds)
		}
	})
}

// Each of two open pickers keeps its own change alone, and one that opens after
// the other's forgets nothing of it, a group both know of still there.
func TestTwoPickersKeepEachOthersFolds(t *testing.T) {
	store := prefs.NewStore(filepath.Join(t.TempDir(), "prefs.json"))
	open := func(c project.Catalog) Model {
		folds, _ := store.LoadFolds()
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: folds, FoldPersister: store})
		m = listed(t, resizedTo(t, m, 100, 40), orderedSessions())
		return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))))
	}
	press := func(m Model, on lineID) Model { return folding(t, m, on) }
	byState := func(m Model) Model {
		m.sessionListMode = prefs.ModeByState
		m.rebuildSessionList()
		return m
	}
	requireKept := func(want prefs.Folds) {
		t.Helper()
		if got, err := store.LoadFolds(); err != nil || !slices.Equal(got.Folded, want.Folded) || !slices.Equal(got.States, want.States) {
			t.Errorf("kept %+v, %v; want %+v", got, err, want)
		}
	}

	one, two := open(orderedCatalog()), open(orderedCatalog())
	one = press(one, lineID{lineGroup, "acme"})
	two = press(two, lineID{lineGroup, "lumen"})
	press(byState(two), stateAsleep.line())
	requireKept(prefs.Folds{Folded: []string{"acme", "lumen"}, States: []string{"asleep"}})
	one = press(one, lineID{lineGroup, "acme"})
	requireKept(prefs.Folds{Folded: []string{"lumen"}, States: []string{"asleep"}})

	// Read again with acme deleted, the first picker has nothing of it to forget
	// but what the second kept, which it knows nothing of.
	c := orderedCatalog()
	c.Groups = c.Groups[1:]
	c.Projects[0].Group, c.Projects[1].Group = "", ""
	one = stood(asModel(t, dropCmd(one.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))))
	requireKept(prefs.Folds{Folded: []string{"lumen"}, States: []string{"asleep"}})
	// The second, which folded it, forgets it, and that alone.
	press(one, lineID{lineGroup, ""})
	_ = asModel(t, dropCmd(two.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups})))
	requireKept(prefs.Folds{Folded: []string{"", "lumen"}, States: []string{"asleep"}})
}

const lumenHidden = "[acme] banner dock hero ledger schema [Lumen 2 hidden] [] draft scratch wedge"

// hiddenList is by group, the groups hidden so, on a store that keeps what is asked of it.
func hiddenList(t *testing.T, hidden ...string) (Model, *memoryProjects, *foldKeeper) {
	t.Helper()
	store, keeper := &memoryProjects{catalog: orderedCatalog(hidden...)}, &foldKeeper{}
	m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), store.catalog)
	m.groupEditor, m.projectStore, m.foldPersister = store, store, keeper
	return m, store, keeper
}

func requireItems(t *testing.T, m Model, want string) {
	t.Helper()
	if got := itemsOf(m.sessionList.Items()); got != want {
		t.Errorf("the list holds %q, want %q", got, want)
	}
}

// h hides the group and shows it again, the highlight on its heading for the second,
// which leaves the list and the group's own fold as they were.
func TestHidingAGroupAndShowingItAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		on     lineID
		folded bool
		whole  string
	}{
		"on its heading":         {groupLine("lumen"), false, wholeByGroup},
		"on its heading, folded": {groupLine("lumen"), true, "[acme] banner dock hero ledger schema [Lumen 2] [] draft scratch wedge"},
		"on a session of it":     {lineID{lineSession, "chart"}, false, wholeByGroup},
		"on an asleep one":       {lineID{lineSession, "mast"}, false, wholeByGroup},
	} {
		t.Run(name, func(t *testing.T) {
			m, store, keeper := hiddenList(t)
			m.folds = m.folds.with(groupLine("lumen"), tt.folded)
			m.rebuildSessionList()
			m.sessionList.moveTo(tt.on)
			m = does(t, m, keyH)
			requireItems(t, m, lumenHidden)
			requireOn(t, m, groupLine("lumen"))
			m = does(t, m, keyH)
			requireItems(t, m, tt.whole)
			requireOn(t, m, groupLine("lumen"))
			if want := []string{"hide Lumen", "show Lumen"}; !slices.Equal(store.changes(), want) || len(keeper.kept) != 0 {
				t.Errorf("stored %q, the folds kept %+v; want %q and them left", store.changes(), keeper.kept, want)
			}
		})
	}
}

func TestHOnNoGroupDoesNothing(t *testing.T) {
	killed := in(lumenApp, doing("gone", agents.Working, 0))
	killed.Killed = testNow
	for name, on := range map[string]lineID{
		"a session in none": {lineSession, "wedge"}, "the heading over those": groupLine(""), "the heading of those killed": killedLine,
		"one killed of a group": {lineKilledSession, "gone"},
	} {
		t.Run(name, func(t *testing.T) {
			m, store, _ := hiddenList(t)
			m = listed(t, m, append(orderedSessions(), killed))
			m.setFolded(killedLine, false)
			if !m.highlight(on) {
				t.Fatalf("setup: no line %v", on)
			}
			if m = does(t, stood(m), keyH); len(store.changes()) != 0 {
				t.Errorf("h stored %q", store.changes())
			}
			requireOn(t, m, on)
		})
	}
}

// Looked in, a hidden group is hidden still, in this picker's list by group alone.
func TestAHiddenGroupIsOpenedToLookIn(t *testing.T) {
	const lookedIn = "[acme] banner dock hero ledger schema [Lumen hidden] chart mast [] draft scratch wedge"
	lumen := groupLine("lumen")
	for by, press := range map[string]func(*testing.T, Model) Model{
		"enter": func(t *testing.T, m Model) Model { return folding(t, m, lumen) },
		"space": func(t *testing.T, m Model) Model { m.highlight(lumen); return does(t, m, keySpace) },
		"a tap": func(t *testing.T, m Model) Model { m, _ = tapAt(t, m, screenRowOf(t, m, "LUMEN")); return m },
	} {
		t.Run(by, func(t *testing.T) {
			m, store, keeper := hiddenList(t, "Lumen")
			header := headerText(m)
			requireItems(t, m, lumenHidden)
			m = press(t, m)
			requireItems(t, m, lookedIn)
			requireOn(t, m, lumen)
			if got := headerText(m); got != header || !strings.HasSuffix(strings.TrimRight(got, " "), " 2 hidden") {
				t.Errorf("the header reads %q, want it still %q", got, header)
			}
			m = press(t, m)
			requireItems(t, m, lumenHidden)
			requireOn(t, m, lumen)
			if len(store.changes())+len(keeper.kept) != 0 {
				t.Errorf("stored %q, the folds kept %+v; want nothing", store.changes(), keeper.kept)
			}
		})
	}
}

// One shown again as it is looked in stays open, as any group is that is: its own fold, if
// it had one, goes with that.
func TestShowingAGroupLookedInLeavesItOpen(t *testing.T) {
	every := []tea.KeyPressMsg{keyG, keyUp, keyUp, keyH, keyEsc}
	for name, tt := range map[string]struct {
		on   lineID
		keys []tea.KeyPressMsg
		want lineID
	}{
		"from its heading":              {groupLine("lumen"), []tea.KeyPressMsg{keyH}, groupLine("lumen")},
		"from a session of it":          {lineID{lineSession, "chart"}, []tea.KeyPressMsg{keyH}, groupLine("lumen")},
		"with every group, on g's card": {groupLine("lumen"), every, groupLine("lumen")},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, keeper := hiddenList(t, "Lumen")
			keeper.was = prefs.Folds{Folded: []string{"lumen"}}
			m.folds = foldsFrom(keeper.was)
			m = folding(t, m, groupLine("lumen"))
			m.highlight(tt.on)
			m = does(t, m, tt.keys...)
			requireItems(t, m, wholeByGroup)
			requireOn(t, m, tt.want)
			if len(keeper.was.Folded) != 0 {
				t.Errorf("the next picker has %q folded, want Lumen open", keeper.was.Folded)
			}
			m = folding(t, m, groupLine("lumen"))
			if !slices.Equal(keeper.was.Folded, []string{"lumen"}) {
				t.Errorf("folded again, it is kept as %q", keeper.was.Folded)
			}
			requireItems(t, m, "[acme] banner dock hero ledger schema [Lumen 2] [] draft scratch wedge")
		})
	}
}

// Whoever hides a group, it is folded, though it was open, or looked in, before.
func TestAGroupStartsFoldedAsItIsHidden(t *testing.T) {
	elsewhere := func(t *testing.T, store *memoryProjects, m Model, hidden bool) Model {
		store.catalog = store.catalog.GroupHidden("Lumen", hidden)
		return stood(asModel(t, dropCmd(m.Update(m.readProjects()))))
	}
	t.Run("here, having been looked in", func(t *testing.T) {
		m, _, _ := hiddenList(t, "Lumen")
		m = does(t, folding(t, m, groupLine("lumen")), keyH, keyH)
		requireItems(t, m, lumenHidden)
	})
	t.Run("elsewhere, the highlight on a session of it", func(t *testing.T) {
		m, store, _ := hiddenList(t)
		m.moveSessionCursor("chart")
		m = asModel(t, dropCmd(hiddenIt(store, m)))
		requireItems(t, m, lumenHidden)
		requireOn(t, m, groupLine("lumen"))
		requireKeysRest(t, m)
	})
	t.Run("elsewhere, having been looked in and shown there", func(t *testing.T) {
		m, store, _ := hiddenList(t, "Lumen")
		m = folding(t, m, groupLine("lumen"))
		m = elsewhere(t, store, m, false)
		requireItems(t, m, wholeByGroup)
		m = elsewhere(t, store, m, true)
		requireItems(t, m, lumenHidden)
	})
	t.Run("not as it is read again", func(t *testing.T) {
		m, store, _ := hiddenList(t, "Lumen")
		m = elsewhere(t, store, folding(t, m, groupLine("lumen")), true)
		requireItems(t, m, "[acme] banner dock hero ledger schema [Lumen hidden] chart mast [] draft scratch wedge")
	})
	t.Run("once deleted and made again", func(t *testing.T) {
		m, store, _ := hiddenList(t, "Lumen")
		m = folding(t, m, groupLine("lumen"))
		whole := store.catalog
		store.catalog = store.catalog.GroupDeleted("Lumen")
		m = stood(asModel(t, dropCmd(m.Update(m.readProjects()))))
		store.catalog = whole
		requireItems(t, elsewhere(t, store, m, true), lumenHidden)
	})
}

// turnedElsewhere is m reading the projects, another picker having hidden Lumen, or shown it,
// at the very moment of the keys pressed on it next.
func turnedElsewhere(t *testing.T, store *memoryProjects, m Model, hidden bool) Model {
	t.Helper()
	store.catalog = store.catalog.GroupHidden("Lumen", hidden)
	return asModel(t, dropCmd(m.Update(m.readProjects())))
}

// A key on its way as another picker hides a group, or shows it, does what it would have to
// the group as the user saw it, and nothing where that is so by now.
func TestAKeyIsForTheGroupAsTheUserSawIt(t *testing.T) {
	lumen, chart := groupLine("lumen"), lineID{lineSession, "chart"}
	enter := func(t *testing.T, m Model) Model { return does(t, m, keyEnter) }
	space := func(t *testing.T, m Model) Model { return does(t, m, keySpace) }
	tap := func(t *testing.T, m Model) Model { m, _ = tapAt(t, m, screenRowOf(t, m, "LUMEN")); return m }
	hide := func(t *testing.T, m Model) Model { return does(t, m, keyH) }
	const lookedIn = "[acme] banner dock hero ledger schema [Lumen hidden] chart mast [] draft scratch wedge"
	for name, tt := range map[string]struct {
		hidden, open bool
		on           lineID
		press        func(*testing.T, Model) Model
		want         string
	}{
		"h to hide one":                        {false, true, lumen, hide, lumenHidden},
		"h to show one":                        {true, false, lumen, hide, wholeByGroup},
		"h to show one, open":                  {true, true, lumen, hide, wholeByGroup},
		"h to show one, on a session of it":    {true, true, chart, hide, wholeByGroup},
		"enter to fold one":                    {false, true, lumen, enter, lumenHidden},
		"space to fold one":                    {false, true, lumen, space, lumenHidden},
		"a tap to fold one":                    {false, true, lumen, tap, lumenHidden},
		"enter to open a hidden one":           {true, false, lumen, enter, wholeByGroup},
		"space to open a hidden one":           {true, false, lumen, space, wholeByGroup},
		"a tap to open a hidden one":           {true, false, lumen, tap, wholeByGroup},
		"enter to fold a hidden one looked in": {true, true, lumen, enter, "[acme] banner dock hero ledger schema [Lumen 2] [] draft scratch wedge"},
	} {
		t.Run(name, func(t *testing.T) {
			hidden := []string{}
			if tt.hidden {
				hidden = []string{"Lumen"}
			}
			m, store, _ := hiddenList(t, hidden...)
			now := testNow
			m.now = func() time.Time { return now }
			if tt.hidden && tt.open {
				m = folding(t, m, lumen)
				requireItems(t, m, lookedIn)
			}
			m.highlight(tt.on)
			m = tt.press(t, turnedElsewhere(t, store, stood(m), !tt.hidden))
			requireItems(t, m, tt.want)
			requireOn(t, m, lumen)
			if asked := store.changes(); len(asked) != 0 {
				t.Errorf("stored %q, want nothing", asked)
			}
		})
	}
}

// Shown here and hidden again elsewhere as that is saved, a group looked in is left as it is
// shown until the save lands, and is folded once that has it hidden.
func TestAGroupHiddenElsewhereAsItsShowIsSavedFoldsOnceItIsHiddenHere(t *testing.T) {
	m, store, _ := hiddenList(t, "Lumen")
	m.folds = foldsFrom(prefs.Folds{Folded: []string{"lumen"}})
	m = folding(t, m, groupLine("lumen"))
	m, _ = pressKeys(m, keyH)
	save := m.saves[0]
	<-save.ended
	m = asModel(t, dropCmd(m.Update(m.readProjects())))
	m = turnedElsewhere(t, store, m, true)
	requireItems(t, m, wholeByGroup)
	m = asModel(t, dropCmd(m.Update(projectSavedMsg{save, m.readProjects()})))
	requireItems(t, m, lumenHidden)
}

// Once it can no longer have been meant for the list before, a key goes by the heading as it
// is.
func TestAKeyAMomentAfterAGroupIsHiddenElsewhereShowsIt(t *testing.T) {
	m, store, _ := hiddenList(t)
	now := testNow
	m.now = func() time.Time { return now }
	m.highlight(groupLine("lumen"))
	m = turnedElsewhere(t, store, stood(m), true)
	now = now.Add(moveSettle)
	m = does(t, m, keyH)
	requireItems(t, m, wholeByGroup)
	if want := []string{"show Lumen"}; !slices.Equal(store.changes(), want) {
		t.Errorf("stored %q, want %q", store.changes(), want)
	}
}

// The user's own key makes the list another to them, though no line of it changes, so the
// next, however quick, is for what that made.
func TestHPressedTwiceIsForWhatTheFirstMade(t *testing.T) {
	folded := func(t *testing.T) (Model, *memoryProjects) {
		m, store, _ := hiddenList(t)
		now := testNow
		m.now = func() time.Time { return now }
		m = folding(t, m, groupLine("lumen"))
		return m, store
	}
	t.Run("the list having changed as the first was on its way", func(t *testing.T) {
		m, store := folded(t)
		m = listed(t, m, without(orderedSessions(), "wedge"))
		m = does(t, m, keyH, keyH)
		requireItems(t, m, "[acme] banner dock hero ledger schema [Lumen 2] [] draft scratch")
		if want := []string{"hide Lumen", "show Lumen"}; !slices.Equal(store.changes(), want) {
			t.Errorf("stored %q, want %q", store.changes(), want)
		}
	})
	t.Run("the group having been hidden elsewhere as it was", func(t *testing.T) {
		m, store := folded(t)
		does(t, turnedElsewhere(t, store, m, true), keyH, keyH)
		if want := []string{"show Lumen"}; !slices.Equal(store.changes(), want) {
			t.Errorf("stored %q, want %q, being hidden as the first asked", store.changes(), want)
		}
	})
	t.Run("the first on the groups card", func(t *testing.T) {
		m, store := folded(t)
		does(t, m, keyG, keyH, keyEsc, keyH)
		if want := []string{"hide Lumen", "show Lumen"}; !slices.Equal(store.changes(), want) {
			t.Errorf("stored %q, want %q", store.changes(), want)
		}
	})
	t.Run("enter as it folds a group hidden elsewhere", func(t *testing.T) {
		m, store, _ := hiddenList(t)
		now := testNow
		m.now = func() time.Time { return now }
		m.highlight(groupLine("lumen"))
		m = does(t, turnedElsewhere(t, store, stood(m), true), keyEnter, keyEnter)
		requireItems(t, m, "[acme] banner dock hero ledger schema [Lumen hidden] chart mast [] draft scratch wedge")
	})
}

// A tap is for the heading as the finger came down on it, however long that takes.
func TestATapIsForTheHeadingAsTheFingerCameDown(t *testing.T) {
	m, store, _ := hiddenList(t)
	now := testNow
	m.now = func() time.Time { return now }
	at := screenRowOf(t, m, "LUMEN")
	m, _ = pointerUpdate(t, m, tea.MouseClickMsg{X: pointerX, Y: at, Button: tea.MouseLeft})
	m = turnedElsewhere(t, store, m, true)
	now = now.Add(time.Second)
	m, _ = pointerUpdate(t, m, tea.MouseReleaseMsg{X: pointerX, Y: at, Button: tea.MouseLeft})
	requireItems(t, m, lumenHidden)
	requireOn(t, m, groupLine("lumen"))
}

// One looked in here and since shown elsewhere is none of those the card shows, so its own
// fold is left.
func TestShowingEveryGroupLeavesTheFoldOfOneShownAlready(t *testing.T) {
	m, store, keeper := hiddenList(t, "Lumen", "acme")
	keeper.was = prefs.Folds{Folded: []string{"lumen"}}
	m.folds = foldsFrom(keeper.was)
	m = folding(t, m, groupLine("lumen"))
	m = stood(turnedElsewhere(t, store, m, false))
	m = does(t, m, keyG, keyUp, keyUp, keyH)
	if want := []string{"show every group"}; !slices.Equal(store.changes(), want) || len(m.hiddenGroups()) != 0 {
		t.Fatalf("setup: stored %q, want %q", store.changes(), want)
	}
	if len(keeper.kept) != 0 || !m.folds[groupLine("lumen")] {
		t.Errorf("the folds were kept as %+v, want Lumen's left folded", keeper.kept)
	}
}

// hiddenIt is m reading the projects, another picker having hidden Lumen.
func hiddenIt(store *memoryProjects, m Model) (tea.Model, tea.Cmd) {
	store.catalog = store.catalog.GroupHidden("Lumen", true)
	return m.Update(m.readProjects())
}

func TestAHiddenGroupRenamedIsOpenStill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.byGroup("harbour", "harbour/api")
		c.elsewhere(func(s *project.Store) error { return s.HideGroup("harbour", true, "cli") })
		c.reads()
		c.press(keyEnter)
		requireItems(t, c.Model, "[harbour hidden] harbour/api")
		c.renameToQuay()
		c.release()
		c.press(keyEsc, keyEsc)
		requireItems(t, c.Model, "[quay hidden] harbour/api")
	})
}

// No other order has a hidden group, so one highlighted there, or a session of one, leaves
// the highlight on the first session.
func TestAnotherOrderFromAHiddenGroupStartsAtItsTop(t *testing.T) {
	for name, on := range map[string]lineID{"on its heading": groupLine("lumen"), "on a session of it": {lineSession, "chart"}} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := hiddenList(t, "Lumen")
			m = folding(t, m, groupLine("lumen"))
			m.highlight(on)
			m, _ = pressKeys(m, keyS)
			if got := selectedSessionName(t, m); got != "schema" || m.sessionList.offset != 0 {
				t.Errorf("s puts it on %s, %d lines down; want schema at the top", got, m.sessionList.offset)
			}
		})
	}
}

// A hidden group's heading says so, open or folded, in place of who in it is asking, and
// its name gives way before that does.
func TestAHiddenGroupsHeading(t *testing.T) {
	const long = "the warehouse and every one of its yards"
	c := orderedCatalog()
	c.Groups[0] = project.Group{Name: long, Hidden: true}
	c.Projects[0].Group, c.Projects[1].Group = long, long
	for _, colourless := range []bool{false, true} {
		for width, want := range map[int]string{100: "THE WAREHOUSE AND EVERY ONE OF ITS YARDS  5   hidden", 44: "THE WAREHOUSE AND EVER…  5   hidden", 33: "THE WAREHOU…  5   hidden", 32: "THE WAREHOUSE AND E…  5"} {
			m := listModel(t, prefs.ModeByGroup, width, 40, orderedSessions(), c)
			m.colourless = colourless
			if got := headingRow(t, m, groupLine(long)); got != "  ▶ "+want {
				t.Errorf("at %d cells it reads %q, want %q", width, got, "  ▶ "+want)
			}
			if got := headingRow(t, folding(t, m, groupLine(long)), groupLine(long)); got != "  ▼ "+want {
				t.Errorf("open at %d cells it reads %q, want %q", width, got, "  ▼ "+want)
			}
		}
	}
}

func TestAHiddenGroupsHeadingIsMuted(t *testing.T) {
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), orderedCatalog("acme"))
		m.themeState.active = th
		m.highlight(lineID{lineSession, "chart"})
		row, _, _ := strings.Cut(listView(m), "\n")
		if muted := strings.ReplaceAll(inkedAs(t, row, th.TextMuted), "|", ""); muted != "▶ ACME  5   hidden" {
			t.Errorf("of %q %q is muted, want all of it", ansi.Strip(row), muted)
		}
		if inkedAs(t, row, th.AccentPrimary) != "" || strings.Contains(row, "\x1b[1") {
			t.Errorf("it is drawn as one that shows is: %q", row)
		}
		m.highlight(groupLine("acme"))
		row, _, _ = strings.Cut(listView(m), "\n")
		if quiet := strings.ReplaceAll(inkedAs(t, row, th.TextTertiary), "|", ""); quiet != "▶ ACME  5   hidden" {
			t.Errorf("highlighted, %q is in the quiet ink of that row, want all of it", quiet)
		}
	})
}

// A group that can't be changed says why, and the list stays.
func TestAGroupThatCantBeHiddenSaysWhy(t *testing.T) {
	m, _, hider := byGroupModel(t)
	hider.err = errors.New("projects.json is held by another program")
	m, cmd := pressKeys(m, keyH)
	m = settledAll(t, m, cmd)
	if !strings.Contains(bandText(m), hider.err.Error()) {
		t.Errorf("the band reads %q, want why", bandText(m))
	}
}

// Nothing a session can have done to it can be done to a line that stands for
// some.
func TestAHeadingIsNoSession(t *testing.T) {
	for on, order := range map[lineID]prefs.SessionListMode{groupLine("acme"): prefs.ModeByGroup, stateAsking.line(): prefs.ModeByState} {
		for _, press := range []tea.KeyPressMsg{press('z'), press('k'), press('r'), press('e'), press('m')} {
			m, _, _ := byGroupModel(t)
			snoozer := &snoozerStub{}
			m.sessionSnoozer, m.sessionKiller, m.sessionLabeller = snoozer, &killerStub{}, &recordingLabeller{}
			m.history, m.projectEditor, m.aliasEditor = newPreviewHistory(keymapParityHistory{}), stubProjectEditor{}, stubAliasEditor{}
			m.sessionListMode = order
			m.rebuildSessionList()
			m.sessionList.moveTo(on)
			m, cmd := pressKeys(m, press)
			if cmd != nil || m.Selected() != "" || m.modal != modalNone || m.activePage != PageSessions || len(snoozer.snoozed(m))+len(m.selectedSessions) != 0 {
				t.Errorf("%s on %+v did something: command %v, selected %q, modal %v, page %v, %d snoozed, %d picked",
					press, on, cmd != nil, m.Selected(), m.modal, m.activePage, len(snoozer.snoozed(m)), len(m.selectedSessions))
			}
			requireOn(t, m, on)
		}
	}
}

// Groups are told apart in the folds as the groups themselves are, by no case.
func TestFoldsAsSaved(t *testing.T) {
	f := foldsFrom(prefs.Folds{Folded: []string{"Lumen", "acme"}, States: []string{"asleep"}})
	if want := (prefs.Folds{Folded: []string{"acme", "lumen"}, States: []string{"asleep"}}); !reflect.DeepEqual(f.saved(), want) {
		t.Errorf("saved as %+v, want %+v", f.saved(), want)
	}
	if opened := f.with(groupLine("ACME"), false); opened[groupLine("acme")] || !f[groupLine("acme")] {
		t.Error("opening a group must open it in the folds given back, and leave the ones there were")
	}
}

// Behind a filter no order or group shows, and the footer doesn't name g.
func TestTheGroupsCardOpensOnlyOverTheWholeList(t *testing.T) {
	m, _, _ := byGroupModel(t, "Lumen")
	if over, _ := pressKeys(m, keyG); over.modal != modalGroups {
		t.Fatalf("g opened modal %v, want the groups card", over.modal)
	}
	m, _ = pressKeys(m, keySlash, press('d'), keyEnter)
	if over, _ := pressKeys(m, keyG); over.modal != modalNone {
		t.Errorf("behind a filter g opened modal %v", over.modal)
	}
}

// The picker's part in it is over as it closes, so what stores the change moves the
// fold.
func TestAFoldGoesWithItsGroup(t *testing.T) {
	fold := prefs.Folds{Folded: []string{"harbour"}}
	const folded = `{"folds":{"folded":["harbour"]}}`
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want prefs.Folds
	}{
		"renamed":                {slices.Concat([]tea.KeyPressMsg{keyG, keyDown, press('e')}, renamingTo("quay")), prefs.Folds{Folded: []string{"quay"}}},
		"deleted":                {[]tea.KeyPressMsg{keyG, keyDown, press('d'), press('y')}, prefs.Folds{}},
		"deleted and made again": {slices.Concat([]tea.KeyPressMsg{keyG, keyDown, press('d'), press('y'), press('n')}, entering("harbour")), prefs.Folds{}},
	} {
		for _, closed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, closed first %v", name, closed), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					store := prefs.NewStore(writtenPrefsFile(t, folded))
					c.foldPersister, c.folds = store, foldsFrom(fold)
					c.press(tt.keys...)
					if closed {
						close(c.store.held)
						c.SeeThrough(io.Discard)
						for _, answer := range c.parked {
							<-answer
						}
					} else {
						c.release()
						if got := c.folds.saved(); fmt.Sprint(got) != fmt.Sprint(tt.want) {
							c.Errorf("here %+v is folded, want %+v", got, tt.want)
						}
					}
					if got, err := store.LoadFolds(); err != nil || fmt.Sprint(got) != fmt.Sprint(tt.want) {
						c.Errorf("kept %+v, %v; want %+v", got, err, tt.want)
					}
				})
			})
		}
	}

	t.Run("one that couldn't be deleted keeps it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			keeper := &foldKeeper{was: fold}
			c.foldPersister, c.folds, c.store.deleteErr = keeper, foldsFrom(fold), errDisk
			c.press(keyG, keyDown, press('d'), press('y'))
			c.reads()
			c.release()
			if len(keeper.kept) != 0 || !c.folds[groupLine("harbour")] {
				c.Errorf("kept %+v, and here %+v is folded; want harbour folded still", keeper.kept, c.folds.saved())
			}
		})
	})

	t.Run("one made has none of an old one's", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			keeper := &foldKeeper{was: prefs.Folds{Folded: []string{"", "acme"}}}
			c.foldPersister = keeper
			c.press(before(entering("acme"), keyG, press('n'))...)
			c.release()
			if want := (prefs.Folds{Folded: []string{""}}); fmt.Sprint(keeper.was) != fmt.Sprint(want) {
				c.Errorf("kept %+v, want %+v", keeper.was, want)
			}
		})
	})
}

func writtenPrefsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAGroupRenamedKeepsItsFold(t *testing.T) {
	for name, tt := range map[string]struct {
		refused bool
		want    prefs.Folds
	}{
		"stored":  {false, prefs.Folds{Folded: []string{"quay"}}},
		"refused": {true, prefs.Folds{Folded: []string{"harbour"}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				kept := prefs.Folds{Folded: []string{"harbour"}}
				keeper := &foldKeeper{was: kept}
				c.foldPersister, c.folds = keeper, foldsFrom(kept)
				c.renameToQuay()
				if len(keeper.kept) != 0 || !c.folds[groupLine("harbour")] {
					c.Errorf("kept %+v before it is stored, and folded are %+v", keeper.kept, c.folds)
				}
				if tt.refused {
					c.elsewhere(addQuay(c.home))
				}
				c.release()
				if fmt.Sprint(keeper.was) != fmt.Sprint(tt.want) || fmt.Sprint(c.folds.saved()) != fmt.Sprint(tt.want) {
					c.Errorf("kept are %+v, and here %+v; want %+v", keeper.was, c.folds.saved(), tt.want)
				}
			})
		})
	}
}
