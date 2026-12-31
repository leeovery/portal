package capture

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/tui"
)

// What a scenario's picker does to its sessions, which stay so while it plays, and
// the screen of one it opens, as the terminal shows it once Portal has attached.

// playedRestorer has every asleep session come back: one opened wakes as the scenario
// shows it, and one woken alone is woken here.
type playedRestorer struct{ on *stage }

func (playedRestorer) BringBack(tui.Session) (made bool, err error) { return true, nil }

func (r playedRestorer) Unopened(s tui.Session) { r.on.wake(s.Name) }

func (r playedRestorer) Wake(s tui.Session) error {
	r.on.wake(s.Name)
	return nil
}

// madeID ends the name of every session a scenario starts, as Portal's own end.
const madeID = "-x7Kd9a"

// playedCreator starts a session in the folder asked for, a shell in it.
type playedCreator struct{ sessions *fakeLister }

func (c playedCreator) CreateFromDir(dir string, _ []string) (string, error) {
	name := filepath.Base(dir) + madeID
	c.sessions.add(tui.Session{Name: name, Project: dir, Dir: dir, Doing: being(agents.Shell, 0)})
	return name, nil
}

// stage is an act as it plays: its sessions as it has left them, its scripts, and how
// long it has played.
type stage struct {
	act
	sessions *fakeLister
	scripts  scripts
	elapsed  func() time.Duration
}

// stagedOn is the act on a stage of its own, over sessions.
func (a act) stagedOn(sessions []tui.Session, elapsed func() time.Duration) *stage {
	return &stage{
		act: a, elapsed: elapsed, scripts: scriptsOf(a.beats, elapsed),
		sessions: &fakeLister{sessions: slices.Clone(sessions)},
	}
}

func (st *stage) ListSessions() ([]tui.Session, error) {
	sessions, err := st.sessions.ListSessions()
	return st.scripts.Doing(sessions), err
}

// playedHistory is the scrollback of the sessions running: an asleep one's is what
// was saved for it.
type playedHistory struct{ on *stage }

func (h playedHistory) History(ctx context.Context, name string, lines int) ([]byte, error) {
	asleep := h.on.sessions.notRunning()
	if script, ok := h.on.scripts[name]; ok && !slices.Contains(asleep, name) {
		return []byte(script.screen()), nil
	}
	return fakeHistory{histories: h.on.histories, asleep: asleep}.History(ctx, name, lines)
}

// openedSession is the session on the screen, and what its terminal shows: its script's
// screen, for one that has a script.
type openedSession struct {
	name, screen string
	script       *script
}

// opened is the session the picker has just picked: its script, or its scrollback, or a
// shell's prompt for one that has neither. It is awake from now on, and on no terminal but
// this.
func (st *stage) opened(name string) *openedSession {
	st.wake(name)
	screen, ok := st.histories[name]
	st.sessions.change(name, func(session *tui.Session) {
		if !ok {
			screen = "~" + strings.TrimPrefix(session.Dir, fixtureHome) + " $ " + blockCursor
		}
		session.Attached = false
	})
	return &openedSession{name: name, screen: screen, script: st.scripts[name]}
}

// wake has the session name run, its script going on to what waking brings, where it was
// asleep.
func (st *stage) wake(name string) {
	st.sessions.change(name, func(session *tui.Session) {
		if !session.Asleep {
			return
		}
		session.Asleep, session.Snoozed, session.Doing = false, false, being(agents.Waiting, 0)
		if script := st.scripts[name]; script != nil {
			script.hears(wakes, "")
		}
	})
}

// view is the session's screen, filling a terminal of the size given.
func (o openedSession) view(size tea.WindowSizeMsg) tea.View {
	screen := o.screen
	if o.script != nil {
		screen = o.script.screen()
	}
	return terminalView(screen, size)
}

// terminalView is what a terminal of the size given shows of screen, its foot, each row
// as wide as the terminal, as the keycaps drawn over the first need.
func terminalView(screen string, size tea.WindowSizeMsg) tea.View {
	rows := strings.Split(screen, "\n")
	rows = append(rows[max(len(rows)-size.Height, 0):], make([]string, max(size.Height-len(rows), 0))...)
	for i, row := range rows {
		row = ansi.Truncate(row, size.Width, "")
		rows[i] = row + strings.Repeat(" ", size.Width-ansi.StringWidth(row))
	}
	v := tea.NewView(strings.Join(rows, "\n"))
	v.AltScreen = true
	return v
}

// blackFor is how long the screen is black as the Mac restarts.
const blackFor = 500 * time.Millisecond

// newTerminal is the screen between a scenario's acts: black, then a terminal just
// opened, and what is typed at its prompt.
type newTerminal struct {
	greeting, typed string
	opensAt         time.Time
}

func (n newTerminal) view(size tea.WindowSizeMsg) tea.View {
	return terminalView(n.greeting+"\n~ $ "+n.typed+blockCursor, size)
}

// blockCursor is a terminal's cursor, drawn, since a demo's terminal hides its own.
const blockCursor = "\x1b[7m \x1b[0m"
