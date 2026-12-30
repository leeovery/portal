package tui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

// killsOf keeps what it kills as Portal does, over a listing it shares with the picker, or
// fails with err, noting each kill and delete as it is asked for.
type killsOf struct {
	*rowActionLister
	err error

	mu    sync.Mutex // Kills go on beside each other, and the listings after them.
	asked []string
}

func (k *killsOf) ListSessions() ([]Session, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.rowActionLister.ListSessions()
}

func (k *killsOf) KillSession(s Session, asked bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	what := "kill " + s.Name
	if s.Asleep {
		what += " asleep"
	}
	if asked {
		what += " asked"
	}
	k.asked = append(k.asked, what)
	if k.err == nil {
		k.sessions = slices.Clone(k.sessions)
		i := slices.IndexFunc(k.sessions, func(of Session) bool { return of.Name == s.Name })
		k.sessions[i].Killed, k.sessions[i].Asleep = testNow, false
	}
	return k.err
}

func (k *killsOf) DeleteKilled(s Session) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.asked = append(k.asked, "delete "+s.Name)
	if k.err == nil {
		k.sessions = slices.DeleteFunc(slices.Clone(k.sessions), func(of Session) bool { return of.Name == s.Name })
	}
	return k.err
}

// told is what it has been asked, once all m has begun is done.
func (k *killsOf) told(m Model) []string {
	done(m)
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Sorted(slices.Values(k.asked))
}

// killRows are three running, one asleep, and two killed, the first of them last.
var killRows = []Session{
	{Name: "alpha"}, {Name: "bravo", Label: "build checklist"}, {Name: "charlie"}, {Name: "delta", Asleep: true},
	{Name: "yankee", Killed: testNow.Add(-50 * time.Hour)}, {Name: "zulu", Killed: testNow.Add(-2 * time.Hour)},
}

// killPicker is the picker over rows in order, killing through the killer returned, the
// highlight on the row at.
func killPicker(t *testing.T, order prefs.SessionListMode, rows []Session, snoozer *snoozerStub, at string) (Model, *killsOf) {
	t.Helper()
	kills := &killsOf{rowActionLister: &rowActionLister{sessions: slices.Clone(rows)}}
	m := listModel(t, order, 120, 40, rows, project.Catalog{})
	m.sessionLister, m.sessionKiller, m.sessionSnoozer, m.sessionRestorer = kills, kills, snoozer, &restorerStub{}
	m.moveSessionCursor(at)
	return m, kills
}

// openKilled opens the heading of those killed, the highlight on it.
func openKilled(t *testing.T, m Model) Model {
	t.Helper()
	if !m.highlight(killedLine) {
		t.Fatal("there is no heading of those killed")
	}
	m, _ = pressKeys(m, keyEnter)
	return m
}

func highlightedLine(m Model) lineID { return idOf(m.highlighted()) }

const killedChecklist = "Killed build checklist. It's under Killed for a week."

func TestK(t *testing.T) {
	t.Run("a session with nothing at work is killed as k is pressed, the highlight moving to the next", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "bravo")
		m, cmd := pressKeys(m, keyK)
		if got := kills.told(m); !slices.Equal(got, []string{"kill bravo"}) || m.modal != modalNone {
			t.Fatalf("asked for %q under modal %v, want it killed unasked", got, m.modal)
		}
		if got := selectedSessionName(t, m); got != "charlie" {
			t.Errorf("the highlight is on %q, want the next session", got)
		}
		if m, _ = land(t, m, cmd); m.flashText != killedChecklist || m.flashRole != bandInfo {
			t.Errorf("it says %q, want %q", m.flashText, killedChecklist)
		}
		if m.sessionList.VisibleItems()[len(m.sessionList.VisibleItems())-1].(HeadingItem).away() != 3 {
			t.Error("the heading at the foot doesn't count it")
		}
	})

	t.Run("a sleeping one too, told as asleep and looked at by nothing", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"delta"}}
		m, kills := killPicker(t, prefs.ModeByState, killRows, snoozer, "delta")
		if m, _ = pressKeys(m, keyK); !slices.Equal(kills.told(m), []string{"kill delta asleep"}) || snoozer.looks != 0 {
			t.Errorf("asked for %q after %d looks, want it killed unasked", kills.told(m), snoozer.looks)
		}
	})

	t.Run("one at work is asked about first, and y kills it", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{working: []string{"bravo"}}, "bravo")
		m, _ = pressKeys(m, keyK)
		if m.modal != modalKillConfirm || len(kills.told(m)) != 0 {
			t.Fatalf("modal %v, asked for %q; want the question first", m.modal, kills.told(m))
		}
		if m, _ = pressKeys(m, keyY); len(kills.told(m)) != 0 {
			t.Error("a y already on its way answered it")
		}
		for _, key := range []tea.KeyPressMsg{press('n'), press('d'), keyEnter, keyK} {
			if m, _ = pressKeys(stood(m), key); m.modal != modalKillConfirm || len(kills.told(m)) != 0 {
				t.Errorf("%s: modal %v, asked for %q; want the key ignored", key, m.modal, kills.told(m))
			}
		}
		m, cmd := pressKeys(m, keyY)
		if got := kills.told(m); !slices.Equal(got, []string{"kill bravo asked"}) || selectedSessionName(t, m) != "charlie" {
			t.Fatalf("asked for %q, the highlight on %q", got, selectedSessionName(t, m))
		}
		if m, _ = land(t, m, cmd); m.flashText != killedChecklist {
			t.Errorf("it says %q, want %q", m.flashText, killedChecklist)
		}
	})

	t.Run("Esc keeps it, the highlight on it", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{untold: []string{"bravo"}}, "bravo")
		m, _ = pressKeys(m, keyK)
		if m, _ = pressKeys(stood(m), keyEsc); m.modal != modalNone || m.Selected() != "" || len(kills.told(m)) != 0 || selectedSessionName(t, m) != "bravo" {
			t.Errorf("modal %v, selected %q, asked for %q, the highlight on %q", m.modal, m.Selected(), kills.told(m), selectedSessionName(t, m))
		}
	})

	t.Run("why one wasn't killed is told, and nothing else said", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "delta")
		kills.err = errors.New("delta has woken up. It's still running.")
		m, cmd := pressKeys(m, keyK)
		m, next := land(t, m, cmd)
		assertSaidAndOpen(t, m, next, kills.err.Error(), []string{"alpha", "bravo", "charlie", "delta"})
	})

	t.Run("with nothing to tell of work it asks", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, nil, "alpha")
		m.sessionSnoozer = nil
		if m, _ = pressKeys(m, keyK); m.modal != modalKillConfirm || !strings.Contains(said(m), endUntold+"Killing stops it.") {
			t.Errorf("modal %v, asked for %q:\n%s", m.modal, kills.told(m), drawn(m))
		}
	})
}

// said is what m says, a space for each break between its rows and its frame's sides.
func said(m Model) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(drawn(m), "│", " ")), " ")
}

// slowLook is a look at what a session runs that takes a while of now's.
type slowLook struct {
	*snoozerStub
	now   *time.Time
	takes time.Duration
}

func (l slowLook) Work(sessions ...Session) []agents.Work {
	*l.now = l.now.Add(l.takes)
	return l.snoozerStub.Work(sessions...)
}

// A k that killed unasked may still be held down, or pressed twice, with the highlight on a
// session its user never chose.
func TestAKAfterOneThatKilled(t *testing.T) {
	type hand struct {
		Model
		now   *time.Time
		kills *killsOf
	}
	stage := func(t *testing.T, takes time.Duration, working ...string) *hand {
		m, kills := killPicker(t, prefs.ModeAll, killRows, &snoozerStub{}, "alpha")
		now := testNow
		m.now = func() time.Time { return now }
		m.sessionSnoozer = slowLook{&snoozerStub{working: working}, &now, takes}
		return &hand{stood(m), &now, kills}
	}
	press := func(h *hand, after time.Duration, keys ...tea.KeyPressMsg) {
		*h.now = h.now.Add(after)
		h.Model, _ = pressKeys(h.Model, keys...)
	}
	requireKilled := func(t *testing.T, h *hand, want ...string) {
		t.Helper()
		if got := h.kills.told(h.Model); !slices.Equal(got, want) || h.modal != modalNone {
			t.Errorf("asked for %q under modal %v, want %q alone", got, h.modal, want)
		}
	}
	t.Run("does nothing however long it is held, and once let go of for 600 ms kills again", func(t *testing.T) {
		h := stage(t, 0)
		press(h, 0, keyK)
		for range 100 {
			press(h, 599*time.Millisecond, keyK)
		}
		requireKilled(t, h, "kill alpha")
		if got := highlightedLine(h.Model).key; got != "bravo" {
			t.Errorf("the highlight went on to %q", got)
		}
		press(h, 600*time.Millisecond, keyK)
		requireKilled(t, h, "kill alpha", "kill bravo")
	})
	t.Run("nor does one that waited as the first looked", func(t *testing.T) {
		h := stage(t, time.Second)
		press(h, 0, keyK, keyK, keyK)
		requireKilled(t, h, "kill alpha")
	})
	t.Run("nor asks of one at work, or of one killed", func(t *testing.T) {
		h := stage(t, 0, "bravo")
		press(h, 0, keyK, keyK)
		requireKilled(t, h, "kill alpha")
		h.Model = openKilled(t, h.Model)
		h.highlight(lineID{lineKilledSession, "zulu"})
		press(h, 0, keyK)
		requireKilled(t, h, "kill alpha")
	})
	t.Run("but an arrow between them, or the wheel, is the user choosing", func(t *testing.T) {
		h := stage(t, 0)
		press(h, 0, keyK, keyDown, keyK)
		requireKilled(t, h, "kill alpha", "kill charlie")
		h = stage(t, 0)
		press(h, 0, keyK)
		h.wheel = wheelGesture{}
		h.Model, _ = pointerUpdate(t, h.Model, fingerDown)
		press(h, 0, keyK)
		requireKilled(t, h, "kill alpha", "kill charlie")
	})
	t.Run("one that moves it nowhere isn't", func(t *testing.T) {
		h := stage(t, 0)
		h.Model = deliver(t, h.Model, SessionsMsg{Sessions: killRows[:1]})
		press(h, 0, keyK, keyDown, keyK)
		requireKilled(t, h, "kill alpha")
	})
	t.Run("after several too", func(t *testing.T) {
		h := stage(t, 0)
		WithInitialMultiSelect([]string{"alpha", "bravo"})(&h.Model)
		press(h, 0, keyK)
		press(h, 599*time.Millisecond, keyK)
		requireKilled(t, h, "kill alpha", "kill bravo")
	})
	t.Run("it leaves what is said", func(t *testing.T) {
		h := stage(t, 0)
		press(h, 0, keyK)
		_ = h.setDoneFlash(killing.notice(killRows[1]))
		if press(h, 0, keyK); h.flashText != killedChecklist {
			t.Errorf("it says %q, want %q", h.flashText, killedChecklist)
		}
	})
	t.Run("it is no answer to a failure", func(t *testing.T) {
		h := stage(t, 0)
		h.failures.add(errDisk)
		press(h, 0, keyK)
		if h.answersFailure(keyK) || !h.answersFailure(keyZ) {
			t.Error("a k that does nothing answers it, or another key doesn't")
		}
	})
	t.Run("the other keys work meanwhile, z as ever", func(t *testing.T) {
		h := stage(t, 0)
		press(h, 0, keyK, keyZ, keyZ)
		if len(h.acts) != 3 || h.acts[1].fate != sleeps || h.acts[2].fate != sleeps {
			t.Errorf("%d things are under way, want two snoozes with the kill", len(h.acts))
		}
	})
	t.Run("one that asked first rests nothing", func(t *testing.T) {
		h := stage(t, 0, "alpha")
		press(h, 0, keyK)
		press(h, moveSettle, keyY, keyK)
		requireKilled(t, h, "kill alpha asked", "kill bravo")
	})
}

// A kill is told of each session as the user saw it, asleep above all: the killer leaves
// one that has woken since.
func TestAKillIsToldWhatTheUserSaw(t *testing.T) {
	woken := slices.Clone(killRows)
	woken[3].Asleep = false
	wakes := SessionsMsg{Sessions: woken}
	t.Run("several, one of them waking as the prompt is up", func(t *testing.T) {
		m, kills := killPicker(t, prefs.ModeAll, killRows, &snoozerStub{working: []string{"alpha"}}, "alpha")
		WithInitialMultiSelect([]string{"alpha", "charlie", "delta"})(&m)
		m, _ = pressKeys(m, keyK)
		m = deliver(t, m, wakes)
		m, _ = pressKeys(stood(m), keyY)
		if got, want := kills.told(m), []string{"kill alpha asked", "kill charlie", "kill delta asleep"}; !slices.Equal(got, want) {
			t.Errorf("asked for %q, want %q", got, want)
		}
	})
	for name, picked := range map[string][]string{"the one highlighted": nil, "the one picked": {"delta"}, "several picked": {"charlie", "delta"}} {
		t.Run(name+", waking as k is pressed", func(t *testing.T) {
			snoozer := &snoozerStub{working: []string{"delta"}}
			m, kills := killPicker(t, prefs.ModeAll, killRows, snoozer, "delta")
			now := testNow
			m.now = func() time.Time { return now }
			WithInitialMultiSelect(picked)(&m)
			at := func(after time.Duration) []string {
				now = testNow
				later := deliver(t, m, wakes)
				now = now.Add(after)
				later, _ = pressKeys(later, keyK)
				if later.modal != modalNone {
					return []string{"asks"}
				}
				return kills.told(later)
			}
			if got := at(moveSettle); !slices.Equal(got, []string{"asks"}) {
				t.Errorf("a moment on, it did %q, want it asked of as it runs", got)
			}
			if got := at(moveSettle - 1); len(got) == 0 || got[len(got)-1] != "kill delta asleep" {
				t.Errorf("asked for %q, want it killed as the user saw it, asleep", got)
			}
		})
	}
}

// The highlight never goes to what is killed while a session is there to take it.
func TestTheHighlightAfterAKill(t *testing.T) {
	alone := []Session{killRows[0], killRows[4], killRows[5]}
	for name, tt := range map[string]struct {
		rows []Session
		at   string
		want lineID
	}{
		"the next session":              {killRows, "alpha", lineID{lineSession, "bravo"}},
		"the last, the one above":       {killRows, "delta", lineID{lineSession, "charlie"}},
		"the only one, what is killed":  {alone, "alpha", killedLine},
		"with none killed before it is": {killRows[:1], "alpha", killedLine},
	} {
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
			t.Run(fmt.Sprint(name, " ", order), func(t *testing.T) {
				rows := slices.Clone(tt.rows)
				for i := range rows {
					rows[i].Dir = "/code/one"
				}
				m, _ := killPicker(t, order, rows, &snoozerStub{}, tt.at)
				m, cmd := pressKeys(m, keyK)
				if m, _ = land(t, m, cmd); highlightedLine(m) != tt.want {
					t.Errorf("the highlight is on %v, want %v:\n%s", highlightedLine(m), tt.want, drawn(m))
				}
			})
		}
	}
}

func TestDeletingAKilledSession(t *testing.T) {
	on := func(t *testing.T, at string) (Model, *killsOf) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "alpha")
		m = openKilled(t, m)
		m.highlight(lineID{lineKilledSession, at})
		return m, kills
	}
	t.Run("k asks first, for good, and y deletes it", func(t *testing.T) {
		m, kills := on(t, "zulu")
		m, _ = pressKeys(m, keyK)
		if m.modal != modalDelete || !strings.Contains(said(m), "▲ Delete session?") || !strings.Contains(said(m), "zulu Deletes the session. Can't be undone.") || !strings.Contains(said(m), "y delete esc cancel") {
			t.Fatalf("modal %v:\n%s", m.modal, drawn(m))
		}
		m, cmd := pressKeys(m, keyY)
		if got := kills.told(m); !slices.Equal(got, []string{"delete zulu"}) || highlightedLine(m) != (lineID{lineKilledSession, "yankee"}) {
			t.Fatalf("asked for %q, the highlight on %v", got, highlightedLine(m))
		}
		if m, _ = land(t, m, cmd); m.flashText != "Deleted zulu." {
			t.Errorf("it says %q", m.flashText)
		}
	})
	t.Run("the last of them, the highlight goes to the one above", func(t *testing.T) {
		m, _ := on(t, "yankee")
		m, cmd := pressKeys(m, keyK, keyY)
		if m, _ = land(t, m, cmd); highlightedLine(m) != (lineID{lineKilledSession, "zulu"}) {
			t.Errorf("the highlight is on %v", highlightedLine(m))
		}
	})
	t.Run("Esc keeps it", func(t *testing.T) {
		m, kills := on(t, "zulu")
		if m, _ = pressKeys(m, keyK, keyEsc); m.modal != modalNone || len(kills.told(m)) != 0 || highlightedLine(m) != (lineID{lineKilledSession, "zulu"}) {
			t.Errorf("modal %v, asked for %q, the highlight on %v", m.modal, kills.told(m), highlightedLine(m))
		}
	})
}

// One brought back since, wherever, isn't deleted, and nothing says it was.
func TestDeletingOneKilledNoMore(t *testing.T) {
	asks := func(t *testing.T) (Model, *killsOf) {
		m, kills := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "alpha")
		m = openKilled(t, m)
		m.highlight(lineID{lineKilledSession, "zulu"})
		m, _ = pressKeys(m, keyK)
		return m, kills
	}
	again := testNow.Add(-time.Minute)
	for name, now := range map[string]Session{"runs": {Name: "zulu"}, "sleeps": {Name: "zulu", Asleep: true}, "was killed again": {Name: "zulu", Killed: again}} {
		t.Run("as y is pressed it "+name, func(t *testing.T) {
			m, kills := asks(t)
			kills.sessions = append(slices.Clone(killRows[:5]), now)
			m = deliver(t, m, SessionsMsg{Sessions: kills.sessions})
			m, _ = pressKeys(m, keyY)
			if got := kills.told(m); len(got) != 0 || m.modal != modalNone || m.flashText != "" || len(m.acts) != 0 {
				t.Errorf("asked for %q, saying %q under modal %v; want it left, nothing said", got, m.flashText, m.modal)
			}
		})
	}
	t.Run("the picker yet to hear of it, it says nothing once it does", func(t *testing.T) {
		m, kills := asks(t)
		m, cmd := pressKeys(m, keyY)
		done(m)
		kills.sessions = append(slices.Clone(killRows[:5]), Session{Name: "zulu"})
		if m, _ = land(t, m, cmd); m.flashText != "" {
			t.Errorf("of one that runs it says %q", m.flashText)
		}
	})
}

// Every row of those killed says that what it ends in is left, or none does, and one whose
// week is up ends in nothing.
func TestWhatIsLeftOfTheWeekInTheRows(t *testing.T) {
	left := []time.Duration{6 * day, 23*time.Hour + time.Minute, 5*time.Hour + time.Minute, 59*time.Minute + time.Second, 5*time.Minute + time.Second, time.Second}
	labels := []string{"6d", "23h", "5h", "59m", "5m", "1m"}
	rows := []Session{{Name: "over", Killed: testNow.Add(-KilledFor)}}
	for i, l := range left {
		rows = append(rows, Session{Name: "session" + labels[i], Killed: testNow.Add(l - KilledFor)})
	}
	var some, none int
	for width := 20; width <= 160; width++ {
		m, _ := killPicker(t, prefs.ModeAll, rows, &snoozerStub{}, "")
		m = openKilled(t, resizedTo(t, m, width, 40))
		said := 0
		for _, row := range m.sessionRows().draw(m.sessionList) {
			row = strings.TrimRight(ansi.Strip(row), " ")
			if strings.HasSuffix(row, leftWord) {
				said++
			}
			if strings.Contains(row, "over") && !strings.HasSuffix(row, "over") {
				t.Errorf("at %d the row of one whose week is up is %q", width, row)
			}
		}
		if said != 0 && said != len(left) {
			t.Errorf("at %d %d rows of %d say left", width, said, len(left))
		}
		if said == 0 {
			none++
		} else {
			some++
		}
	}
	if some == 0 || none == 0 {
		t.Errorf("%d widths say it and %d don't, want some of each", some, none)
	}
}

func TestNextLeft(t *testing.T) {
	for left, want := range map[time.Duration]time.Duration{ // from what is left to what is as it next reads otherwise
		3*day + time.Hour: 3*day - 1, 2*time.Minute + time.Second: 2*time.Minute - 1, 90 * time.Second: 0, time.Second: 0,
	} {
		killed := testNow.Add(left - KilledFor)
		at := nextLeft(killed, testNow)
		if got := killedLeft(killed, at); got != want || leftLabel(killed, at) == leftLabel(killed, testNow) || leftLabel(killed, at.Add(-1)) != leftLabel(killed, testNow) {
			t.Errorf("with %v left it reads otherwise with %v, want %v: %q, then %q", left, got, want, leftLabel(killed, testNow), leftLabel(killed, at))
		}
	}
	if at := nextLeft(testNow.Add(-KilledFor), testNow); !at.IsZero() {
		t.Errorf("its week up, it is next to change at %v", at)
	}
}

// The prompt a kill puts up, and the one that deletes: the first loses nothing, so the
// second alone is red.
func TestTheKillPromptsLooks(t *testing.T) {
	s := Session{Name: "aster-proxy-qNyfEO"}
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		red := tokenFgSeq(t, th.StateDestructive)
		kill := endPromptContent(killing, s, th, false)
		if words := strings.Join(strings.Fields(ansi.Strip(kill)), " "); !strings.Contains(words, "? Kill session?") || !strings.Contains(words, "y kill esc cancel") || !strings.Contains(words, "Its agent is working. Killing stops it.") {
			t.Errorf("[%v] the kill's reads\n%s", themeLabel(th), kill)
		}
		if strings.Contains(kill, red) {
			t.Errorf("[%v] the kill's is in the destructive colour", themeLabel(th))
		}
		if deletes := endPromptContent(deleting, s, th, false); !strings.Contains(deletes, red) {
			t.Errorf("[%v] the delete's isn't in the destructive colour", themeLabel(th))
		}
	}
	for want, work := range map[string]agents.Work{
		"npm is running. Killing ends it.":                                  {Program: "npm"},
		"vim is suspended. Killing ends it.":                                {Program: "vim", Suspended: true},
		"Portal can't tell what's running. Killing ends it.":                agents.RunsUntold,
		"Portal can't tell whether its agent is working. Killing stops it.": agents.WorkUntold,
	} {
		if got := killing.costs(work, 80); got != want {
			t.Errorf("of %+v it says %q, want %q", work, got, want)
		}
	}
}

func TestUnfinishedKill(t *testing.T) {
	end := func(snoozer *snoozerStub, killer SessionKiller, s Session) (Unfinished, bool) {
		return (Unfinished{}).End(SessionAsk{Session: s.Name, Kill: true, ToShell: true}, s, snoozer, killer)
	}
	t.Run("one with nothing at work is killed, and where it went said once it has", func(t *testing.T) {
		kills := &killsOf{rowActionLister: &rowActionLister{sessions: killRows}}
		u, begun := end(&snoozerStub{}, kills, killRows[1])
		var says strings.Builder
		if failed := u.SeeThrough(&says); !begun || len(failed) != 0 || !strings.HasSuffix(says.String(), killedChecklist+"\n") || !slices.Equal(kills.asked, []string{"kill bravo"}) {
			t.Errorf("begun %v, failed %v, asked for %q, saying %q", begun, failed, kills.asked, says.String())
		}
	})
	t.Run("one that fails says only why", func(t *testing.T) {
		u, _ := end(&snoozerStub{}, &killerStub{err: errDisk}, killRows[1])
		var says strings.Builder
		if failed := u.SeeThrough(&says); len(failed) != 1 || strings.Contains(says.String(), "Killed") {
			t.Errorf("failed %v, saying %q", failed, says.String())
		}
	})
	t.Run("one at work is left for the picker to ask of", func(t *testing.T) {
		if u, begun := end(&snoozerStub{working: []string{"bravo"}}, &killerStub{}, killRows[1]); begun || len(u.acts) != 0 {
			t.Error("it was begun unasked")
		}
	})
}

// One Portal has said it stopped waiting for isn't said to be killed too, though it ends
// before Portal has gone: one never begun ends as well, with nothing done.
func TestAKillGivenUpOnIsNotToldOf(t *testing.T) {
	for name, begun := range map[string]bool{"as it was killed": true, "before it began": false} {
		t.Run(name, func(t *testing.T) {
			over, begins, ends := make(chan struct{}), make(chan struct{}), make(chan struct{})
			close(over)
			a := (enders{killer: &killerStub{}}).act(killing, killRows[1], false)
			a.turn = make(chan struct{})
			a.begin(nil, func() error { close(begins); <-ends; return nil })
			if begun {
				close(a.turn)
				<-begins
			}
			failed := a.seenThrough(io.Discard, nil, over)
			if !begun {
				close(a.turn)
			}
			close(ends)
			<-a.ended
			var says strings.Builder
			if tellLate(&says, []*sessionAct{a}); failed == nil || says.String() != "" {
				t.Errorf("it says %q, having told of %v; want that alone", says.String(), failed)
			}
		})
	}
}

// A kill still under way as the picker quits is told of as Portal goes, several by one
// line, and a snooze isn't.
func TestAKillThePickerQuitOnIsToldOf(t *testing.T) {
	for name, tt := range map[string]struct {
		picked []string
		key    tea.KeyPressMsg
		want   string
	}{
		"one":      {[]string{"bravo"}, keyK, killedChecklist},
		"several":  {[]string{"alpha", "bravo", "delta"}, keyK, "Killed 3 sessions. They're under Killed for a week."},
		"a snooze": {[]string{"bravo"}, keyZ, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "alpha")
			WithInitialMultiSelect(tt.picked)(&m)
			m, _ = pressKeys(m, tt.key)
			m, _ = m.quit()
			var says strings.Builder
			_, _ = m.SeeThrough(&says)
			if tt.want == "" && strings.Contains(says.String(), "nooze") || !strings.Contains(says.String(), tt.want) {
				t.Errorf("it says %q, want %q", says.String(), tt.want)
			}
		})
	}
	m, _ := killPicker(t, prefs.ModeByState, killRows, &snoozerStub{}, "alpha")
	if _, left := m.SeeThrough(io.Discard); len(left.acts) != 0 {
		t.Error("precondition: nothing is under way at first")
	}
}
