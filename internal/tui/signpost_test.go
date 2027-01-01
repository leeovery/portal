package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

func TestWhereFrom(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"over SSH, the client's address", map[string]string{"SSH_CONNECTION": "192.168.1.20 52144 192.168.1.5 22"}, "SSH from 192.168.1.20"},
		{"SSH first, whatever the terminal app", map[string]string{"SSH_CONNECTION": "10.0.0.7 52144 10.0.0.2 22", "TERM_PROGRAM": "ghostty"}, "SSH from 10.0.0.7"},
		{"an SSH_CONNECTION naming no address is no SSH", map[string]string{"SSH_CONNECTION": "  ", "TERM_PROGRAM": "ghostty"}, "Ghostty on this Mac"},
		{"Ghostty by its own name", map[string]string{"TERM_PROGRAM": "ghostty"}, "Ghostty on this Mac"},
		{"any other app as it names itself", map[string]string{"TERM_PROGRAM": "iTerm.app"}, "iTerm.app on this Mac"},
		{"an empty TERM_PROGRAM names no app", map[string]string{"TERM_PROGRAM": " "}, "another terminal on this Mac"},
		{"neither, another terminal", map[string]string{}, "another terminal on this Mac"},
		{"what a terminal would act on is dropped", map[string]string{"TERM_PROGRAM": "Evil\x1b]0;x\x07App"}, "Evil]0;xApp on this Mac"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookup := func(key string) (string, bool) {
				v, ok := c.env[key]
				return v, ok
			}
			if got := WhereFrom(lookup); got != c.want {
				t.Errorf("WhereFrom = %q, want %q", got, c.want)
			}
		})
	}
}

var takenSessions = []Session{
	{Name: "alpha-a1b2c3"},
	{Name: "bravo-d4e5f6", Label: "release checklist"},
	{Name: "charlie-g7h8i9"},
}

// takenPicker is the picker opened on taken, sized, its rows not yet listed,
// previewing through history.
func takenPicker(t *testing.T, taken Signpost, sessions []Session) Model {
	t.Helper()
	m := Build(Deps{
		Lister:   &rowActionLister{sessions: sessions},
		Theme:    theme.ConstantNomination(testDarkTheme(t)),
		History:  historyFor(t, "the session's screen", sessions),
		Signpost: taken,
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return updated.(Model)
}

// takenModel is takenPicker landed on sessions and the projects.
func takenModel(t *testing.T, taken Signpost, sessions []Session) Model {
	t.Helper()
	m := deliver(t, takenPicker(t, taken, sessions), SessionsMsg{Sessions: sessions})
	return stood(deliver(t, m, ProjectsLoadedMsg{}))
}

// signpostOf is the screen of the session name, taken by by.
func signpostOf(name, by string) signpost {
	return signpost{Signpost: Signpost{Session: name, By: by}, session: Session{Name: name}}
}

var takenOverSSHAsk = Signpost{Session: "bravo-d4e5f6", By: "SSH from 192.168.1.20"}

func TestSignpost_Opens(t *testing.T) {
	t.Run("on the modal for the session, its cursor on the session's row", func(t *testing.T) {
		m := takenModel(t, takenOverSSHAsk, takenSessions)

		if m.modal != modalSignpost || m.signpost.session != takenSessions[1] {
			t.Fatalf("modal = %v on %+v; want the taken modal on the listed %+v", m.modal, m.signpost.session, takenSessions[1])
		}
		if got := selectedSessionName(t, m); got != "bravo-d4e5f6" {
			t.Errorf("cursor on %q, want the taken session's row", got)
		}
	})

	t.Run("titled, naming the session, saying where it went, and offering its three keys", func(t *testing.T) {
		m := takenModel(t, takenOverSSHAsk, takenSessions)

		view := ansi.Strip(m.View().Content)
		want := []string{"⇄ Open on another device", "release checklist", "", "Taken by SSH from 192.168.1.20.", "⏎ take it back   space watch   esc picker"}
		if rows := modalRows(view); !slices.Equal(rows, want) {
			t.Errorf("the modal reads %q, want %q", rows, want)
		}
		if strings.Contains(view, "alpha-a1b2c3") {
			t.Errorf("the frame shows the session list behind the modal:\n%s", view)
		}
	})

	t.Run("naming the session alone when where it went is unknown", func(t *testing.T) {
		m := takenModel(t, Signpost{Session: "alpha-a1b2c3"}, takenSessions)

		rows := modalRows(ansi.Strip(m.View().Content))
		want := []string{"⇄ Open on another device", "alpha-a1b2c3", "⏎ take it back   space watch   esc picker"}
		if !slices.Equal(rows, want) {
			t.Errorf("the modal reads %q, want %q", rows, want)
		}
	})

	t.Run("titled as the help modal is, the session in the accent, bold, where it went muted, and nothing in a danger colour", func(t *testing.T) {
		th := testDarkTheme(t)
		danger := headerStyle(th.StateDestructive, th, false).Render("x")

		frame := renderSignpostOnClearedCanvas(signpostOf("bravo-d4e5f6", "SSH from 192.168.1.20"), testNow, cardNote{}, 120, 40, th, false)

		if strings.Contains(frame, danger[:strings.Index(danger, "x")]) {
			t.Error("the modal paints in state.destructive")
		}
		if title := modalTitle("⇄", "Open on another device", th, false); !strings.Contains(frame, title) {
			t.Error("the title is not drawn as the help modal draws its own")
		}
		if name := headerStyle(th.AccentPrimary, th, false).Bold(true).Render("bravo-d4e5f6"); !strings.Contains(frame, name) {
			t.Error("the session's name is not bold in accent.primary")
		}
		if by := headerStyle(th.TextMuted, th, false).Render("Taken by SSH from 192.168.1.20."); !strings.Contains(frame, by) {
			t.Error("where the session went is not in text.muted")
		}
	})

	t.Run("under NO_COLOR, the title's glyph and bold still carry it", func(t *testing.T) {
		frame := renderSignpostOnClearedCanvas(signpostOf("bravo-d4e5f6", ""), testNow, cardNote{}, 120, 40, testDarkTheme(t), true)

		bold := lipgloss.NewStyle().Bold(true)
		for _, want := range []string{bold.Render("⇄"), bold.Render("Open on another device"), bold.Render("bravo-d4e5f6")} {
			if !strings.Contains(frame, want) {
				t.Errorf("the colourless frame holds no %q", want)
			}
		}
	})

	t.Run("on nothing for a session no longer listed", func(t *testing.T) {
		m := takenModel(t, Signpost{Session: "gone-x9y8z7", By: "SSH from 192.168.1.20"}, takenSessions)

		if m.modal != modalNone || m.activePage != PageSessions {
			t.Errorf("modal = %v on page %v; want the plain picker", m.modal, m.activePage)
		}
	})

	t.Run("on nothing with no session taken", func(t *testing.T) {
		if m := takenModel(t, Signpost{}, takenSessions); m.modal != modalNone {
			t.Errorf("modal = %v, want none", m.modal)
		}
	})
}

// modalRows is the text of each row inside the modal frame shows, its
// dividers left out.
func modalRows(frame string) []string {
	var rows []string
	for line := range strings.SplitSeq(frame, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "│") {
			continue
		}
		rows = append(rows, strings.TrimSpace(strings.Trim(line, "│")))
	}
	return rows
}

func TestSignpost_Keys(t *testing.T) {
	t.Run("Enter takes the session back", func(t *testing.T) {
		m := takenModel(t, takenOverSSHAsk, takenSessions)

		m, cmd := pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})

		if m.Selected() != "bravo-d4e5f6" || !quits(cmd) {
			t.Errorf("selected %q, quits %v; want the taken session picked", m.Selected(), quits(cmd))
		}
	})

	t.Run("Enter on a session not answering says why there", func(t *testing.T) {
		sessions := []Session{{Name: "alpha-a1b2c3"}, {Name: "bravo-d4e5f6", NotAnswering: true}}
		m := takenModel(t, takenOverSSHAsk, sessions)

		m, cmd := pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})

		if m.modal != modalSignpost || m.Selected() != "" || quits(cmd) {
			t.Fatalf("modal %v, selected %q, quits %v; want the screen left up", m.modal, m.Selected(), quits(cmd))
		}
		want := []string{"Taken by SSH from 192.168.1.20.", "", "⚠ session bravo-d4e5f6 is not answering; nothing was", "opened"}
		if rows := modalRows(ansi.Strip(m.View().Content)); !slices.Equal(rows[3:7], want) {
			t.Errorf("the screen reads %q, want %q in it", rows, want)
		}
	})

	t.Run("Esc goes to the picker, read again, the cursor on the session's row", func(t *testing.T) {
		m := takenModel(t, takenOverSSHAsk, takenSessions)

		m, cmd := pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEscape})

		if m.modal != modalNone || m.Selected() != "" || quits(cmd) {
			t.Errorf("modal %v, selected %q, quits %v; want the plain picker", m.modal, m.Selected(), quits(cmd))
		}
		m = landRefresh(t, m, cmd)
		if got := selectedSessionName(t, m); got != "bravo-d4e5f6" {
			t.Errorf("cursor on %q, want the taken session's row", got)
		}
	})

	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'k', Text: "k"}, {Code: tea.KeyDown}} {
		t.Run(key.String()+" does nothing", func(t *testing.T) {
			m := takenModel(t, takenOverSSHAsk, takenSessions)

			m, cmd := pressKeys(m, key)

			if m.modal != modalSignpost || m.Selected() != "" || cmd != nil {
				t.Errorf("modal %v, selected %q, cmd %v; want the key ignored", m.modal, m.Selected(), cmd != nil)
			}
		})
	}
}

func TestSignpost_Watch(t *testing.T) {
	watching := func(t *testing.T) Model {
		t.Helper()
		m := takenModel(t, takenOverSSHAsk, takenSessions)
		m, read := pressKeys(m, keySpaceMsg())
		if !previewing(m) || m.modal != modalNone || m.preview.session != "bravo-d4e5f6" {
			t.Fatalf("modal %v, previewing %q; want the taken session's preview", m.modal, m.preview.session)
		}
		return landRead(t, m, read)
	}

	t.Run("Space shows the session read-only, as the preview does", func(t *testing.T) {
		m := watching(t)

		if body := lastBodyRow(m); body != "the session's screen" {
			t.Errorf("body = %q, want the session's history", body)
		}
		if m.Selected() != "" {
			t.Errorf("selected %q, want nothing attached", m.Selected())
		}
	})

	t.Run("Esc from the watch goes back to the modal, the cursor on the session's row", func(t *testing.T) {
		m, _ := pressKeys(watching(t), keyEsc)

		if m.modal != modalSignpost || m.signpost.session.Name != "bravo-d4e5f6" || m.signpost.By != takenOverSSHAsk.By {
			t.Fatalf("modal %v on %q by %q; want the taken modal again", m.modal, m.signpost.session.Name, m.signpost.By)
		}
		if got := selectedSessionName(t, m); got != "bravo-d4e5f6" {
			t.Errorf("cursor on %q, want the taken session's row", got)
		}

		m, cmd := pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.Selected() != "bravo-d4e5f6" || !quits(cmd) {
			t.Errorf("selected %q, quits %v; want Enter taking it back", m.Selected(), quits(cmd))
		}
	})

	t.Run("Esc from a watch stepped to another session goes back to the modal on the taken one", func(t *testing.T) {
		m := stepPreview(t, watching(t), tea.KeyPressMsg{Code: tea.KeyDown})
		if m.preview.session == "bravo-d4e5f6" {
			t.Fatalf("stepped to %q, want another session", m.preview.session)
		}

		m, _ = pressKeys(m, keyEsc)

		if m.modal != modalSignpost || selectedSessionName(t, m) != "bravo-d4e5f6" {
			t.Errorf("modal %v, cursor on %q; want the taken modal on the taken session", m.modal, selectedSessionName(t, m))
		}
	})

	t.Run("Enter from the watch takes the session back", func(t *testing.T) {
		m, cmd := pressKeys(watching(t), tea.KeyPressMsg{Code: tea.KeyEnter})

		if m.Selected() != "bravo-d4e5f6" || !quits(cmd) || m.signpost.watching {
			t.Errorf("selected %q, quits %v, watching %v; want the session picked", m.Selected(), quits(cmd), m.signpost.watching)
		}
	})

	t.Run("Enter on another session stepped to opens that, done with the screen", func(t *testing.T) {
		m := stepPreview(t, watching(t), tea.KeyPressMsg{Code: tea.KeyDown})
		other := m.preview.session

		m, cmd := pressKeys(m, keyEnter)

		if other == "bravo-d4e5f6" || m.Selected() != other || !quits(cmd) || m.signpost.up() {
			t.Errorf("selected %q, quits %v, the screen up %v; want %q picked", m.Selected(), quits(cmd), m.signpost.up(), other)
		}
	})

	t.Run("Esc from the picker's own preview after the modal closed stays on the list", func(t *testing.T) {
		m, _ := pressKeys(takenModel(t, takenOverSSHAsk, takenSessions), tea.KeyPressMsg{Code: tea.KeyEscape})
		m = openPreviewOn(t, m)

		if m, _ = pressKeys(m, keyEsc); m.modal != modalNone {
			t.Errorf("modal = %v, want the plain picker", m.modal)
		}
	})
}

// The first listing and the projects are read at once, so either can land
// first.
// landRefresh runs cmd, which must read the list again, and delivers what it reads.
func landRefresh(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("want the list read again, got no command")
	}
	msg, ok := cmd().(SessionsMsg)
	if !ok {
		t.Fatalf("the command read %T, want the list read again", msg)
	}
	return deliver(t, m, msg)
}

func TestSignpost_KeysTypedAhead(t *testing.T) {
	t.Run("before the rows land, a key is dropped, Ctrl+C aside", func(t *testing.T) {
		m := takenPicker(t, takenOverSSHAsk, takenSessions)

		for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: 'q', Text: "q"}, {Code: tea.KeyEnter}, keySpaceMsg()} {
			var cmd tea.Cmd
			if m, cmd = pressKeys(m, key); cmd != nil || m.Selected() != "" {
				t.Errorf("%v: cmd %v, selected %q; want the key dropped", key, cmd != nil, m.Selected())
			}
		}
		if _, cmd := pressKeys(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !quits(cmd) {
			t.Error("Ctrl+C did not quit")
		}

		m = deliver(t, m, SessionsMsg{Sessions: takenSessions})
		if m.modal != modalSignpost || selectedSessionName(t, m) != "bravo-d4e5f6" {
			t.Errorf("modal %v, cursor on %q; want the modal on the taken session, no key typed ahead acting", m.modal, selectedSessionName(t, m))
		}
	})

	t.Run("a session not listed lets keys act again", func(t *testing.T) {
		m := deliver(t, takenPicker(t, Signpost{Session: "gone-x9y8z7"}, takenSessions), SessionsMsg{Sessions: takenSessions})

		if _, cmd := pressKeys(m, tea.KeyPressMsg{Code: 'q', Text: "q"}); !quits(cmd) {
			t.Error("q did not quit the plain picker")
		}
	})
}

// sessionReaderStub is a SessionReader answering every read alike, counting them.
type sessionReaderStub struct {
	session Session
	found   bool
	err     error
	reads   int
}

func (r *sessionReaderStub) ReadSession(name string) (Session, bool, error) {
	r.reads++
	if r.found && r.session.Name == "" {
		return Session{Name: name}, true, r.err
	}
	return r.session, r.found, r.err
}

// sightings is a SignpostReader answering each read with the next of seen, and every
// one after with the last. A nil one is a read that couldn't tell.
type sightings struct {
	seen  []*Sighting
	asked []Signpost
}

func (s *sightings) Sight(at Signpost) (Sighting, error) {
	s.asked = append(s.asked, at)
	now := s.seen[min(len(s.asked), len(s.seen))-1]
	if now == nil {
		return Sighting{}, errors.New("session bravo-d4e5f6 is not answering")
	}
	return *now, nil
}

func (s *sightings) then(seen ...*Sighting) { s.seen, s.asked = seen, nil }

const checklist = "bravo-d4e5f6"

// snoozedAt is the release checklist as its row shows it once a snooze put it to
// sleep at at.
func snoozedAt(at time.Time) Session {
	return Session{Name: checklist, Label: "release checklist", Asleep: true, Snoozed: true, Doing: agents.Doing{Since: at}}
}

// killedAt is the release checklist as its row shows it, killed at at.
func killedAt(at time.Time) Session {
	return Session{Name: checklist, Label: "release checklist", Killed: at}
}

// followedPicker is a picker open on a signpost, its session read through reader as
// time goes by.
type followedPicker struct {
	*tickedPicker
	reader   *sightings
	lister   *rowActionLister
	restorer *restorerStub
}

// follow has a picker open on at, its list holding the release checklist as row.
func follow(t *testing.T, at Signpost, row Session, seen ...*Sighting) *followedPicker {
	t.Helper()
	p := &followedPicker{
		reader:   &sightings{seen: seen},
		lister:   &rowActionLister{sessions: []Session{takenSessions[0], row, takenSessions[2]}},
		restorer: &restorerStub{},
	}
	if len(seen) == 0 {
		p.reader.seen = []*Sighting{{Where: at.Where, By: at.By, Session: row}}
	}
	at.Session = checklist
	p.tickedPicker = ticked(t, Build(Deps{
		Lister: p.lister, Theme: theme.ConstantNomination(testDarkTheme(t)), History: historyFor(t, "the session's screen", p.lister.sessions[:1]),
		Transcripts: fakeTranscripts{by: map[string]string{checklist: "what was saved"}}, Restorer: p.restorer,
		Signpost: at, SignpostReader: p.reader, SignpostEvery: SignpostEvery,
	}))
	t.Cleanup(func() { p.StopWatching() })
	p.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	p.send(SessionsMsg{Sessions: p.lister.sessions})
	p.send(ProjectsLoadedMsg{})
	p.after(moveSettle)
	if p.modal != modalSignpost {
		t.Fatalf("setup: modal %v, want the signpost", p.modal)
	}
	return p
}

// lists has the next listing show the release checklist as row.
func (p *followedPicker) lists(row Session) {
	p.lister.sessions = []Session{takenSessions[0], row, takenSessions[2]}
}

func (p *followedPicker) requireReads(want ...string) {
	p.t.Helper()
	if rows := modalRows(ansi.Strip(p.View().Content)); !slices.Equal(rows, want) {
		p.t.Errorf("the screen reads %q, want %q", rows, want)
	}
}

var (
	takenScreen      = []string{"⇄ Open on another device", "release checklist", "", "Taken by SSH from 192.168.1.20.", "⏎ take it back   space watch   esc picker"}
	backgroundScreen = []string{"▹ Running in the background", "release checklist", "⏎ open   space watch   esc picker"}
)

func snoozedScreen(ago string) []string {
	return []string{"⏾ Snoozed", "release checklist", "", "Snoozed " + ago + ".", "⏎ open   space preview   esc picker"}
}

func killedScreen(ago string) []string {
	return []string{"✕ Killed", "release checklist", "", "Killed " + ago + ".", "⏎ open   space preview   esc picker"}
}

func endedScreen(how string) []string {
	return []string{"✕ Session ended", "release checklist", "", how, "⏎ picker   q quit"}
}

func TestSignpost_SaysWhereItsSessionIs(t *testing.T) {
	runInBubble(t, "snoozed, and how long ago", func(t *testing.T) {
		p := follow(t, Signpost{Where: Snoozed}, snoozedAt(time.Now().Add(-14*time.Hour)))
		p.requireReads(snoozedScreen("14 hours ago")...)
	})

	runInBubble(t, "snoozed, whatever the attach was judged by, once it is listed so", func(t *testing.T) {
		p := follow(t, Signpost{By: takenOverSSHAsk.By}, snoozedAt(time.Now()))
		p.requireReads(snoozedScreen("just now")...)
	})

	runInBubble(t, "put to sleep by a stop, it has ended", func(t *testing.T) {
		stopped := snoozedAt(time.Now())
		stopped.Snoozed = false
		p := follow(t, takenOverSSHAsk, stopped)
		p.requireReads(endedScreen("Ended after it was taken by SSH from 192.168.1.20.")...)
	})

	runInBubble(t, "killed, and how long ago", func(t *testing.T) {
		p := follow(t, Signpost{Where: Killed}, killedAt(time.Now().Add(-5*time.Minute)))
		p.requireReads(killedScreen("5 minutes ago")...)
	})

	runInBubble(t, "killed, whatever the attach was judged by, once it is listed so", func(t *testing.T) {
		p := follow(t, Signpost{By: takenOverSSHAsk.By}, killedAt(time.Now()))
		p.requireReads(killedScreen("just now")...)
	})

	live := takenSessions[1]
	taken := &Sighting{By: takenOverSSHAsk.By, Session: live}
	inBackground := &Sighting{Where: InBackground, Session: live}
	ended := &Sighting{Where: Ended}
	relabelled := live
	relabelled.Label = "shipped checklist"
	snoozed := func() *Sighting { return &Sighting{Where: Snoozed, Session: snoozedAt(time.Now())} }
	killed := func() *Sighting { return &Sighting{Where: Killed, Session: killedAt(time.Now())} }

	for name, tt := range map[string]struct {
		from  Signpost
		seen  func() []*Sighting
		reads []string
	}{
		"taken, then snoozed":                  {takenOverSSHAsk, func() []*Sighting { return []*Sighting{snoozed()} }, snoozedScreen("just now")},
		"taken, then killed":                   {takenOverSSHAsk, func() []*Sighting { return []*Sighting{killed()} }, killedScreen("just now")},
		"taken, then left by that terminal":    {takenOverSSHAsk, func() []*Sighting { return []*Sighting{inBackground} }, backgroundScreen},
		"taken, then ended":                    {takenOverSSHAsk, func() []*Sighting { return []*Sighting{ended} }, endedScreen("Ended after it was taken by SSH from 192.168.1.20.")},
		"taken nobody knows where, then ended": {Signpost{}, func() []*Sighting { return []*Sighting{ended} }, endedScreen("It has ended.")},
		"in the background, then ended": {
			takenOverSSHAsk, func() []*Sighting { return []*Sighting{inBackground, ended} }, endedScreen("It has ended."),
		},
		"in the background, then snoozed": {takenOverSSHAsk, func() []*Sighting { return []*Sighting{inBackground, snoozed()} }, snoozedScreen("just now")},
		"in the background, then killed":  {takenOverSSHAsk, func() []*Sighting { return []*Sighting{inBackground, killed()} }, killedScreen("just now")},
		"in the background, then taken":   {Signpost{}, func() []*Sighting { return []*Sighting{inBackground, taken} }, takenScreen},
		"killed, then opened and killed again between two reads": {
			takenOverSSHAsk, func() []*Sighting {
				return []*Sighting{{Where: Killed, Session: killedAt(time.Now().Add(-5 * time.Minute))}, killed()}
			}, killedScreen("just now"),
		},
		"where it was taken, once that is told": {
			Signpost{}, func() []*Sighting { return []*Sighting{{Session: live}, taken} }, takenScreen,
		},
		"still taken, where no longer told": {takenOverSSHAsk, func() []*Sighting { return []*Sighting{{Session: live}} }, takenScreen},
		"relabelled": {
			takenOverSSHAsk, func() []*Sighting { return []*Sighting{{By: takenOverSSHAsk.By, Session: relabelled}} },
			slices.Replace(slices.Clone(takenScreen), 1, 2, "shipped checklist"),
		},
		"a read that can't tell, which changes nothing, then one that can": {
			takenOverSSHAsk, func() []*Sighting { return []*Sighting{nil, nil, snoozed()} }, snoozedScreen("just now"),
		},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := follow(t, tt.from, live)
			seen := tt.seen()
			p.reader.then(seen...)
			p.after(time.Duration(len(seen)) * SignpostEvery)
			p.requireReads(tt.reads...)
		})
	}

	runInBubble(t, "snoozed, then opened elsewhere, left, and snoozed again", func(t *testing.T) {
		p := follow(t, Signpost{Where: Snoozed}, snoozedAt(time.Now().Add(-3*day)))
		for _, step := range []struct {
			seen  *Sighting
			reads []string
		}{{taken, takenScreen}, {inBackground, backgroundScreen}, {snoozed(), snoozedScreen("just now")}, {ended, endedScreen("It has ended.")}} {
			p.reader.then(step.seen)
			p.after(SignpostEvery)
			p.requireReads(step.reads...)
		}
	})

	runInBubble(t, "snoozed, killed, opened elsewhere, killed again, opened and snoozed, and at last killed for good", func(t *testing.T) {
		p := follow(t, Signpost{Where: Snoozed}, snoozedAt(time.Now().Add(-3*day)))
		for _, step := range []struct {
			seen  *Sighting
			reads []string
		}{
			{killed(), killedScreen("just now")},
			{taken, takenScreen},
			{killed(), killedScreen("just now")},
			{snoozed(), snoozedScreen("just now")},
			{killed(), killedScreen("just now")},
			{ended, endedScreen("It has ended.")},
		} {
			p.reader.then(step.seen)
			p.after(SignpostEvery)
			p.requireReads(step.reads...)
		}
	})
}

func TestAgoWords(t *testing.T) {
	for ago, want := range map[time.Duration]string{
		-time.Minute: "just now", 0: "just now", 59 * time.Second: "just now",
		time.Minute: "1 minute ago", 5*time.Minute + 59*time.Second: "5 minutes ago",
		time.Hour: "1 hour ago", 14 * time.Hour: "14 hours ago", day: "1 day ago", 3*day + 23*time.Hour: "3 days ago",
	} {
		if got := agoWords(testNow.Add(-ago), testNow); got != want {
			t.Errorf("%v ago reads %q, want %q", ago, got, want)
		}
	}
	if got := agoWords(time.Time{}, testNow); got != "" {
		t.Errorf("no time reads %q, want nothing", got)
	}
}

// A screen left up for days must cost next to nothing, and each message redraws it.
func TestSignpost_AsksOftenAndSaysOnlyWhatChanges(t *testing.T) {
	// landed is every message a picker takes in over d but those of its own keys.
	landed := func(p *followedPicker, d time.Duration) (msgs []tea.Msg) {
		until := time.After(d)
		for {
			select {
			case msg := <-p.msgs:
				if msg == nil { // As of a watch that was ended, which the program drops.
					continue
				}
				msgs = append(msgs, msg)
				p.send(msg)
			case <-until:
				return msgs
			}
		}
	}

	runInBubble(t, "nothing, while nothing does", func(t *testing.T) {
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.reader.then(p.reader.seen...)
		if msgs := landed(p, time.Hour); len(msgs) != 0 || len(p.reader.asked) < 1700 {
			t.Errorf("%d messages for %d reads in an hour, want none, and a read every %v", len(msgs), len(p.reader.asked), SignpostEvery)
		}
	})

	runInBubble(t, "nothing, while its agent works on out of sight", func(t *testing.T) {
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		busy := takenSessions[1]
		busy.Doing, busy.Cwd = agents.Doing{Mark: agents.Working, Since: time.Now()}, "/srv/api"
		p.reader.then(&Sighting{By: takenOverSSHAsk.By, Session: busy})
		if msgs := landed(p, time.Minute); len(msgs) != 0 {
			t.Errorf("it said %+v, want nothing", msgs)
		}
	})

	runInBubble(t, "the age, as that changes and no oftener, though its session can't be read", func(t *testing.T) {
		p := follow(t, Signpost{Where: Snoozed}, snoozedAt(time.Now()), nil)
		if msgs := landed(p, 5*time.Minute); len(msgs) != 5 {
			t.Errorf("%d messages in five minutes, want one for each", len(msgs))
		}
		p.requireReads(snoozedScreen("5 minutes ago")...)
		p.after(3*time.Hour - 5*time.Minute)
		if msgs := landed(p, 50*time.Minute); len(msgs) != 0 {
			t.Errorf("%d messages within the hour, want none", len(msgs))
		}
		p.requireReads(snoozedScreen("3 hours ago")...)
	})

	runInBubble(t, "the age of one killed, and nothing else of it", func(t *testing.T) {
		p := follow(t, Signpost{Where: Killed}, killedAt(time.Now()))
		if msgs := landed(p, 5*time.Minute); len(msgs) != 5 {
			t.Errorf("%d messages in five minutes, want one for each", len(msgs))
		}
		p.requireReads(killedScreen("5 minutes ago")...)
	})

	runInBubble(t, "nothing more once it has ended, or the screen is closed", func(t *testing.T) {
		for _, close := range []func(p *followedPicker){
			func(p *followedPicker) { p.reader.then(&Sighting{Where: Ended}); p.after(SignpostEvery) },
			func(p *followedPicker) { p.press(keyEsc) },
		} {
			p := follow(t, takenOverSSHAsk, takenSessions[1])
			close(p)
			p.reader.then(p.reader.seen...)
			if p.after(time.Minute); len(p.reader.asked) != 0 {
				t.Errorf("read %d times more, want none", len(p.reader.asked))
			}
		}
	})

	runInBubble(t, "nothing more once the picker has gone", func(t *testing.T) {
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.StopWatching()
		if time.Sleep(time.Minute); len(p.reader.asked) != 0 {
			t.Errorf("read %d times more, want none", len(p.reader.asked))
		}
	})

	runInBubble(t, "nothing of the list it covers, which is looked at again as it goes", func(t *testing.T) {
		watcher := &watcherStub{stamp: Stamp{Sessions: "s1"}}
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.watcher, p.watchEvery = watcher, WatchSessionsEvery
		p.send(SessionsMsg{Sessions: p.lister.sessions})
		watcher.doing = map[string]agents.Doing{"alpha-a1b2c3": {Mark: agents.Asking, Since: time.Now()}}
		if msgs := landed(p, time.Minute); len(msgs) != 0 || watcher.looks != 0 {
			t.Errorf("the list said %+v, looked at %d times; want nothing under the screen", msgs, watcher.looks)
		}
		p.press(keySpace)
		if p.after(2 * WatchSessionsEvery); p.rowOf("alpha-a1b2c3").Doing.Mark != agents.Asking {
			t.Error("the list isn't watched as its session is, though arrows step through it there")
		}
		p.press(keyEsc)
		if watcher.looks = 0; len(landed(p, time.Minute)) != 0 || watcher.looks != 0 {
			t.Errorf("looked at %d times back under the screen, want none", watcher.looks)
		}
		p.press(keyEsc)
		if p.after(2 * WatchSessionsEvery); watcher.looks == 0 {
			t.Error("the list isn't watched once the screen has gone")
		}
	})
}

// What is kept of a session, snoozed or killed, is opened and looked at alike.
func TestSignpost_Kept_Keys(t *testing.T) {
	for name, kept := range map[string]struct {
		where Whereabouts
		row   func(at time.Time) Session
		reads func(ago string) []string
	}{
		"snoozed": {Snoozed, snoozedAt, snoozedScreen},
		"killed":  {Killed, killedAt, killedScreen},
	} {
		t.Run(name, func(t *testing.T) {
			keysOfOneKept(t, func(t *testing.T) *followedPicker {
				t.Helper()
				return follow(t, Signpost{Where: kept.where}, kept.row(time.Now().Add(-14*time.Hour)))
			}, kept.reads)
		})
	}
}

// keysOfOneKept holds the keys of the screen kept opens, its session ended 14 hours ago, to
// what they do on any. reads is that screen.
func keysOfOneKept(t *testing.T, kept func(t *testing.T) *followedPicker, reads func(ago string) []string) {
	t.Helper()

	runInBubble(t, "Enter brings it back and opens it", func(t *testing.T) {
		p := kept(t)
		p.press(keyEnter)
		if p.Selected() != checklist || !p.leaving || len(p.restorer.asked) != 1 || p.restorer.asked[0].Name != checklist {
			t.Errorf("selected %q, brought back %+v; want the session brought back, then opened", p.Selected(), p.restorer.asked)
		}
	})

	runInBubble(t, "from its preview too", func(t *testing.T) {
		p := kept(t)
		p.press(keySpace, keyEnter)
		if p.Selected() != checklist || len(p.restorer.asked) != 1 {
			t.Errorf("selected %q, brought back %+v; want the session brought back, then opened", p.Selected(), p.restorer.asked)
		}
	})

	for name, keys := range map[string][]tea.KeyPressMsg{"the screen": {keyEnter}, "its preview": {keySpace, keyEnter}} {
		runInBubble(t, "one that can't be brought back from "+name+" leaves the screen up, saying why", func(t *testing.T) {
			p := kept(t)
			p.restorer.err = errors.New(stillAsleep)
			p.press(keys...)
			want := slices.Insert(reads("14 hours ago"), 4, "", "⚠ Couldn't bring back Reading notes: refused. It's", "still asleep.")
			p.requireReads(want...)
			p.after(flashAutoClearDuration)
			p.press(keyDown)
			p.requireReads(reads("14 hours ago")...)
			if p.owed() != 0 {
				t.Error("it is still to be told, though it was read and answered")
			}
		})
	}

	for name, tt := range map[string]struct {
		turned Sighting
		reads  []string
	}{
		"opened elsewhere": {Sighting{By: takenOverSSHAsk.By, Session: takenSessions[1]}, takenScreen},
		"ended":            {Sighting{Where: Ended}, endedScreen("It has ended.")},
	} {
		runInBubble(t, "why it couldn't be brought back goes once it has "+name+", and isn't told after", func(t *testing.T) {
			p := kept(t)
			p.restorer.err = errors.New(stillAsleep)
			p.press(keyEnter)
			p.reader.then(&tt.turned)
			p.after(SignpostEvery)
			p.requireReads(tt.reads...)
			if p.owed() != 0 {
				t.Error("it is still to be told, though it no longer holds")
			}
		})
	}

	runInBubble(t, "why anything else failed stays, whatever becomes of the session", func(t *testing.T) {
		p := kept(t)
		p.failures.add(FailureOf(checklist, errDisk))
		p.failedToOpen("alpha-a1b2c3", errDisk) // Untold since the picker before.
		p.reader.then(&Sighting{Where: Ended})
		p.after(SignpostEvery)
		if owed := p.owed(); owed != 2 {
			t.Errorf("%d still to be told, want why it wasn't renamed, say, and why another wasn't opened", owed)
		}
	})

	runInBubble(t, "an open that takes a while says so, and Esc leaves it for the picker", func(t *testing.T) {
		p := kept(t)
		p.sessionRestorer = &slowRestorer{takes: time.Second}
		p.press(keyEnter)
		p.after(openingSaidAfter)
		p.requireReads(slices.Insert(reads("14 hours ago"), 4, "", "Opening release checklist…")...)
		p.press(keyEsc)
		if p.after(time.Second); p.modal != modalNone || p.Selected() != "" {
			t.Errorf("modal %v, selected %q; want the picker, nothing opened", p.modal, p.Selected())
		}
	})

	runInBubble(t, "its session, running as it is brought back, isn't told of as in the background", func(t *testing.T) {
		p := kept(t)
		p.sessionRestorer = &slowRestorer{takes: 2 * SignpostEvery}
		p.press(keyEnter)
		p.reader.then(&Sighting{Where: InBackground, Session: takenSessions[1]})
		p.after(SignpostEvery + openingSaidAfter)
		p.requireReads(slices.Insert(reads("14 hours ago"), 4, "", "Opening release checklist…")...)
		if p.after(2 * SignpostEvery); p.Selected() != checklist {
			t.Errorf("selected %q, want it opened", p.Selected())
		}
	})

	runInBubble(t, "Space previews what was saved, and Esc comes back", func(t *testing.T) {
		p := kept(t)
		p.press(keySpace)
		p.after(time.Second)
		if body := lastBodyRow(p.Model); p.modal != modalNone || body != "what was saved" {
			t.Errorf("modal %v, the preview shows %q; want what was saved", p.modal, body)
		}
		p.press(keyEsc)
		p.requireReads(reads("14 hours ago")...)
	})

}

func TestSignpost_Snoozed_Keys(t *testing.T) {
	snoozed := func(t *testing.T) *followedPicker {
		t.Helper()
		return follow(t, Signpost{Where: Snoozed}, snoozedAt(time.Now().Add(-14*time.Hour)))
	}

	runInBubble(t, "Esc goes to the picker, on its row", func(t *testing.T) {
		p := snoozed(t)
		p.press(keyEsc)
		if p.modal != modalNone || p.leaving || selectedSessionName(t, p.Model) != checklist {
			t.Errorf("modal %v, quit %v, the cursor on %q; want the picker on its row", p.modal, p.leaving, selectedSessionName(t, p.Model))
		}
	})

	runInBubble(t, "one read asleep since the list was, brought back all the same", func(t *testing.T) {
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.reader.then(&Sighting{Where: Snoozed, Session: snoozedAt(time.Now())})
		p.after(SignpostEvery + moveSettle)
		p.press(keyEnter)
		if p.Selected() != checklist || len(p.restorer.asked) != 1 {
			t.Errorf("selected %q, brought back %+v; want it brought back first", p.Selected(), p.restorer.asked)
		}
	})
}

func TestSignpost_Killed_Keys(t *testing.T) {
	// The row under the heading is no line a cursor meant for the session goes to.
	requireOffIt := func(t *testing.T, p *followedPicker) {
		t.Helper()
		if on := idOf(p.highlighted()); p.modal != modalNone || p.leaving || on.kind != lineSession || on.key == checklist {
			t.Errorf("modal %v, quit %v, the cursor on %v; want the picker, on another session", p.modal, p.leaving, on)
		}
		if p.killedOpen || !p.says("KILLED") {
			t.Error("the heading of those killed isn't there, folded")
		}
	}

	for name, open := range map[string]func(t *testing.T) *followedPicker{
		"as the picker opens": func(t *testing.T) *followedPicker {
			return follow(t, Signpost{Where: Killed}, killedAt(time.Now()))
		},
		"as it was watched elsewhere": func(t *testing.T) *followedPicker {
			p := follow(t, takenOverSSHAsk, takenSessions[1])
			p.reader.then(&Sighting{Where: Killed, Session: killedAt(time.Now())})
			p.after(SignpostEvery + moveSettle)
			p.lists(killedAt(time.Now()))
			return p
		},
	} {
		runInBubble(t, "Esc goes to the picker, its session killed "+name+", and an Enter on its way opens no other", func(t *testing.T) {
			p := open(t)
			p.press(keyEsc, keyEnter)
			requireOffIt(t, p)
			p.after(moveSettle)
			requireOffIt(t, p)
			if p.press(keyEnter); !p.leaving || p.Selected() == checklist {
				t.Errorf("a moment later Enter opened %q, want the session highlighted", p.Selected())
			}
		})
	}

	// The cursor was on another while it was killed.
	t.Run("Esc goes to its row once it is back", func(t *testing.T) {
		back := func(where Whereabouts, row Session) func(p *followedPicker) {
			return func(p *followedPicker) {
				p.reader.then(&Sighting{Where: where, Session: row})
				p.lists(row)
				p.after(SignpostEvery + moveSettle)
			}
		}
		killed := Signpost{Where: Killed}
		for name, tt := range map[string]struct {
			from  Signpost
			turns func(p *followedPicker)
			keys  []tea.KeyPressMsg
		}{
			"opened elsewhere":    {killed, back(Elsewhere, takenSessions[1]), []tea.KeyPressMsg{keyEsc}},
			"in the background":   {killed, back(InBackground, takenSessions[1]), []tea.KeyPressMsg{keyEsc}},
			"opened, then asleep": {killed, back(Snoozed, snoozedAt(testNow)), []tea.KeyPressMsg{keyEsc}},
			"taken, killed, and opened elsewhere": {takenOverSSHAsk, func(p *followedPicker) {
				back(Killed, killedAt(testNow))(p)
				back(Elsewhere, takenSessions[1])(p)
			}, []tea.KeyPressMsg{keyEsc}},
			"an open here that failed half way": {killed, func(p *followedPicker) {
				p.restorer.err = errors.New("Couldn't bring back release checklist: refused. It's asleep now.")
				p.lists(snoozedAt(testNow))
				p.press(keyEnter)
				p.after(moveSettle)
			}, []tea.KeyPressMsg{keyEsc}},
			"by way of its preview": {killed, func(p *followedPicker) {
				p.press(keySpace)
				back(Elsewhere, takenSessions[1])(p)
			}, []tea.KeyPressMsg{keyEsc, keyEsc}},
		} {
			runInBubble(t, name, func(t *testing.T) {
				row := takenSessions[1]
				if tt.from.Where == Killed {
					row = killedAt(testNow)
				}
				p := follow(t, tt.from, row)
				tt.turns(p)
				p.press(tt.keys...)
				p.after(moveSettle)
				if p.modal != modalNone || selectedSessionName(t, p.Model) != checklist {
					t.Errorf("modal %v, the cursor on %q; want the picker, on its row", p.modal, selectedSessionName(t, p.Model))
				}
			})
		}
	})

	runInBubble(t, "an open that failed with the session asleep says why still, over the screen of that", func(t *testing.T) {
		at := time.Now().Add(-5 * time.Minute)
		p := follow(t, Signpost{Where: Killed}, killedAt(at))
		p.restorer.err = errors.New("Couldn't bring back release checklist: refused. It's asleep now.")
		p.lists(snoozedAt(at))
		p.press(keyEnter)
		p.requireReads(slices.Insert(snoozedScreen("5 minutes ago"), 4, "", "⚠ Couldn't bring back release checklist: refused.", "It's asleep now.")...)
	})

	runInBubble(t, "one snoozed since it couldn't be brought back says no more of that", func(t *testing.T) {
		p := follow(t, Signpost{Where: Killed}, killedAt(time.Now().Add(-5*time.Minute)))
		p.restorer.err = errors.New("Couldn't bring back release checklist: refused. It's still under Killed.")
		p.press(keyEnter)
		p.reader.then(&Sighting{Where: Snoozed, Session: snoozedAt(time.Now())})
		p.after(SignpostEvery)
		p.requireReads(snoozedScreen("just now")...)
	})
}

// A key pressed on one state of the screen was meant for that.
func TestSignpost_HearsNoKeyForAMomentAsItTurns(t *testing.T) {
	snoozed, killed := Sighting{Where: Snoozed, Session: snoozedAt(testNow)}, Sighting{Where: Killed, Session: killedAt(testNow)}
	taken := Sighting{By: takenOverSSHAsk.By, Session: takenSessions[1]}
	for name, tt := range map[string]struct{ from, to Sighting }{
		"to snoozed":              {taken, snoozed},
		"to killed":               {taken, killed},
		"to ended":                {taken, Sighting{Where: Ended}},
		"from snoozed to killed":  {snoozed, killed},
		"from killed to taken":    {killed, taken},
		"from killed to snoozed":  {killed, snoozed},
		"from killed to deleted":  {killed, Sighting{Where: Ended}},
		"from killed to its open": {killed, Sighting{Where: InBackground, Session: takenSessions[1]}},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := follow(t, Signpost{Where: tt.from.Where, By: tt.from.By}, tt.from.Session)
			p.reader.then(&tt.to)
			p.after(SignpostEvery - moveSettle + time.Millisecond)
			p.press(keyEnter)
			if p.modal != modalSignpost || p.leaving || len(p.restorer.asked) != 0 {
				t.Error("Enter acted as the screen turned")
			}
			p.after(moveSettle)
			if p.press(keyEnter); p.modal == modalSignpost && !p.leaving {
				t.Error("a moment later Enter did nothing")
			}
		})
	}
}

// What a watch found can be on its way as another begins, or as a listing lands.
func TestSignpost_TakesInNoReadThatIsBehind(t *testing.T) {
	for name, msg := range map[string]func(p *followedPicker) signpostSeenMsg{
		"an earlier watch's": func(p *followedPicker) signpostSeenMsg {
			return signpostSeenMsg{gen: p.signpostWatch.gen - 1, seen: &Sighting{Where: Ended}, read: p.readings.begin()}
		},
		"one begun before the last listing": func(p *followedPicker) signpostSeenMsg {
			behind := signpostSeenMsg{gen: p.signpostWatch.gen, seen: &Sighting{Where: Ended}, read: p.readings.begin()}
			p.send(SessionsMsg{Sessions: p.lister.sessions, read: p.readings.begin()})
			return behind
		},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := follow(t, takenOverSSHAsk, takenSessions[1])
			p.send(msg(p))
			p.requireReads(takenScreen...)
		})
	}
}

func TestSignpost_WhileWatching(t *testing.T) {
	watching := func(t *testing.T) *followedPicker {
		t.Helper()
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.press(keySpace)
		if p.previewForm() != previewWhole {
			t.Fatal("setup: no preview is up")
		}
		return p
	}

	runInBubble(t, "its session ending closes the preview onto the screen saying so, and the list is read again", func(t *testing.T) {
		p := watching(t)
		p.lister.sessions = []Session{takenSessions[0], takenSessions[2]}
		p.reader.then(&Sighting{Where: Ended})
		p.after(SignpostEvery)
		p.requireReads(endedScreen("Ended after it was taken by SSH from 192.168.1.20.")...)
		if p.signpost.watching || p.rowOf(checklist).Name != "" {
			t.Errorf("watching %v, its row still %+v; want neither", p.signpost.watching, p.rowOf(checklist))
		}
	})

	runInBubble(t, "z snoozes nothing, on it or on another", func(t *testing.T) {
		p := watching(t)
		snoozer := &snoozerStub{}
		p.sessionSnoozer = snoozer
		p.after(moveSettle)
		for range 2 {
			p.press(press('z'))
			if snoozed := snoozer.snoozed(p.Model); len(snoozed) != 0 || p.modal != modalNone || !p.signpost.watching {
				t.Errorf("z on %q snoozed %q, modal %v", p.preview.session, snoozed, p.modal)
			}
			p.press(keyDown)
			p.after(moveSettle)
		}
	})

	runInBubble(t, "its session snoozed, an Enter on its way brings nothing back", func(t *testing.T) {
		p := watching(t)
		p.after(moveSettle)
		p.reader.then(&Sighting{Where: Snoozed, Session: snoozedAt(time.Now())})
		p.after(SignpostEvery - moveSettle)
		if p.press(keyEnter); len(p.restorer.asked) != 0 || p.leaving || !p.signpost.watching {
			t.Error("Enter acted as the session went to sleep")
		}
		p.after(moveSettle)
		if p.press(keyEnter); p.Selected() != checklist {
			t.Errorf("selected %q a moment later, want it brought back", p.Selected())
		}
	})

	runInBubble(t, "its session snoozed while another is watched, the keys act on that one", func(t *testing.T) {
		p := watching(t)
		p.press(keyDown)
		other := p.preview.session
		p.reader.then(&Sighting{Where: Snoozed, Session: snoozedAt(time.Now())})
		p.after(SignpostEvery)
		if p.press(keyEnter); other == checklist || p.Selected() != other {
			t.Errorf("selected %q, want %q", p.Selected(), other)
		}
	})

	runInBubble(t, "its session snoozed, the preview shows what was saved, and closes to the screen saying so", func(t *testing.T) {
		p := watching(t)
		p.reader.then(&Sighting{Where: Snoozed, Session: snoozedAt(time.Now())})
		p.after(SignpostEvery + time.Second)
		if body := lastBodyRow(p.Model); !p.signpost.watching || body != "what was saved" {
			t.Errorf("watching %v, the preview shows %q; want what was saved", p.signpost.watching, body)
		}
		p.press(keyEsc)
		p.requireReads(snoozedScreen("just now")...)
	})

	killed := func(t *testing.T) *followedPicker {
		t.Helper()
		p := watching(t)
		p.reader.then(&Sighting{Where: Killed, Session: killedAt(time.Now())})
		p.lists(killedAt(time.Now()))
		p.after(SignpostEvery)
		return p
	}

	runInBubble(t, "its session killed, the preview shows what was saved, and closes to the screen saying so", func(t *testing.T) {
		p := killed(t)
		p.after(time.Second)
		if body := lastBodyRow(p.Model); !p.signpost.watching || p.preview.session != checklist || body != "what was saved" {
			t.Errorf("watching %v, the preview of %q shows %q; want what was saved of its own", p.signpost.watching, p.preview.session, body)
		}
		p.press(keyEsc)
		p.requireReads(killedScreen("just now")...)
	})

	runInBubble(t, "its session killed, an Enter on its way brings nothing back, and one after does", func(t *testing.T) {
		p := killed(t)
		if p.press(keyEnter); len(p.restorer.asked) != 0 || p.leaving || !p.signpost.watching {
			t.Error("Enter acted as the session was killed")
		}
		p.after(moveSettle)
		if p.press(keyEnter); p.Selected() != checklist || len(p.restorer.asked) != 1 || !p.restorer.asked[0].killed() {
			t.Errorf("selected %q, brought back %+v; want the killed session brought back", p.Selected(), p.restorer.asked)
		}
	})

	runInBubble(t, "its session killed, an arrow steps among the sessions there are", func(t *testing.T) {
		p := killed(t)
		p.after(moveSettle)
		for range 4 {
			p.press(keyDown)
			if p.preview.session == checklist || !p.signpost.watching {
				t.Errorf("stepped to %q, watching %v; want another session", p.preview.session, p.signpost.watching)
			}
		}
	})

	runInBubble(t, "its killed session listed as ended by a stop, the keys rest as the screen closes off its line", func(t *testing.T) {
		p := killed(t)
		stopped := snoozedAt(time.Now())
		stopped.Snoozed = false
		p.lists(stopped)
		p.send(SessionsMsg{Sessions: p.lister.sessions, read: p.readings.begin()})
		p.after(moveSettle)
		if p.press(keyEnter, keyEnter); p.modal != modalNone || p.opening.name != "" || p.leaving {
			t.Errorf("modal %v, opening %q, quit %v; want the list, and nothing opened", p.modal, p.opening.name, p.leaving)
		}
	})

	runInBubble(t, "its killed session deleted, the preview closes onto the screen saying it has ended", func(t *testing.T) {
		p := killed(t)
		p.lister.sessions = []Session{takenSessions[0], takenSessions[2]}
		p.reader.then(&Sighting{Where: Ended})
		p.after(SignpostEvery)
		p.requireReads(endedScreen("It has ended.")...)
		if p.signpost.watching || p.rowOf(checklist).Name != "" {
			t.Errorf("watching %v, its row still %+v; want neither", p.signpost.watching, p.rowOf(checklist))
		}
	})
}

// A read of one session counts no terminals, so its row keeps its dot, but for a session
// no terminal can be on.
func TestSignpost_AReadLeavesTheRowItsDot(t *testing.T) {
	row := takenSessions[1]
	row.Attached = true
	renamed, silent := takenSessions[1], takenSessions[1]
	renamed.Label, silent.NotAnswering = "shipped checklist", true
	for name, tt := range map[string]struct {
		seen Sighting
		want bool
	}{
		"running":       {Sighting{Where: Elsewhere, Session: renamed}, true},
		"asleep":        {Sighting{Where: Snoozed, Session: Session{Name: checklist, Asleep: true, Snoozed: true}}, false},
		"killed":        {Sighting{Where: Killed, Session: killedAt(testNow)}, false},
		"not answering": {Sighting{Where: Elsewhere, Session: silent}, false},
	} {
		runInBubble(t, name, func(t *testing.T) {
			p := follow(t, takenOverSSHAsk, row)
			p.reader.then(&tt.seen)
			p.after(SignpostEvery)
			got := p.rowOf(checklist)
			if got.Label != tt.seen.Session.Label || got.Asleep != tt.seen.Session.Asleep || got.killed() != tt.seen.Session.killed() || got.NotAnswering != tt.seen.Session.NotAnswering {
				t.Fatalf("setup: the row is %+v, want what was read, %+v", got, tt.seen.Session)
			}
			if got.Attached != tt.want {
				t.Errorf("the row's dot is up %v, want %v", got.Attached, tt.want)
			}
		})
	}
}

func TestSignpost_Listings(t *testing.T) {
	t.Run("a listing without the session says it has ended", func(t *testing.T) {
		m := deliver(t, takenModel(t, takenOverSSHAsk, takenSessions), SessionsMsg{Sessions: []Session{takenSessions[0], takenSessions[2]}})
		if m.modal != modalSignpost || m.signpost.Where != Ended {
			t.Errorf("modal %v, where %v; want the screen saying the session has ended", m.modal, m.signpost.Where)
		}
	})

	t.Run("a listing with the session shows it as listed", func(t *testing.T) {
		relabelled := Session{Name: checklist, Label: "shipped checklist"}
		m := deliver(t, takenModel(t, takenOverSSHAsk, takenSessions), SessionsMsg{Sessions: []Session{takenSessions[0], relabelled, takenSessions[2]}})
		if m.signpost.Where != Elsewhere || m.signpost.session != relabelled {
			t.Errorf("where %v on %+v; want the session as listed", m.signpost.Where, m.signpost.session)
		}
	})

	runInBubble(t, "a listing with the session killed says so, on the screen and over its preview", func(t *testing.T) {
		for name, keys := range map[string][]tea.KeyPressMsg{"the screen": nil, "its preview": {keySpace}} {
			p := follow(t, takenOverSSHAsk, takenSessions[1])
			p.press(keys...)
			p.send(SessionsMsg{Sessions: []Session{takenSessions[0], killedAt(time.Now()), takenSessions[2]}, read: p.readings.begin()})
			if p.signpost.Where != Killed || p.signpost.watching != (keys != nil) {
				t.Errorf("%s: where %v, watching %v; want it killed, the same still up", name, p.signpost.Where, p.signpost.watching)
			}
			if keys != nil {
				p.after(moveSettle)
				p.press(keyEsc)
			}
			p.requireReads(killedScreen("just now")...)
		}
	})

	runInBubble(t, "one that finds what was ended running doesn't say who has it, so it is left to be read", func(t *testing.T) {
		at := time.Now().Add(-14 * time.Hour)
		p := follow(t, Signpost{Where: Snoozed}, snoozedAt(at))
		p.send(SessionsMsg{Sessions: takenSessions})
		p.requireReads(snoozedScreen("14 hours ago")...)

		p = follow(t, Signpost{Where: Killed}, killedAt(at))
		p.send(SessionsMsg{Sessions: takenSessions})
		p.requireReads("✕ Killed", "release checklist", "⏎ open   space preview   esc picker")
		if p.press(keyEnter); p.Selected() != checklist || len(p.restorer.asked) != 0 {
			t.Errorf("selected %q, brought back %+v; want what runs opened", p.Selected(), p.restorer.asked)
		}
	})

	runInBubble(t, "one that finds it running as the screen opens has no age to say", func(t *testing.T) {
		running := takenSessions[1]
		running.Doing.Since = time.Now().Add(-5 * time.Hour)
		p := follow(t, Signpost{Where: Snoozed}, running)
		p.requireReads("⏾ Snoozed", "release checklist", "⏎ open   space preview   esc picker")

		p = follow(t, Signpost{Where: Killed}, running)
		p.requireReads("✕ Killed", "release checklist", "⏎ open   space preview   esc picker")
	})
}

func TestSignpost_Ended_Keys(t *testing.T) {
	ended := func(t *testing.T) *followedPicker {
		t.Helper()
		p := follow(t, takenOverSSHAsk, takenSessions[1])
		p.lister.sessions = []Session{takenSessions[0], takenSessions[2]}
		p.reader.then(&Sighting{Where: Ended})
		p.after(SignpostEvery + moveSettle)
		return p
	}

	for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc} {
		runInBubble(t, key.String()+" goes to the picker, read again, the ended session gone", func(t *testing.T) {
			p := ended(t)
			p.press(key)
			if p.modal != modalNone || p.leaving || p.rowOf(checklist).Name != "" || p.signpost.up() {
				t.Errorf("modal %v, quit %v, its row %+v; want the plain picker without it", p.modal, p.leaving, p.rowOf(checklist))
			}
		})
	}

	runInBubble(t, "q quits, picking nothing", func(t *testing.T) {
		p := ended(t)
		if p.press(press('q')); !p.leaving || p.Selected() != "" {
			t.Errorf("quit %v, selected %q; want a quit picking nothing", p.leaving, p.Selected())
		}
	})

	for _, key := range []tea.KeyPressMsg{keySpaceMsg(), press('k'), press('y'), keyDown} {
		runInBubble(t, key.String()+" does nothing", func(t *testing.T) {
			p := ended(t)
			if p.press(key); p.modal != modalSignpost || p.leaving {
				t.Errorf("modal %v, quit %v; want the key ignored", p.modal, p.leaving)
			}
		})
	}
}
