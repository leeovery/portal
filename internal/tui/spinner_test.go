package tui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
)

// drawsSpinner reports whether the screen shows a mark that spins, read off the screen
// itself: it is drawn otherwise on the next frame.
func drawsSpinner(m Model) bool {
	turned := m
	turned.spinner.frame = m.spinner.frame.next()
	return m.View().Content != turned.View().Content
}

// requireSpins holds m to drawing a mark that spins, and ticking, or to neither.
func requireSpins(t *testing.T, m Model, want bool) {
	t.Helper()
	if draws := drawsSpinner(m); draws != want || m.spinner.spinning != want {
		t.Fatalf("a mark that spins is drawn %v, ticking %v, want both %v:\n%s", draws, m.spinner.spinning, want, drawn(m))
	}
	turned, next := m.Update(spinMsg{gen: m.spinner.gen})
	if moved := asModel(t, turned).spinner.frame != m.spinner.frame; moved != want || (next != nil) != want {
		t.Errorf("a tick turned it %v, with another to come %v, want both %v", moved, next != nil, want)
	}
}

// oneWorking is a picker of 30 sessions, the newest of them alone at work, in the group
// acme, the highlight on it.
func oneWorking(t *testing.T, order prefs.SessionListMode, w, h int) Model {
	t.Helper()
	m := listModel(t, order, w, h, oneAtWork(), orderedCatalog())
	m.themeState.source = themesIn(t, t.TempDir())
	m.sessionKiller, m.projectStore, m.folders = &killerStub{}, stubProjectStore{}, &fakeFolders{}
	m.sessionCreator, m.groupEditor = &recordingCreator{}, &groupHiderStub{}
	m.moveSessionCursor("api")
	return m
}

func oneAtWork() []Session {
	sessions := []Session{in(acmeAPI, doing("api", agents.Working, time.Minute))}
	for i := range 29 {
		sessions = append(sessions, in(notes, doing(fmt.Sprintf("note%02d", i), agents.Waiting, time.Duration(i+2)*time.Hour)))
	}
	return sessions
}

func byKeys(keys ...tea.KeyPressMsg) func(*testing.T, Model) Model {
	return func(_ *testing.T, m Model) Model {
		for _, key := range keys {
			m = stood(first(pressKeys(m, key)))
		}
		return m
	}
}

func byMsg(msg tea.Msg) func(*testing.T, Model) Model {
	return func(t *testing.T, m Model) Model { return stood(asModel(t, dropCmd(m.Update(msg)))) }
}

func TestAMarkSpinsOnlyWhileItIsOnScreen(t *testing.T) {
	hiding := func(groups ...string) tea.Msg {
		catalog := orderedCatalog(groups...)
		return ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups}
	}
	typing := func(text string) []tea.KeyPressMsg {
		keys := []tea.KeyPressMsg{keySlash}
		for _, r := range text {
			keys = append(keys, keyRune(r))
		}
		return keys
	}
	times := func(n int, key tea.KeyPressMsg) []tea.KeyPressMsg { return slices.Repeat([]tea.KeyPressMsg{key}, n) }
	for name, tt := range map[string]struct {
		order       prefs.SessionListMode
		w, h        int
		goes, comes func(*testing.T, Model) Model
	}{
		"its session stops working": {
			goes:  byMsg(SessionsMsg{Sessions: at(oneAtWork(), "api", agents.Waiting, 0)}),
			comes: byMsg(SessionsMsg{Sessions: oneAtWork()}),
		},
		"its session ends": {
			goes:  byMsg(SessionsMsg{Sessions: without(oneAtWork(), "api")}),
			comes: byMsg(SessionsMsg{Sessions: oneAtWork()}),
		},
		"scrolled off":            {h: 20, goes: byKeys(times(25, keyDown)...), comes: byKeys(times(25, keyUp)...)},
		"folded away by state":    {order: prefs.ModeByState, goes: byKeys(keyUp, keyEnter), comes: byKeys(keyEnter)},
		"folded away by group":    {order: prefs.ModeByGroup, goes: byKeys(keyUp, keyEnter), comes: byKeys(keyEnter)},
		"in a hidden group":       {order: prefs.ModeByGroup, goes: byMsg(hiding("acme")), comes: byMsg(hiding())},
		"filtered out":            {goes: byKeys(typing("note")...), comes: byKeys(keyEsc)},
		"filtered out with all":   {goes: byKeys(typing("zz")...), comes: byKeys(keyEsc)},
		"under help":              {goes: byKeys(keyRune('?')), comes: byKeys(keyEsc)},
		"under the kill prompt":   {goes: byKeys(keyRune('k')), comes: byKeys(keyEsc)},
		"under the new session":   {goes: byKeys(keyRune('n')), comes: byKeys(keyEsc)},
		"under the groups":        {goes: byKeys(keyRune('g')), comes: byKeys(keyEsc)},
		"under the themes":        {w: 28, h: 16, goes: byKeys(keyRune('t')), comes: byKeys(keyEsc)},
		"on too short a terminal": {goes: byMsg(tea.WindowSizeMsg{Width: 120, Height: 5}), comes: byMsg(tea.WindowSizeMsg{Width: 120, Height: 40})},
		"under a signpost": {
			goes: func(t *testing.T, m Model) Model {
				m.signpostAsk, m.openingSettled = Signpost{Session: "api"}, false
				return byMsg(SessionsMsg{Sessions: oneAtWork()})(t, m)
			},
			comes: byKeys(keyEsc),
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := oneWorking(t, cmp.Or(tt.order, prefs.ModeMostRecent), cmp.Or(tt.w, 120), cmp.Or(tt.h, 40))
			requireSpins(t, m, true)
			begun := m.spinner.gen

			m = tt.goes(t, m)
			requireSpins(t, m, false)
			m = tt.comes(t, m)
			requireSpins(t, m, true)

			if late, next := m.Update(spinMsg{gen: begun}); next != nil || asModel(t, late).spinner.frame != m.spinner.frame {
				t.Error("a tick from before it went turned it, beside its own")
			}
		})
	}
}

func TestAMarkSpinsOnNoScreenBeforeTheListNorAsThePickerGoes(t *testing.T) {
	m := Build(Deps{Lister: fakeLister{}, ProgressReceiver: func() tea.Msg { return nil }})
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: oneAtWork(), beforeRestore: true})))
	requireSpins(t, m, false)

	m = Build(Deps{Lister: fakeLister{}, Theme: testBuiltinPair(t)})
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: oneAtWork()})))
	requireSpins(t, m, false) // It is yet to know whether the terminal is light or dark.
	requireSpins(t, byMsg(appearanceTimeoutMsg{})(t, m), true)

	m = oneWorking(t, prefs.ModeMostRecent, 120, 40)
	if m, _ = pressKeys(m, keyRune('q')); m.spinner.spinning {
		t.Error("the picker on its way out, its marks still spin")
	}
	if _, next := m.Update(spinMsg{gen: m.spinner.gen}); next != nil {
		t.Error("a tick on its way as the picker quit asked for another")
	}
}

// The preview's title has the mark too, and may show it where the row doesn't: over the
// whole screen, and where a pre-flight found the session gone.
func TestAPreviewsTitleSpins(t *testing.T) {
	stage := func(w int) Model {
		m := oneWorking(t, prefs.ModeMostRecent, w, 40)
		m.history = newPreviewHistory(keymapParityHistory{})
		return byKeys(keySpace)(t, m)
	}
	m := stage(73)
	requireSpins(t, m, true)
	requireSpins(t, byKeys(keyDown)(t, m), false)
	requireSpins(t, byKeys(keyDown, keyUp)(t, m), true)
	requireSpins(t, byKeys(keyRune('?'))(t, m), true) // Help covers the middle alone.

	m = stage(120)
	m.goneFlagged = markedSet("api")
	m = byMsg(SessionsMsg{Sessions: oneAtWork()})(t, m)
	requireSpins(t, m, true)
	requireSpins(t, byKeys(keyRune('t'))(t, m), true) // The themes stand clear of the title.
}

var braille = regexp.MustCompile("[\u2801-\u28ff]")

func TestTheMarksSpinInStepThroughEachFrame(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	p.history = newPreviewHistory(keymapParityHistory{})
	p.Model, _ = pressKeys(p.Model, keySpace)
	for turn := range 2 * len(spinnerFrames) {
		want := slices.Repeat(spinnerFrames[turn%len(spinnerFrames):][:1], 4)
		if marks := braille.FindAllString(drawn(p.Model), -1); !slices.Equal(marks, want) {
			t.Fatalf("after %d turns the three rows and the title show %q, want %q", turn, marks, want)
		}
		p.Model = asModel(t, dropCmd(p.Update(spinMsg{gen: p.spinner.gen})))
	}
	// Help only says what each mark means.
	help, _ := pressKeys(asModel(t, dropCmd(p.Update(spinMsg{gen: p.spinner.gen}))), keyRune('?'))
	if marks := braille.FindAllString(drawn(help), -1); !slices.Equal(marks, spinnerFrames[:1]) {
		t.Errorf("help shows %q, want the first frame", marks)
	}
}

// However often the mark goes and comes back, one tick is on its way at a time.
func TestTheMarksNeverSpinTwiceAsFast(t *testing.T) {
	live(t, 120, workingSessions(2), func(p *livePicker) {
		for range 10 {
			p.press(keyRune('?'), keyEsc)
		}
		p.wait(spinEvery) // Those the first nine left land on nothing.
		p.told = 0

		p.wait(10 * spinEvery)
		if p.told != 10 {
			t.Errorf("%d ticks came in the time of ten frames, want ten", p.told)
		}

		p.press(keyRune('?'))
		p.wait(spinEvery)
		p.told = 0
		p.wait(time.Minute)
		if p.told != 0 {
			t.Errorf("%d ticks came in a minute under help, want none", p.told)
		}
	})
}

// Turning is no change to the list, whatever is up: it leaves no picture and no rest, and
// neither lists the sessions again nor tells their ages by another time.
func TestAMarkTurningChangesNothingElse(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	gen := p.watchGen
	was := drawn(p.Model)
	*p.now = p.now.Add(time.Hour)
	p.Model = asModel(t, dropCmd(p.Update(spinMsg{gen: p.spinner.gen})))

	if got := braille.ReplaceAllString(drawn(p.Model), spinnerFrames[0]); got != was {
		t.Errorf("the marks turned an hour on, the screen reads\n%s\nwant all but them as it was\n%s", got, was)
	}
	if len(p.pictures) != 0 || p.keysRest() || p.lastDrawn != nil || !p.unheard.IsZero() {
		t.Errorf("it left %d pictures, the keys resting %v", len(p.pictures), p.keysRest())
	}
	if p.watchGen != gen || p.lister.asked != 0 || p.watcher.looks != 0 {
		t.Errorf("it began watch %d of %d, listed %d times and looked %d", p.watchGen, gen, p.lister.asked, p.watcher.looks)
	}
}

// Whatever its size and what is over it, the screen ticks just while it shows a mark.
func TestTheTicksKeepToWhatEverySizeOfScreenDraws(t *testing.T) {
	over := map[string][]tea.KeyPressMsg{
		"the list": nil, "the preview": {keySpace}, "help over the preview": {keySpace, keyRune('?')},
		"the themes": {keyRune('t')}, "the themes over the preview": {keySpace, keyRune('t')},
	}
	for name, keys := range over {
		t.Run(name, func(t *testing.T) {
			for _, gone := range []map[string]struct{}{nil, markedSet("api")} {
				spun, still := 0, 0
				for _, w := range []int{1, 3, 5, 8, 24, 27, 28, 29, 30, 34, 63, 64, 99, 100, 120, 150, 173} {
					for _, h := range []int{1, 2, 3, 5, 7, 9, 12, 20, 40} {
						m := oneWorking(t, prefs.ModeMostRecent, w, h)
						m.history = newPreviewHistory(keymapParityHistory{})
						m.goneFlagged = gone
						m = byKeys(keys...)(t, byMsg(SessionsMsg{Sessions: oneAtWork()})(t, m))
						if draws := drawsSpinner(m); draws != m.spinner.spinning {
							t.Errorf("at %dx%d, gone %v, a mark that spins is drawn %v, ticking %v", w, h, gone != nil, draws, m.spinner.spinning)
						} else if draws {
							spun++
						} else {
							still++
						}
					}
				}
				if still == 0 || gone == nil && spun == 0 {
					t.Errorf("gone %v, %d sizes spun and %d didn't, want some of each", gone != nil, spun, still)
				}
			}
		})
	}
}
