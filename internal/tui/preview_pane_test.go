package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// livePicker is a picker as its program runs it, in a bubble of synctest's: each
// command on a goroutine of its own, and what it answers handed back in turn.
type livePicker struct {
	t *testing.T
	Model
	history *backendtest.Fake
	msgs    chan tea.Msg
	// told counts the messages its commands sent, each of which draws a frame.
	told int
}

// live runs test on a picker w cells wide over the sessions named, each showing
// its own name, re-read every second.
func live(t *testing.T, w int, sessions []Session, test func(p *livePicker)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		history := backendtest.New()
		for _, s := range sessions {
			history.Add(backend.Session{Name: s.Name})
			history.SetHistory(s.Name, []byte("the screen of "+s.Name))
		}
		m := Build(Deps{Lister: fakeLister{}, History: history, Creator: &recordingCreator{}, PreviewRefresh: PreviewRefreshEvery, InitialMode: prefs.ModeMostRecent})
		m = resizedTo(t, m, w, 30)
		m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: sessions})))
		p := &livePicker{t: t, Model: stood(m), history: history, msgs: make(chan tea.Msg, 100)}
		test(p)
		p.StopWatching()
	})
}

func (p *livePicker) send(msg tea.Msg) {
	p.t.Helper()
	updated, cmd := p.Update(msg)
	p.Model = asModel(p.t, updated)
	p.run(cmd)
}

func (p *livePicker) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				p.run(c)
			}
		default:
			p.msgs <- msg
		}
	}()
}

// wait lets d go by, taking in what the commands send meanwhile.
func (p *livePicker) wait(d time.Duration) {
	p.t.Helper()
	over := time.After(d)
	for {
		select {
		case msg := <-p.msgs:
			p.told++
			p.send(msg)
		case <-over:
			return
		}
	}
}

func (p *livePicker) press(keys ...tea.KeyPressMsg) {
	p.t.Helper()
	for _, key := range keys {
		p.send(key)
		p.wait(time.Millisecond)
	}
}

func (p *livePicker) reads() []string { return historyCalls(p.history) }

func (p *livePicker) shows(want ...string) {
	p.t.Helper()
	if got := previewBody(p.Model); !slices.Equal(got, want) {
		p.t.Errorf("the preview of %s shows %q, want %q", p.preview.session, got, want)
	}
}

func TestPreview_FollowsTheCursor(t *testing.T) {
	for name, width := range map[string]int{"beside the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			live(t, width, stepSessions("alpha", "bravo", "charlie"), func(p *livePicker) {
				p.press(keySpaceMsg())
				p.shows("the screen of alpha")

				p.press(keyDown)
				p.shows(previewLoading)
				p.wait(previewSettle)
				p.shows("the screen of bravo")

				p.press(keyUp)
				p.wait(previewSettle)
				p.shows("the screen of alpha")
			})
		})
	}
}

func TestPreview_AHeldArrowReadsNoSessionItPasses(t *testing.T) {
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	live(t, 120, stepSessions(names...), func(p *livePicker) {
		p.press(keySpaceMsg())
		for range 4 {
			p.send(keyDown)
			p.wait(40 * time.Millisecond)
		}
		p.wait(previewSettle)

		p.shows("the screen of echo")
		if got, want := p.reads(), []string{"alpha", "echo"}; !slices.Equal(got, want) {
			t.Errorf("read %v, want %v: none only passed", got, want)
		}
	})
}

// slowHistory answers for the session slow only once released.
type slowHistory struct {
	HistoryReader
	slow    string
	release chan struct{}
}

func (h slowHistory) History(ctx context.Context, name string, rows int) ([]byte, error) {
	vt, err := h.HistoryReader.History(ctx, name, rows)
	if name == h.slow {
		<-h.release
	}
	return vt, err
}

func TestPreview_AnAnswerThatComesLateLandsOnNoOtherSession(t *testing.T) {
	live(t, 120, stepSessions("alpha", "bravo"), func(p *livePicker) {
		release := make(chan struct{})
		p.Model.history.reader = slowHistory{HistoryReader: p.history, slow: "alpha", release: release}
		p.press(keySpaceMsg(), keyDown)
		p.wait(previewSettle)

		close(release)
		p.wait(100 * time.Millisecond)

		p.shows("the screen of bravo")
	})
}

// One already on its way as the preview turned lands on nothing too, back on
// the same session or not.
func TestPreview_AnAnswerOnItsWayAsItTurnedIsDropped(t *testing.T) {
	sessions := stepSessions("alpha", "bravo")
	m := modelWithSeams(t, sessions, historyFor(t, "superseded", sessions))
	m, read := pressKeys(m, keySpaceMsg())
	late := read()

	for name, keys := range map[string][]tea.KeyPressMsg{
		"to another session":  {keyDown},
		"there and back":      {keyDown, keyUp},
		"closed":              {keySpaceMsg()},
		"closed and reopened": {keySpaceMsg(), keySpaceMsg()},
	} {
		t.Run(name, func(t *testing.T) {
			turned, _ := pressKeys(m, keys...)
			if turned = deliver(t, turned, late); lastBodyRow(turned) == "superseded" {
				t.Error("the answer to the read before landed")
			}
		})
	}
}

func TestPreview_ReadsItsSessionAgainWhileOpen(t *testing.T) {
	live(t, 120, stepSessions("alpha"), func(p *livePicker) {
		p.press(keySpaceMsg())
		p.history.SetHistory("alpha", []byte("moved on"))
		p.wait(PreviewRefreshEvery)

		p.shows("moved on")
	})
}

// Each message a command sends redraws the screen, so a session nothing happens
// in is read, and nothing said.
func TestPreview_AnIdleSessionIsReadOnceASecondAndDrawnNoMore(t *testing.T) {
	live(t, 120, stepSessions("alpha"), func(p *livePicker) {
		p.press(keySpaceMsg())
		p.told = 0
		before := len(p.reads())

		p.wait(time.Minute)

		if reads := len(p.reads()) - before; reads < 59 || reads > 60 {
			t.Errorf("read %d times in a minute, want once a second", reads)
		}
		if p.told != 0 {
			t.Errorf("%d messages came of it, want none", p.told)
		}
	})
}

func TestPreview_ReadsNothingOffScreen(t *testing.T) {
	for name, tt := range map[string]struct{ hide, back tea.KeyPressMsg }{
		"under a modal": {keyRune('?'), keyEsc},
		"under a card":  {keyRune('n'), keyEsc},
		"closed":        {keySpaceMsg(), keySpaceMsg()},
	} {
		t.Run(name, func(t *testing.T) {
			live(t, 120, stepSessions("alpha"), func(p *livePicker) {
				p.press(keySpaceMsg(), tt.hide)
				hidden := len(p.reads())
				p.wait(time.Minute)
				if got := len(p.reads()); got != hidden {
					t.Errorf("read %d times out of sight", got-hidden)
				}

				p.press(tt.back)
				p.wait(PreviewRefreshEvery)
				if got := len(p.reads()); got == hidden {
					t.Error("back in sight, it is read no more")
				}
				p.shows("the screen of alpha")
			})
		})
	}

	t.Run("once the picker has ended", func(t *testing.T) {
		live(t, 120, stepSessions("alpha"), func(p *livePicker) {
			p.press(keySpaceMsg())
			p.StopWatching()
			ended := len(p.reads())
			p.wait(time.Minute)
			if got := len(p.reads()); got != ended {
				t.Errorf("read %d times after it", got-ended)
			}
		})
	})
}

// A preview only reads: it starts, wakes and tells nothing.
func TestPreview_AsksNothingOfASessionButItsHistory(t *testing.T) {
	sessions := stepSessions("alpha", "bravo")
	sessions[1].Asleep = true
	live(t, 120, sessions, func(p *livePicker) {
		p.history.Remove("bravo")
		p.transcripts = fakeTranscripts{}
		p.press(keySpaceMsg(), keyDown)
		p.wait(5 * time.Second)

		p.shows(previewNothingSaved)
		for _, call := range p.history.Calls() {
			if call.Op != backendtest.OpHistory {
				t.Errorf("the preview made the call %+v", call)
			}
		}
	})
}

// While a name is typed it shows the first match, its name in the title, though no row is
// highlighted, and with no match none.
func TestPreview_ShowsTheFirstMatchWhileFinding(t *testing.T) {
	live(t, 120, stepSessions("alpha", "bravo", "charlie"), func(p *livePicker) {
		p.press(keySpaceMsg(), keyRune('/'), keyRune('c'), keyRune('h'))
		p.wait(previewSettle)

		p.shows("the screen of charlie")
		if got := drawn(p.Model); !strings.Contains(got, "preview charlie") || p.highlighted() != nil {
			t.Errorf("want charlie in the title, and no row highlighted:\n%s", got)
		}
		p.press(keyRune('z'))
		p.wait(previewSettle)
		p.shows(previewNoSession)
		p.press(tea.KeyPressMsg{Code: tea.KeyBackspace}, keyEnter)
		p.wait(previewSettle)
		p.shows("the screen of charlie")
		if got := p.sessionList.FilterValue(); got != "ch" {
			t.Errorf("the filter holds %q, want what was typed", got)
		}
	})
}

func TestPreview_StaysWithItsSessionWhereverTheListPutsIt(t *testing.T) {
	live(t, 120, stepSessions("alpha", "bravo"), func(p *livePicker) {
		p.press(keySpaceMsg())
		reads := len(p.reads())
		p.send(SessionsMsg{Sessions: stepSessions("golf", "bravo", "alpha")})

		p.shows("the screen of alpha")
		if got := len(p.reads()); got != reads {
			t.Errorf("read %d times more as the list moved round it", got-reads)
		}
	})
}

// Read above its screen for as long as it shows its foot is a little of its
// history: all there is, once a second, would be work for as long as it is open.
func TestPreview_ReadsTheWholeHistoryOnlyOnceScrolled(t *testing.T) {
	rows := func(p *livePicker) int {
		calls := p.history.CallsTo(backendtest.OpHistory)
		return calls[len(calls)-1].Rows
	}
	live(t, 120, stepSessions("alpha"), func(p *livePicker) {
		p.history.SetHistory("alpha", []byte(numbered(1, 200)))
		p.press(keySpaceMsg())
		if got := rows(p); got != previewTail {
			t.Errorf("at the foot it asks for %d rows of history, want %d", got, previewTail)
		}
		p.press(shiftUp)
		if got := rows(p); got != 0 {
			t.Errorf("scrolled, it asks for %d rows, want 0, all there is", got)
		}
		p.press(keyEnd)
		p.wait(PreviewRefreshEvery)
		if got := rows(p); got != previewTail {
			t.Errorf("back at the foot it asks for %d rows, want %d", got, previewTail)
		}
	})
}

// tailedHistory answers a bounded read with the last of a history and the whole
// one with it all, as zmx does.
type tailedHistory struct{ lines []string }

func (h tailedHistory) History(_ context.Context, _ string, rows int) ([]byte, error) {
	lines := h.lines
	if rows > 0 {
		lines = lines[max(len(lines)-rows, 0):]
	}
	return []byte(strings.Join(lines, "\r\n")), nil
}

func TestPreview_ScrollingUpHoldsItsPlaceAsTheRestOfTheHistoryComes(t *testing.T) {
	live(t, 120, stepSessions("alpha"), func(p *livePicker) {
		p.Model.history.reader = tailedHistory{strings.Split(numbered(1, 3000), "\r\n")}
		p.press(keySpaceMsg())
		p.send(shiftUp)
		top := previewBody(p.Model)[0]
		p.wait(time.Millisecond)
		if got := previewBody(p.Model)[0]; got != top || len(p.preview.lines) != 3000 {
			t.Errorf("of %d lines the first in view is %q, want all 3000 and still %q", len(p.preview.lines), got, top)
		}

		p.press(keyEnd, keyHome)
		if got := previewBody(p.Model)[0]; got != "line 1" {
			t.Errorf("Home shows %q first, want the history's own first line", got)
		}
	})
}

func TestPreview_HoldsThePlaceTheUserScrolledTo(t *testing.T) {
	for name, next := range map[string]string{
		"as its session writes on":                      numbered(1, 205),
		"as a history at its cap loses its first lines": numbered(6, 205),
		"as a read fails":                               "",
	} {
		t.Run(name, func(t *testing.T) {
			live(t, 120, stepSessions("alpha"), func(p *livePicker) {
				p.history.SetHistory("alpha", []byte(numbered(1, 200)))
				p.press(keySpaceMsg(), shiftUp, shiftUp, shiftUp)
				top := previewBody(p.Model)[0]
				if next == "" {
					p.history.Fail(backendtest.OpHistory, backend.ErrTimeout)
				}
				p.history.SetHistory("alpha", []byte(next))
				p.wait(PreviewRefreshEvery)
				if got := previewBody(p.Model)[0]; got != top {
					t.Errorf("the first line in view is %q, want %q still", got, top)
				}
			})
		})
	}

	t.Run("and follows its foot again once back there", func(t *testing.T) {
		live(t, 120, stepSessions("alpha"), func(p *livePicker) {
			p.history.SetHistory("alpha", []byte(numbered(1, 200)))
			p.press(keySpaceMsg(), shiftUp, shiftDown)
			p.history.SetHistory("alpha", []byte(numbered(1, 205)))
			p.wait(PreviewRefreshEvery)
			if got := lastBodyRow(p.Model); got != "line 205" {
				t.Errorf("the last line is %q, want the session's own last", got)
			}
		})
	})
}

// Back at the foot by no key of the user's, it follows it again, and reads no more than
// the foot takes.
func TestPreview_FollowsTheFootOnceItIsInViewAgain(t *testing.T) {
	for name, reached := range map[string]func(*livePicker){
		"as the screen gains rows":       func(p *livePicker) { p.send(tea.WindowSizeMsg{Width: p.termWidth, Height: 40}) },
		"as its session clears a little": func(p *livePicker) { p.history.SetHistory("alpha", []byte(numbered(1, 190))) },
	} {
		for form, width := range map[string]int{"beside the list": 120, "over the whole screen": 73} {
			t.Run(name+", "+form, func(t *testing.T) {
				live(t, width, stepSessions("alpha"), func(p *livePicker) {
					p.history.SetHistory("alpha", []byte(numbered(1, 200)))
					p.press(keySpaceMsg(), shiftUp, shiftUp, shiftUp)
					reached(p)
					p.wait(2*PreviewRefreshEvery + time.Millisecond) // Clear of a read at the same instant.

					calls := p.history.CallsTo(backendtest.OpHistory)
					if got := calls[len(calls)-1].Rows; got != previewTail {
						t.Errorf("it asks for %d rows of history, want %d, as at its foot", got, previewTail)
					}
					p.history.SetHistory("alpha", []byte(numbered(1, 220)))
					p.wait(PreviewRefreshEvery)
					if got := lastBodyRow(p.Model); got != "line 220" {
						t.Errorf("the last line is %q, want the session's own last", got)
					}
				})
			})
		}
	}
}

func TestAnchoredLine(t *testing.T) {
	for name, tt := range map[string]struct {
		prev, next      []string
		top, near, want int
	}{
		"lines as far above as below are taken from above": {
			[]string{"p0", "p1", "p2", "a", "b", "c", "p6"}, []string{"n0", "a", "b", "c", "n4", "a", "b", "c", "n8"}, 3, 3, 1,
		},
		"lines showing nothing, blank or styling alone, anchor nothing": {
			[]string{"a", "", "\x1b[0m", " ", "b"}, []string{"", "\x1b[0m", " ", "c", "d", "e"}, 1, 1, 1,
		},
		"with no match it is where it's looked for": {[]string{"a", "b", "c"}, []string{"x", "y", "z"}, 0, 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			if got := anchoredLine(tt.prev, tt.next, tt.top, tt.near); got != tt.want {
				t.Errorf("anchoredLine(%q, %q, %d, %d) = %d, want %d", tt.prev, tt.next, tt.top, tt.near, got, tt.want)
			}
		})
	}
}

func TestPreview_ScrollKeys(t *testing.T) {
	for name, width := range map[string]int{"beside the list": 120, "over the whole screen": 73} {
		t.Run(name, func(t *testing.T) {
			sessions := stepSessions("alpha", "bravo")
			m := listModel(t, prefs.ModeMostRecent, width, 30, sessions, project.Catalog{})
			m.history = newPreviewHistory(historyFor(t, numbered(1, 200), sessions))
			m = openPreviewOn(t, m)
			room := m.previewRoom()
			foot, half := 200-room, room/2
			for _, step := range []struct {
				name string
				key  tea.KeyPressMsg
				want int
			}{
				{"shift+↑ a line up", shiftUp, foot - 1},
				{"ctrl+↑ a page up", ctrlUp, foot - 1 - room},
				{"shift+↓ a line down", shiftDown, foot - room},
				{"ctrl+↓ a page down", ctrlDown, foot},
				{"shift+↓ no further than the foot", shiftDown, foot},
				{"PgUp a page up", pgUp, foot - room},
				{"PgDn a page down", pgDown, foot},
				{"b a page up", keyRune('b'), foot - room},
				{"f a page down", keyRune('f'), foot},
				{"u half a page up", keyRune('u'), foot - half},
				{"d half a page down", keyRune('d'), foot},
				{"ctrl+u half a page up", ctrlU, foot - half},
				{"ctrl+d half a page down", ctrlD, foot},
				{"Home to the top", keyHome, 0},
				{"shift+↑ no further than the top", shiftUp, 0},
				{"PgUp no further than the top", pgUp, 0},
				{"PgDn a page from the top", pgDown, room},
				{"End to the foot", keyEnd, foot},
				{"PgDn no further than the foot", pgDown, foot},
			} {
				m, _ = pressKeys(m, step.key)
				if got := previewTop(m); got != step.want {
					t.Errorf("%s: the first line in view is %d, want %d", step.name, got, step.want)
				}
				if m.preview.session != "alpha" {
					t.Fatalf("%s: it moved the list, to %s", step.name, m.preview.session)
				}
			}
		})
	}
}

// ctrl and an arrow page the list only while there is no preview.
func TestCtrlArrowsPageTheListWithThePreviewClosed(t *testing.T) {
	m := listModel(t, prefs.ModeMostRecent, 120, 15, workingSessions(40), project.Catalog{})
	m.history = newPreviewHistory(historyFor(t, "hi", workingSessions(40)))

	paged, _ := pressKeys(m, ctrlDown)
	if paged.sessionList.Index() < 2 {
		t.Errorf("closed, ctrl+↓ moves the cursor to line %d, want a page on", paged.sessionList.Index())
	}
	m = openPreviewOn(t, m)
	if m, _ = pressKeys(m, ctrlDown); m.sessionList.Index() != 0 {
		t.Errorf("open, ctrl+↓ moves the cursor to line %d, want the list left alone", m.sessionList.Index())
	}
}

// Typed in the box a space is text to find by, first or last, and with the keys
// handed back to the list it opens the preview on the match.
func TestPreview_ASpaceIsTheFindBoxsUntilItHandsTheKeysBack(t *testing.T) {
	sessions := stepSessions("alpha", "bravo")
	m := listModel(t, prefs.ModeMostRecent, 120, 30, sessions, project.Catalog{})
	m.history = newPreviewHistory(historyFor(t, "hi", sessions))
	m, _ = pressKeys(m, keyRune('/'), keySpaceMsg(), keyRune('b'), keyRune('r'), keySpaceMsg())
	if got := m.sessionList.FilterValue(); got != " br " || m.previewForm() != previewNowhere {
		t.Fatalf("the box holds %q, the preview in form %d; want both spaces typed and none open", got, m.previewForm())
	}
	if m, _ = pressKeys(m, keyTab, keySpaceMsg()); m.previewForm() != previewBeside || m.preview.session != "bravo" {
		t.Errorf("Space on the list has the preview in form %d on %q, want it beside the list on bravo", m.previewForm(), m.preview.session)
	}
}

// j goes for good, and k is the list's kill, or nothing over the whole screen.
func TestPreview_JAndKScrollNothing(t *testing.T) {
	for _, form := range []previewForm{previewBeside, previewWhole} {
		for _, key := range "jk" {
			m := scrolledUpGuardModel(t, form)
			from := previewTop(m)
			if m, _ = pressKeys(m, keyRune(key)); previewTop(m) != from {
				t.Errorf("form %d: %c moved the view from line %d to %d", form, key, from, previewTop(m))
			}
		}
	}
}

// With no preview open its keys do nothing to the list.
func TestPreview_ItsScrollKeysDoNothingOnceItIsClosed(t *testing.T) {
	m, _, _ := previewedList(t, 120, 30, false)
	before := drawn(m)
	for _, key := range []tea.KeyPressMsg{pgUp, pgDown, keyRune('b'), keyRune('f'), keyRune('u'), keyRune('d'), ctrlU, ctrlD} {
		if after, cmd := pressKeys(m, key); cmd != nil || drawn(after) != before {
			t.Errorf("%s did something: a command %v, and drew\n%s", key, cmd != nil, drawn(after))
		}
	}
}

// Home and End are the text's while it is typed, as are the letters that page and the
// ctrl keys that edit it; shift and an arrow are not, nor a page's own keys.
func TestPreview_ScrollsWhileFinding(t *testing.T) {
	sessions := stepSessions("alpha", "bravo")
	m := listModel(t, prefs.ModeMostRecent, 120, 30, sessions, project.Catalog{})
	m.history = newPreviewHistory(historyFor(t, numbered(1, 200), sessions))
	m, _ = pressKeys(openPreviewOn(t, m), keyRune('/'), keyRune('a'))
	foot := previewTop(m)

	if m, _ = pressKeys(m, keyHome); previewTop(m) != foot {
		t.Errorf("Home scrolled the preview to %d", previewTop(m))
	}
	if m, _ = pressKeys(m, shiftUp); previewTop(m) != foot-1 {
		t.Errorf("shift+↑ left the first line in view at %d, want %d", previewTop(m), foot-1)
	}
	if m, _ = pressKeys(m, pgUp); previewTop(m) != foot-1-m.previewRoom() {
		t.Errorf("PgUp left the first line in view at %d, want a page up from %d", previewTop(m), foot-1)
	}
	if m, _ = pressKeys(m, pgDown, pgDown); previewTop(m) != foot {
		t.Errorf("PgDn left the first line in view at %d, want the foot, %d", previewTop(m), foot)
	}
	if !m.sessionList.SettingFilter() || m.sessionList.FilterValue() != "a" {
		t.Errorf("the filter holds %q, typing %v; want it as it was", m.sessionList.FilterValue(), m.sessionList.SettingFilter())
	}
	if m, _ = pressKeys(m, keyEnd, keyRune('b'), keyRune('f'), keyRune('u'), keyRune('d')); m.sessionList.FilterValue() != "abfud" {
		t.Errorf("b, f, u and d leave the box holding %q, want them typed", m.sessionList.FilterValue())
	}
	if m, _ = pressKeys(m, ctrlU); m.sessionList.FilterValue() != "" {
		t.Errorf("ctrl+u left the box holding %q, want it to clear what is typed", m.sessionList.FilterValue())
	}
}

// Its keys act on what the user saw it show: one pressed as another session took
// its place does nothing.
func TestPreview_AKeyMeantForTheSessionBeforeDoesNothing(t *testing.T) {
	live(t, 120, stepSessions("alpha", "bravo"), func(p *livePicker) {
		p.history.SetHistory("bravo", []byte(numbered(1, 200)))
		p.press(keySpaceMsg())
		p.wait(time.Second)
		p.send(SessionsMsg{Sessions: stepSessions("bravo")})
		p.wait(previewSettle + time.Millisecond)
		foot := previewTop(p.Model)

		if p.press(keyHome); previewTop(p.Model) != foot {
			t.Errorf("pressed as alpha went, Home scrolled bravo to %d", previewTop(p.Model))
		}
		p.wait(moveSettle)
		if p.press(keyHome); previewTop(p.Model) != 0 {
			t.Errorf("pressed a moment on, Home left bravo at %d", previewTop(p.Model))
		}
	})
}

func TestPreview_ASessionNotAnswering(t *testing.T) {
	t.Run("listed so, it says so at once, dialling it only a moment later, and shows it once it answers", func(t *testing.T) {
		live(t, 120, notAnswering(stepSessions("alpha")...), func(p *livePicker) {
			p.press(keySpaceMsg())
			p.shows(previewNotAnswering)
			if got := p.reads(); len(got) != 0 {
				t.Errorf("read %v as it opened, want none", got)
			}
			p.wait(PreviewRefreshEvery)
			p.shows("the screen of alpha")
		})
	})

	t.Run("failing before anything came says why, and failing after leaves what came", func(t *testing.T) {
		live(t, 120, stepSessions("alpha"), func(p *livePicker) {
			p.history.Fail(backendtest.OpHistory, backend.ErrTimeout)
			p.press(keySpaceMsg())
			p.shows(previewNotAnswering)
			p.history.Fail(backendtest.OpHistory, nil)
			p.wait(PreviewRefreshEvery)
			p.shows("the screen of alpha")
			p.history.Fail(backendtest.OpHistory, backend.ErrTimeout)
			p.wait(PreviewRefreshEvery)
			p.shows("the screen of alpha")
		})
	})

	t.Run("one that has ended says so in place of its screen", func(t *testing.T) {
		live(t, 120, stepSessions("alpha"), func(p *livePicker) {
			p.press(keySpaceMsg())
			p.history.Remove("alpha")
			p.wait(PreviewRefreshEvery)
			p.shows(previewSessionGone)
		})
	})
}

// One snoozed under its preview goes from its screen to what was saved of it.
func TestPreview_ASessionGoneToSleepShowsWhatWasSaved(t *testing.T) {
	live(t, 120, stepSessions("alpha"), func(p *livePicker) {
		p.transcripts = fakeTranscripts{by: map[string]string{"alpha": "saved"}}
		p.press(keySpaceMsg())
		p.history.Remove("alpha")
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", Asleep: true}}})
		p.wait(time.Millisecond)
		p.shows("saved")
	})
}
