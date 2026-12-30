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
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// snoozerStub snoozes whatever it is asked to, or fails with err, recording
// each session as it is asked for. The sessions in working are at work, nothing can
// tell of those in untold, and those in runs run what it has for them.
type snoozerStub struct {
	err     error
	working []string
	untold  []string
	runs    map[string]agents.Work
	// ended runs as a snooze ends.
	ended func(name string)

	// looks is how many times it was asked what a snooze would cut short.
	looks int

	mu    sync.Mutex
	asked []string
}

// snoozed is each session m has had it snooze, once those are done, by name, and by
// more where it was told the user was asked and they weren't, or the other way.
func (z *snoozerStub) snoozed(m Model) []string {
	done(m)
	z.mu.Lock()
	defer z.mu.Unlock()
	return slices.Sorted(slices.Values(z.asked))
}

func (z *snoozerStub) Work(sessions ...Session) []agents.Work {
	z.looks++
	work := make([]agents.Work, len(sessions))
	for i, s := range sessions {
		work[i] = z.workOf(s)
	}
	return work
}

func (z *snoozerStub) workOf(s Session) agents.Work {
	switch {
	case slices.Contains(z.untold, s.Name):
		return agents.WorkUntold
	case slices.Contains(z.working, s.Name):
		return agents.AtWork
	case z.runs[s.Name] != agents.Work{}:
		return z.runs[s.Name]
	}
	return agents.NotAtWork
}

func (z *snoozerStub) Snooze(s Session, asked bool) error {
	z.mu.Lock()
	defer z.mu.Unlock()
	name := s.Name
	if asked != (z.workOf(s) != agents.NotAtWork) {
		name += fmt.Sprintf(" with asked %v", asked)
	}
	z.asked = append(z.asked, name)
	if z.ended != nil {
		z.ended(s.Name)
	}
	return z.err
}

var (
	keyZ = tea.KeyPressMsg{Code: 'z', Text: "z"}
	keyY = tea.KeyPressMsg{Code: 'y', Text: "y"}
)

const untoldSnooze = endUntold + "Snoozing stops it."

const snoozedChecklist = "Snoozed build checklist. Open it to bring it back."

var snoozeRows = []Session{
	{Name: "alpha-a1b2c3"},
	{Name: "bravo-d4e5f6", Label: "build checklist"},
	{Name: "charlie-g7h8i9"},
}

// snoozePicker is the picker over a listing of rows, snoozing through snoozer,
// which leaves each asleep in the next listing, its cursor on the row at.
func snoozePicker(t *testing.T, rows []Session, snoozer *snoozerStub, at string) Model {
	t.Helper()
	lister := &rowActionLister{sessions: slices.Clone(rows)}
	if snoozer.ended == nil && snoozer.err == nil {
		snoozer.ended = func(name string) {
			lister.sessions = slices.Clone(lister.sessions)
			for i := range lister.sessions {
				lister.sessions[i].Asleep = lister.sessions[i].Asleep || lister.sessions[i].Name == name
			}
		}
	}
	m := New(lister, WithSessionSnoozer(snoozer), WithSessionRestorer(&restorerStub{}), WithKiller(&killerStub{}))
	m = resizedTo(t, m, 120, 40)
	m = deliver(t, m, SessionsMsg{Sessions: rows})
	m.moveSessionCursor(at)
	return m
}

func TestSnooze_Z(t *testing.T) {
	t.Run("it begins at once, the cursor moving to the next session, and says so once done", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")

		m, cmd := pressKeys(m, keyZ)
		if !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) || m.modal != modalNone {
			t.Fatalf("asked for %q, modal %v; want the session snoozed as z is pressed, unasked", snoozer.snoozed(m), m.modal)
		}
		if got := selectedSessionName(t, m); got != "charlie-g7h8i9" {
			t.Errorf("cursor on %q, want the next session's row", got)
		}
		if m.flashText != "" {
			t.Errorf("flash = %q before it is done, want none", m.flashText)
		}

		m, next := land(t, m, cmd)
		if quits(next) || m.flashText != snoozedChecklist {
			t.Errorf("flash = %q, want %q", m.flashText, snoozedChecklist)
		}
		view := drawn(m)
		if !strings.Contains(view, "▌ "+snoozedChecklist) || strings.Contains(view, flashWarningGlyph) {
			t.Errorf("the picker shows\n%s\nwant the band, warning of nothing", view)
		}
		if !strings.Contains(view, "asleep") {
			t.Errorf("the picker shows\n%s\nwant the row asleep", view)
		}
		if got := selectedSessionName(t, m); got != "charlie-g7h8i9" {
			t.Errorf("cursor on %q once the rows are read again, want it kept", got)
		}
	})

	t.Run("the band goes on its tick, as any flash does", func(t *testing.T) {
		m := snoozePicker(t, snoozeRows, &snoozerStub{}, "bravo-d4e5f6")
		m, cmd := pressKeys(m, keyZ)
		m, _ = land(t, m, cmd)
		if m = deliver(t, m, flashTickMsg{Gen: m.flashGen}); m.flashText != "" {
			t.Errorf("flash = %q after its tick, want it gone", m.flashText)
		}
	})

	t.Run("a warning after the band warns", func(t *testing.T) {
		m := snoozePicker(t, snoozeRows, &snoozerStub{}, "bravo-d4e5f6")
		m, cmd := pressKeys(m, keyZ)
		m, _ = land(t, m, cmd)
		_ = m.setFlash("Couldn't list the sessions")
		if view := drawn(m); !strings.Contains(view, flashWarningGlyph+" Couldn't list the sessions") {
			t.Errorf("the picker shows\n%s\nwant a warning band", view)
		}
	})

	t.Run("one that failed says why, its row running still", func(t *testing.T) {
		const why = "Couldn't snooze build checklist: it isn't answering. It's still running."
		m := snoozePicker(t, snoozeRows, &snoozerStub{err: errors.New(why)}, "bravo-d4e5f6")

		m, cmd := pressKeys(m, keyZ)
		m, next := land(t, m, cmd)

		assertSaidAndOpen(t, m, next, why, []string{"alpha-a1b2c3", "bravo-d4e5f6", "charlie-g7h8i9"})
		if view := drawn(m); !strings.Contains(view, flashWarningGlyph) || strings.Contains(view, "Snoozed") {
			t.Errorf("the picker shows\n%s\nwant a warning", view)
		}
	})

	t.Run("an asleep session is left as it is", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"notes-a1b2c3"}}
		m := snoozePicker(t, asleepRows, snoozer, "notes-a1b2c3")

		m, cmd := pressKeys(m, keyZ)

		if cmd != nil || len(snoozer.snoozed(m)) != 0 || m.modal != modalNone || selectedSessionName(t, m) != "notes-a1b2c3" {
			t.Errorf("asked for %q, modal %v, cursor on %q; want nothing done", snoozer.snoozed(m), m.modal, selectedSessionName(t, m))
		}
	})

	t.Run("a session being snoozed opens once it is done, brought back", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		m, first := pressKeys(m, keyZ)
		m, _ = land(t, m, first)
		m.moveSessionCursor("bravo-d4e5f6")

		_, cmd := pressKeys(m, keyEnter)
		if msg, ok := opened(cmd).(broughtBackMsg); !ok || msg.name != "bravo-d4e5f6" {
			t.Errorf("Enter led to %+v, want the session brought back", msg)
		}
	})

	t.Run("with nothing to snooze through, z does nothing", func(t *testing.T) {
		m := resizedTo(t, New(&rowActionLister{sessions: snoozeRows}), 120, 40)
		m = deliver(t, m, SessionsMsg{Sessions: snoozeRows})
		if _, cmd := pressKeys(m, keyZ); cmd != nil {
			t.Error("z started something")
		}
	})
}

// A heading is no session, so z on one neither looks for what a snooze would end nor
// asks.
func TestSnooze_OnAHeadingDoesNothing(t *testing.T) {
	for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup} {
		snoozer := &snoozerStub{}
		m := listModel(t, order, 120, 40, orderedSessions(), orderedCatalog())
		m.sessionSnoozer = snoozer
		m, _ = pressKeys(m, keyUp)
		on := idOf(m.highlighted())
		if on.kind == lineSession {
			t.Fatalf("%s: setup: %v is highlighted, want a heading", order, on)
		}
		m, cmd := pressKeys(m, press('z'))
		snoozed := snoozer.snoozed(m)
		if m.modal != modalNone || cmd != nil || len(snoozed) != 0 || idOf(m.highlighted()) != on {
			t.Errorf("%s: z on %v opened modal %v, snoozed %q, and went to %v", order, on, m.modal, snoozed, idOf(m.highlighted()))
		}
	}
}

func TestSnooze_MovesTheCursorToTheNextSession(t *testing.T) {
	t.Run("from the last row, with none below, it stays", func(t *testing.T) {
		m := snoozePicker(t, snoozeRows, &snoozerStub{}, "charlie-g7h8i9")
		m, _ = pressKeys(m, keyZ)
		if got := selectedSessionName(t, m); got != "charlie-g7h8i9" {
			t.Errorf("cursor on %q, want it kept rather than sent to the top", got)
		}
	})

	t.Run("past a group's heading", func(t *testing.T) {
		rows := []Session{{Name: "alpha", Dir: "/srv/alpha"}, {Name: "bravo", Dir: "/srv/bravo"}}
		m := snoozePicker(t, rows, &snoozerStub{}, "alpha")
		m.sessionListMode = prefs.ModeByGroup
		m.rebuildSessionList()
		m.moveSessionCursor("alpha")

		m, _ = pressKeys(m, keyZ)

		if got := selectedSessionName(t, m); got != "bravo" {
			t.Errorf("cursor on %q, want the next group's session", got)
		}
	})
}

func TestSnooze_AsksFirstWhileTheAgentWorks(t *testing.T) {
	working := func() *snoozerStub { return &snoozerStub{working: []string{"bravo-d4e5f6"}} }

	t.Run("naming the session and what it stops", func(t *testing.T) {
		snoozer := working()
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		m, cmd := pressKeys(m, keyZ)
		if cmd != nil || len(snoozer.snoozed(m)) != 0 {
			t.Fatalf("snoozed %q before it was answered", snoozer.snoozed(m))
		}
		view := drawn(m)
		for _, want := range []string{"? Snooze session?", "build checklist", "Its agent is working. Snoozing stops it.", "y snooze", "esc cancel"} {
			if !strings.Contains(view, want) {
				t.Errorf("the prompt shows\n%s\nwant %q", view, want)
			}
		}
	})

	t.Run("one nothing can tell of is asked about too, saying so", func(t *testing.T) {
		snoozer := &snoozerStub{untold: []string{"bravo-d4e5f6"}}
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		m, cmd := pressKeys(m, keyZ)
		if cmd != nil || len(snoozer.snoozed(m)) != 0 || m.modal != modalSnooze {
			t.Fatalf("modal %v, asked for %q; want the question first", m.modal, snoozer.snoozed(m))
		}
		if view := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(drawn(m))), " "); !strings.Contains(view, "build checklist "+untoldSnooze) {
			t.Errorf("the prompt shows\n%s\nwant %q", view, untoldSnooze)
		}
		if m, _ = pressKeys(stood(m), keyY); !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) {
			t.Errorf("asked for %q once told y, want it snoozed", snoozer.snoozed(m))
		}
	})

	t.Run("y snoozes it", func(t *testing.T) {
		snoozer := working()
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		m, _ = pressKeys(m, keyZ)
		m, cmd := pressKeys(stood(m), keyY)
		if !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) || m.modal != modalNone || selectedSessionName(t, m) != "charlie-g7h8i9" {
			t.Fatalf("asked for %q, modal %v, cursor on %q; want it snoozed", snoozer.snoozed(m), m.modal, selectedSessionName(t, m))
		}
		if m, _ = land(t, m, cmd); m.flashText != snoozedChecklist {
			t.Errorf("flash = %q, want %q", m.flashText, snoozedChecklist)
		}
	})

	t.Run("Esc keeps it, staying on its row, and any other key is ignored", func(t *testing.T) {
		snoozer := working()
		m := snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6")
		m, _ = pressKeys(m, keyZ)
		m, cmd := pressKeys(stood(m), tea.KeyPressMsg{Code: 'n', Text: "n"}, keyEnter, keyZ)
		if cmd != nil || m.modal != modalSnooze {
			t.Fatalf("modal %v, want the prompt open still", m.modal)
		}
		m, cmd = pressKeys(m, keyEsc)
		if cmd != nil || m.modal != modalNone || len(snoozer.snoozed(m)) != 0 || m.Selected() != "" || selectedSessionName(t, m) != "bravo-d4e5f6" {
			t.Errorf("modal %v, asked for %q, selected %q; want the picker, nothing snoozed", m.modal, snoozer.snoozed(m), m.Selected())
		}
	})
}

func TestSnooze_AsksWhateverItWouldEnd(t *testing.T) {
	npm := agents.Runs(foreground.Job{Name: "npm"})
	vim := agents.Runs(foreground.Job{Name: "vim", Suspended: true})
	long := agents.Runs(foreground.Job{Name: strings.Repeat("verylong", 30)})
	for name, tt := range map[string]struct {
		runs agents.Work
		says string
	}{
		"a program":                   {npm, "npm is running. Snoozing ends it."},
		"one suspended at the prompt": {vim, "vim is suspended. Snoozing ends it."},
		"what can't be told":          {agents.RunsUntold, "Portal can't tell what's running. Snoozing ends it."},
		"one of a long name":          {long, "verylongverylongverylongverylon… is running. Snoozing ends it."},
	} {
		for _, width := range []int{120, 73, 30} {
			t.Run(name, func(t *testing.T) {
				snoozer := &snoozerStub{runs: map[string]agents.Work{"bravo-d4e5f6": tt.runs}}
				m := resizedTo(t, snoozePicker(t, snoozeRows, snoozer, "bravo-d4e5f6"), width, 36)
				m, _ = pressKeys(m, keyZ)
				view := drawn(m)
				if words := strings.Join(strings.Fields(strings.ReplaceAll(view, "│", " ")), " "); m.modal != modalSnooze || width > 30 && !strings.Contains(words, "build checklist "+tt.says) {
					t.Errorf("the prompt shows\n%s\nwant %q", view, tt.says)
				}
				for row := range strings.SplitSeq(view, "\n") {
					if ansi.StringWidth(row) > width {
						t.Fatalf("a row is %d wide:\n%s", ansi.StringWidth(row), view)
					}
				}
				if m, _ = pressKeys(stood(m), keyY); !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) {
					t.Errorf("snoozed %q once told y", snoozer.snoozed(m))
				}
			})
		}
	}
}

// The snooze prompt may come later than its key, so a key on its way then was for the
// list.
func TestTheSnoozePromptTakesNoKeyAtFirst(t *testing.T) {
	snoozer := &snoozerStub{working: []string{"s01"}}
	p := watchedList(t, workingSessions(3)...)
	p.sessionSnoozer = snoozer
	p.moveSessionCursor("s01")
	m, _ := pressKeys(p.Model, press('z'), press('y'))
	*p.now = p.now.Add(moveSettle - time.Millisecond)
	if m, _ = pressKeys(m, press('y')); m.modal != modalSnooze || len(snoozer.snoozed(m)) != 0 {
		t.Fatalf("modal %v, snoozed %q; want the prompt, which took no y", m.modal, snoozer.snoozed(m))
	}
	*p.now = p.now.Add(time.Millisecond)
	if m, _ = pressKeys(m, press('y')); !slices.Equal(snoozer.snoozed(m), []string{"s01"}) {
		t.Errorf("snoozed %q, want s01 once the prompt had stood", snoozer.snoozed(m))
	}
}

// snoozeAskPicker is the picker the snooze key's ask opens on asked, sized, its
// rows not yet listed.
func snoozeAskPicker(t *testing.T, asked SessionAsk, snoozer *snoozerStub) Model {
	t.Helper()
	return resizedTo(t, Build(Deps{
		Lister:     &rowActionLister{sessions: snoozeRows},
		Snoozer:    snoozer,
		Theme:      theme.ConstantNomination(testDarkTheme(t)),
		SessionAsk: asked,
	}), 120, 40)
}

func TestSnoozeAsk(t *testing.T) {
	t.Run("the session is snoozed as its row is listed, the highlight staying on it", func(t *testing.T) {
		snoozer := &snoozerStub{}
		m := snoozeAskPicker(t, SessionAsk{Session: "bravo-d4e5f6"}, snoozer)
		for _, key := range []tea.KeyPressMsg{keyEsc, {Code: 'q', Text: "q"}, keyEnter, keyZ} {
			var cmd tea.Cmd
			if m, cmd = pressKeys(m, key); cmd != nil || len(snoozer.snoozed(m)) != 0 || m.Selected() != "" {
				t.Fatalf("%v: cmd %v, asked for %q, selected %q; want a key typed ahead of the rows dropped", key, cmd != nil, snoozer.snoozed(m), m.Selected())
			}
		}

		m = deliver(t, m, SessionsMsg{Sessions: snoozeRows})

		if !slices.Equal(snoozer.snoozed(m), []string{"bravo-d4e5f6"}) || selectedSessionName(t, m) != "bravo-d4e5f6" {
			t.Errorf("asked for %q, cursor on %q; want the session snoozed, the highlight on it", snoozer.snoozed(m), selectedSessionName(t, m))
		}
		if m = deliver(t, m, SessionsMsg{Sessions: snoozeRows}); len(snoozer.snoozed(m)) != 1 {
			t.Errorf("asked for %q, want it asked once, however often the rows are read", snoozer.snoozed(m))
		}
	})

	t.Run("one whose agent works is asked about, and Esc goes back into it", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{"bravo-d4e5f6"}}
		m := deliver(t, snoozeAskPicker(t, SessionAsk{Session: "bravo-d4e5f6"}, snoozer), SessionsMsg{Sessions: snoozeRows})
		if m.modal != modalSnooze {
			t.Fatalf("modal %v, want the question", m.modal)
		}

		m, cmd := pressKeys(stood(m), keyEsc)

		if m.Selected() != "bravo-d4e5f6" || !quits(cmd) || len(snoozer.snoozed(m)) != 0 {
			t.Errorf("selected %q, quits %v, asked for %q; want the session attached again", m.Selected(), quits(cmd), snoozer.snoozed(m))
		}
	})

	t.Run("one nothing can tell of is asked about", func(t *testing.T) {
		snoozer := &snoozerStub{untold: []string{"bravo-d4e5f6"}}
		m := deliver(t, snoozeAskPicker(t, SessionAsk{Session: "bravo-d4e5f6"}, snoozer), SessionsMsg{Sessions: snoozeRows})
		if m.modal != modalSnooze || len(snoozer.snoozed(m)) != 0 {
			t.Errorf("modal %v, asked for %q; want the question first", m.modal, snoozer.snoozed(m))
		}
	})

	for name, asked := range map[string]string{"a session gone since": "gone-x9y8z7", "none asked for": ""} {
		t.Run(name+" leaves the plain picker", func(t *testing.T) {
			snoozer := &snoozerStub{}
			m := deliver(t, snoozeAskPicker(t, SessionAsk{Session: asked}, snoozer), SessionsMsg{Sessions: snoozeRows})
			if len(snoozer.snoozed(m)) != 0 || m.modal != modalNone || m.landingPending() || selectedSessionName(t, m) != "alpha-a1b2c3" {
				t.Errorf("asked for %q, modal %v, cursor on %q; want nothing done", snoozer.snoozed(m), m.modal, selectedSessionName(t, m))
			}
		})
	}
}

// The key that goes to the shell has the picker up only to ask.
func TestSnoozeAsk_ToShell(t *testing.T) {
	const asked = "bravo-d4e5f6"
	toShell := func(t *testing.T, snoozer *snoozerStub, rows []Session) (Model, tea.Cmd) {
		t.Helper()
		updated, cmd := snoozeAskPicker(t, SessionAsk{Session: asked, ToShell: true}, snoozer).Update(SessionsMsg{Sessions: rows})
		return updated.(Model), cmd
	}

	t.Run("one whose agent works is asked about, and y snoozes it and goes to the shell", func(t *testing.T) {
		snoozer := &snoozerStub{working: []string{asked}}
		m, _ := toShell(t, snoozer, snoozeRows)
		if m.modal != modalSnooze || m.leaving || len(snoozer.snoozed(m)) != 0 {
			t.Fatalf("modal %v, quit %v, asked for %q; want the question", m.modal, m.leaving, snoozer.snoozed(m))
		}

		m, cmd := pressKeys(stood(m), keyY)

		if !quits(cmd) || m.Selected() != "" || !slices.Equal(snoozer.snoozed(m), []string{asked}) {
			t.Errorf("quits %v, selected %q, asked for %q; want it snoozed on the way to the shell", quits(cmd), m.Selected(), snoozer.snoozed(m))
		}
	})

	t.Run("Esc goes back into it", func(t *testing.T) {
		snoozer := &snoozerStub{untold: []string{asked}}
		m, _ := toShell(t, snoozer, snoozeRows)

		m, cmd := pressKeys(stood(m), keyEsc)

		if m.Selected() != asked || !quits(cmd) || len(snoozer.snoozed(m)) != 0 {
			t.Errorf("selected %q, quits %v, asked for %q; want the session attached again", m.Selected(), quits(cmd), snoozer.snoozed(m))
		}
	})

	t.Run("one that stopped working before it could be asked is snoozed, and one gone or asleep since is left, each to the shell", func(t *testing.T) {
		asleep := slices.Clone(snoozeRows)
		asleep[1].Asleep = true
		for name, tt := range map[string]struct {
			rows []Session
			want []string
		}{
			"stopped working": {snoozeRows, []string{asked}},
			"gone":            {[]Session{snoozeRows[0], snoozeRows[2]}, nil},
			"asleep":          {asleep, nil},
		} {
			snoozer := &snoozerStub{}
			m, cmd := toShell(t, snoozer, tt.rows)
			if !quits(cmd) || m.Selected() != "" || !slices.Equal(snoozer.snoozed(m), tt.want) {
				t.Errorf("%s: quits %v, selected %q, asked for %q; want the shell, %q snoozed", name, quits(cmd), m.Selected(), snoozer.snoozed(m), tt.want)
			}
		}
	})
}

func TestUnfinishedSnooze(t *testing.T) {
	runInBubble(t, "one with nothing at work is snoozed, after what was asked of it before, and seen through", func(t *testing.T) {
		snoozer := &snoozerStub{err: errors.New("Couldn't snooze build checklist: it isn't answering.")} //nolint:staticcheck // user-facing message
		renamed := actOf(snoozeRows[1], "renaming", "renamed", stays, nil)
		over := false
		renamed.begin(nil, func() error {
			time.Sleep(100 * time.Millisecond)
			over = true
			return nil
		})

		u, begun := (Unfinished{acts: []*sessionAct{renamed}}).End(SessionAsk{Session: snoozeRows[1].Name}, snoozeRows[1], snoozer, nil)
		failed := u.SeeThrough(io.Discard)

		if !begun || !over || !slices.Equal(snoozer.asked, []string{snoozeRows[1].Name}) || len(failed) != 1 || failed[0].Error() != snoozer.err.Error() {
			t.Errorf("begun %v, the rename over %v, failed %v; want the snooze after it, and why it failed", begun, over, failed)
		}
	})

	t.Run("one a snooze asks about is left for the picker to ask", func(t *testing.T) {
		for _, snoozer := range []*snoozerStub{{working: []string{snoozeRows[1].Name}}, {untold: []string{snoozeRows[1].Name}}} {
			if u, begun := (Unfinished{}).End(SessionAsk{Session: snoozeRows[1].Name}, snoozeRows[1], snoozer, nil); begun || len(u.acts) != 0 {
				t.Errorf("begun %v, with %d under way; want nothing done", begun, len(u.acts))
			}
		}
	})
}
