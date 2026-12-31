package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
)

// headerOn is the row the header is drawn on, and its text there.
func headerOn(t *testing.T, m Model) (y int, text []rune) {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if strings.Contains(line, headerCaret) {
			return y, []rune(line)
		}
	}
	t.Fatalf("no header is drawn:\n%s", ansi.Strip(m.View().Content))
	return 0, nil
}

// orderAt is the first cell the order called name is drawn on.
func orderAt(t *testing.T, m Model, name string) (x, y int) {
	t.Helper()
	y, text := headerOn(t, m)
	before, _, drawn := strings.Cut(string(text), name)
	if !drawn {
		t.Fatalf("the header is %q, want %q in it", string(text), name)
	}
	return len([]rune(before)), y
}

func tappedAt(t *testing.T, m Model, x, y int) (Model, tea.Cmd) {
	t.Helper()
	m, _ = pointerUpdate(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return pointerUpdate(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// inOrder is a picker w cells wide in order, with somewhere to keep it, and two groups
// folded, the last among them. From that one, which no other order has a line for or
// after, the highlight goes to the last session: another by state than by most recent.
func inOrder(t *testing.T, order prefs.SessionListMode, w int) (Model, *fakeModePersister) {
	t.Helper()
	oldest := in(notes, doing("attic", agents.Shell, 90*time.Hour))
	m := listModel(t, order, w, 40, append(without(orderedSessions(), "wedge"), oldest), orderedCatalog())
	kept := &fakeModePersister{}
	m.modePersister, m.history = kept, newPreviewHistory(keymapParityHistory{})
	m.folds = m.folds.with(groupLine("Lumen"), true).with(groupLine(""), true)
	m.rebuildSessionList()
	return m, kept
}

// From whatever line of the list, a tap leaves it as pressing s until the order came
// round would.
func TestATapOnAnOrderDoesAsTheOrderKeyWould(t *testing.T) {
	for i, from := range orderNames {
		for steps := 1; steps < len(orderNames); steps++ {
			to := orderNames[(i+steps)%len(orderNames)]
			t.Run(from.name+", to "+to.name, func(t *testing.T) {
				start, _ := inOrder(t, from.order, 73)
				for _, on := range start.look().stops() {
					m, kept := inOrder(t, from.order, 73)
					m.sessionList.moveTo(on)
					m.setFlash("something to say")
					stepped := m
					stepped.modePersister = nil
					for range steps {
						stepped, _ = pressKeys(stepped, keyS)
					}

					x, y := orderAt(t, m, to.name)
					m, cmd := tappedAt(t, m, x, y)
					if m.sessionListMode != to.order || cmd != nil {
						t.Fatalf("on %v the order is %s, running %v; want %s and nothing run", on, m.sessionListMode, cmd != nil, to.order)
					}
					if kept.calls != 1 || kept.last != to.order {
						t.Errorf("on %v it kept %s over %d writes, want %s kept once", on, kept.last, kept.calls, to.order)
					}
					if got, want := idOf(m.highlighted()), idOf(stepped.highlighted()); got != want {
						t.Errorf("on %v the highlight went to %v, want %v as s would have it", on, got, want)
					}
					if got, want := m.View().Content, stepped.View().Content; got != want {
						t.Errorf("on %v it draws\n%s\nwant, as after s,\n%s", on, ansi.Strip(got), ansi.Strip(want))
					}
				}
			})
		}
	}
}

// Before the picker has settled on what it opens with, the first step of the order finds
// the highlight chosen by no one, and the next finds the user begun.
func TestTwoOrdersOnBeforeThePickerHasSettled(t *testing.T) {
	m := coldBootInterim(t, orderedSessions())
	m.moveSessionCursor("banner")
	want, _ := pressKeys(m, keyS, keyS)
	x, y := orderAt(t, m, "most recent")
	tapped, _ := tappedAt(t, m, x, y)
	back, _ := pressKeys(m, keyShiftTab)
	for name, got := range map[string]Model{"a tap": tapped, "shift+tab": back} {
		if got.sessionListMode != prefs.ModeMostRecent || got.highlighted() == nil || idOf(got.highlighted()) != idOf(want.highlighted()) {
			t.Errorf("%s went to %v in %s, want %v in most recent, as s twice does", name, idOf(got.highlighted()), got.sessionListMode, idOf(want.highlighted()))
		}
	}
}

// All four are named, and take a tap, from the very width they fit in, a phone's among
// those wider.
func TestTheNarrowestHeaderThatNamesTheFourOrders(t *testing.T) {
	const fits, phone = 2 + len("P O R T A L |") + 2 + len(" all  by state  by group  most recent ") + 2, 73
	if fits > phone {
		t.Errorf("the four take %d cells, want a phone's %d to name them", fits, phone)
	}
	m, _ := inOrder(t, prefs.ModeByState, fits)
	for _, o := range orderNames {
		x, y := orderAt(t, m, o.name)
		if got, _ := tappedAt(t, m, x, y); got.sessionListMode != o.order {
			t.Errorf("at %d cells a tap on %q left it in %s", fits, o.name, got.sessionListMode)
		}
	}
	m, _ = inOrder(t, prefs.ModeByState, fits-1)
	if _, text := headerOn(t, m); strings.Contains(string(text), "by group") || !strings.Contains(string(text), " by state ") {
		t.Errorf("at %d cells the header is %q, want the order in use alone", fits-1, string(text))
	}
}

// A tap takes the cells the name is drawn on with a chip's own ends, and no others.
func TestOnlyWhatIsDrawnOfTheOrdersTakesATap(t *testing.T) {
	type size struct{ w, h int }
	// The terminals Portal is used on, a phone's first, then every width from too narrow
	// for one name to wide enough for four.
	sizes := []size{{73, 61}, {73, 36}, {138, 30}, {138, 15}, {108, 44}, {108, 24}, {173, 53}, {109, 53}}
	for w := 18; w <= 58; w++ {
		sizes = append(sizes, size{w, 24})
	}
	for _, s := range sizes {
		w, h := s.w, s.h
		for _, in := range orderNames {
			t.Run(fmt.Sprintf("%dx%d, %s", w, h, in.name), func(t *testing.T) {
				m, _ := inOrder(t, in.order, w)
				m = stood(resizedTo(t, m, w, h))
				head, text := headerOn(t, m)
				want := map[int]prefs.SessionListMode{}
				for _, o := range orderNames {
					if before, _, drawn := strings.Cut(string(text), " "+o.name+" "); drawn {
						for x := range len(o.name) + 2 {
							want[len([]rune(before))+x] = o.order
						}
					}
				}
				for x := range min(w, 60) { // The last of them ends short of that.
					to, on := want[x]
					if !on {
						to = in.order
					}
					if got, _ := tappedAt(t, m, x, head); got.sessionListMode != to {
						t.Fatalf("a tap at %d put it in %s, want %s\n%s", x, got.sessionListMode, to, string(text))
					}
				}
			})
		}
	}
}

func TestATapOnTheOrderInUseDoesNothing(t *testing.T) {
	for _, o := range orderNames {
		m, kept := inOrder(t, o.order, 73)
		m.moveSessionCursor("hero")
		m.setFlash("something to say")
		x, y := orderAt(t, m, o.name)
		after, cmd := tappedAt(t, m, x, y)
		if after.View().Content != m.View().Content || cmd != nil || kept.calls != 0 {
			t.Errorf("a tap on %q changed something, keeping it %d times", o.name, kept.calls)
		}
	}
}

func TestATapWhereAnOrderWasDrawnDoesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		w     int
		cover func(t *testing.T, m Model) Model
	}{
		"the find box open": {120, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, keySlash); return m }},
		"a filter typed":    {120, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, keySlash, press('e')); return m }},
		"a filter applied":  {120, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, keySlash, press('e'), keyTab); return m }},
		"a pick":            {120, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, press('m')); return m }},
		"the help":          {120, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, press('?')); return m }},
		"a prompt": {120, func(_ *testing.T, m Model) Model {
			m.sessionKiller = &killerStub{}
			m, _ = pressKeys(m, press('k'))
			return m
		}},
		"the themes": {120, func(t *testing.T, m Model) Model {
			m.themeState.source = themesIn(t, t.TempDir())
			m, _ = pressKeys(m, press('t'))
			return m
		}},
		"a card": {120, func(_ *testing.T, m Model) Model {
			m.sessionCreator, m.projectStore = quietCreator{}, stubProjectStore{}
			m, _ = pressKeys(m, press('n'))
			return m
		}},
		"the preview over the whole screen": {73, func(_ *testing.T, m Model) Model { m, _ = pressKeys(m, keySpace); return m }},
		"windows opening": {120, func(_ *testing.T, m Model) Model {
			m.burstPending, m.burstTotal = true, 3
			return m
		}},
		"a session still to be asked of": {120, func(_ *testing.T, m Model) Model { m.sessionAsk = SessionAsk{Session: "hero", Kill: true}; return m }},
	} {
		t.Run(name, func(t *testing.T) {
			m, kept := inOrder(t, prefs.ModeByState, tt.w)
			m.moveSessionCursor("hero")
			before := m.look()
			x, y := orderAt(t, m, "most recent")
			m = tt.cover(t, m)
			if now := m.look(); m.sessionListMode != prefs.ModeByState || now.highlighted != before.highlighted && !now.typing && !m.finding() {
				t.Fatal("what goes over the list changed it, so this proves nothing")
			}
			if after, _ := tappedAt(t, m, x, y); after.sessionListMode != prefs.ModeByState || kept.calls != 0 {
				t.Errorf("a tap put the list in %s, kept %d times", after.sessionListMode, kept.calls)
			}
		})
	}
}

func TestATapOnAnOrderWithThePreviewBesideTheList(t *testing.T) {
	m, _ := inOrder(t, prefs.ModeByState, 120)
	m.moveSessionCursor("hero")
	m, _ = pressKeys(m, keySpace)
	if m.previewForm() != previewBeside {
		t.Fatal("the preview isn't beside the list, so this proves nothing")
	}
	x, y := orderAt(t, m, "most recent")
	m, _ = tappedAt(t, m, x, y)
	if got := selectedSessionName(t, m); m.sessionListMode != prefs.ModeMostRecent || got != "hero" || m.previewForm() != previewBeside {
		t.Errorf("the order is %s, on %s, want most recent with hero still previewed", m.sessionListMode, got)
	}
}

func TestATapThatMissesAnOrderDoesNothing(t *testing.T) {
	m, _ := inOrder(t, prefs.ModeByState, 73)
	x, y := orderAt(t, m, "by group")
	other, _ := orderAt(t, m, "most recent")
	for name, tap := range map[string][2]tea.Mouse{
		"let go on another order": {{X: x, Y: y, Button: tea.MouseLeft}, {X: other, Y: y, Button: tea.MouseLeft}},
		"let go under it":         {{X: x, Y: y, Button: tea.MouseLeft}, {X: x, Y: y + 1, Button: tea.MouseLeft}},
		"over it":                 {{X: x, Y: y - 1, Button: tea.MouseLeft}, {X: x, Y: y - 1, Button: tea.MouseLeft}},
		"under it":                {{X: x, Y: y + 1, Button: tea.MouseLeft}, {X: x, Y: y + 1, Button: tea.MouseLeft}},
		"the right button":        {{X: x, Y: y, Button: tea.MouseRight}, {X: x, Y: y, Button: tea.MouseRight}},
	} {
		t.Run(name, func(t *testing.T) {
			down, _ := pointerUpdate(t, m, tea.MouseClickMsg(tap[0]))
			if up, _ := pointerUpdate(t, down, tea.MouseReleaseMsg(tap[1])); up.sessionListMode != prefs.ModeByState {
				t.Errorf("it put the list in %s", up.sessionListMode)
			}
		})
	}
}

// A tap on an order means what the user saw there, as one on a row does.
func TestATapOnAnOrderAsTheScreenChanges(t *testing.T) {
	x, y := orderAt(t, watchedList(t, workingSessions(4)...).Model, "by group")
	down, up := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	narrower := tea.WindowSizeMsg{Width: 45, Height: 40}
	moved := SessionsMsg{Sessions: workingSessions(2)}
	for name, tt := range map[string]struct {
		opens []tea.Msg // Before it all, long enough ago.
		does  []tea.Msg
		want  prefs.SessionListMode
	}{
		"the list moved as it came":         {nil, []tea.Msg{moved, down, up}, prefs.ModeByGroup},
		"the list moved under the finger":   {nil, []tea.Msg{down, moved, up}, prefs.ModeByGroup},
		"the names went as it came":         {nil, []tea.Msg{narrower, down, up}, prefs.ModeMostRecent},
		"the names went under the finger":   {nil, []tea.Msg{down, narrower, up}, prefs.ModeMostRecent},
		"the names came as it did":          {[]tea.Msg{narrower}, []tea.Msg{tea.WindowSizeMsg{Width: 120, Height: 40}, down, up}, prefs.ModeMostRecent},
		"a pick begun since the list moved": {nil, []tea.Msg{moved, press('m'), down, up}, prefs.ModeMostRecent},
		"a pick over since the list moved":  {[]tea.Msg{press('m')}, []tea.Msg{moved, keyEsc, down, up}, prefs.ModeByGroup},
		"a pick begun under the finger":     {nil, []tea.Msg{down, press('m'), up}, prefs.ModeMostRecent},
		"the whole-screen preview went by itself": {
			[]tea.Msg{tea.WindowSizeMsg{Width: 73, Height: 40}, keySpace},
			[]tea.Msg{tea.WindowSizeMsg{Width: 120, Height: 40}, down, up}, prefs.ModeMostRecent,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, workingSessions(4)...)
			p.history = newPreviewHistory(keymapParityHistory{})
			for _, msg := range tt.opens {
				p.Model = asModel(t, dropCmd(p.Update(msg)))
			}
			*p.now = p.now.Add(time.Second)
			for _, msg := range tt.does {
				p.Model = asModel(t, dropCmd(p.Update(msg)))
			}
			if p.sessionListMode != tt.want {
				t.Errorf("the tap left the list in %s, want %s", p.sessionListMode, tt.want)
			}
		})
	}
}
