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

	mu    sync.Mutex
	asked []string
}

func (k *killsOf) KillSession(s Session, asked bool) error {
	what := "kill " + s.Name
	if s.Asleep {
		what += " asleep"
	}
	if asked {
		what += " asked"
	}
	k.note(what)
	if k.err == nil {
		k.sessions = slices.Clone(k.sessions)
		i := slices.IndexFunc(k.sessions, func(of Session) bool { return of.Name == s.Name })
		k.sessions[i].Killed, k.sessions[i].Asleep = testNow, false
	}
	return k.err
}

func (k *killsOf) DeleteKilled(s Session) error {
	k.note("delete " + s.Name)
	if k.err == nil {
		k.sessions = slices.DeleteFunc(slices.Clone(k.sessions), func(of Session) bool { return of.Name == s.Name })
	}
	return k.err
}

func (k *killsOf) note(what string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.asked = append(k.asked, what)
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
