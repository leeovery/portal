package capture

import (
	"context"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/tui"
)

// What a scenario's picker does to its sessions, which stay so while it plays, and
// the screen of one it opens, as the terminal shows it once Portal has attached.

// playedRestorer has every asleep session come back: the scenario wakes it as it
// shows it.
type playedRestorer struct{}

func (playedRestorer) BringBack(tui.Session) error { return nil }

// playedCreator starts a session in the folder asked for, a shell in it.
type playedCreator struct{ sessions *fakeLister }

func (c playedCreator) CreateFromDir(dir string, _ []string) (string, error) {
	name := filepath.Base(dir) + "-x7Kd9a"
	c.sessions.add(tui.Session{Name: name, Project: dir, Dir: dir, Doing: being(agents.Shell, 0)})
	return name, nil
}

// playedHistory is the scrollback of the sessions running: an asleep one's is what
// was saved for it.
type playedHistory struct {
	sessions  *fakeLister
	histories map[string]string
}

func (h playedHistory) History(ctx context.Context, name string, lines int) ([]byte, error) {
	return fakeHistory{histories: h.histories, asleep: h.sessions.asleep()}.History(ctx, name, lines)
}

// openedSession is the session on the screen, and what its terminal shows.
type openedSession struct{ name, screen string }

// opened is the session the picker has just picked: its scrollback, and what its
// resume command prints if it was asleep, or a shell's prompt for one that has none.
// It is awake from now on, and looked at, so what its agent finished is no longer
// news.
func (s Scenario) opened(name string, sessions *fakeLister) openedSession {
	screen, ok := s.histories[name]
	sessions.change(name, func(session *tui.Session) {
		if !ok {
			screen = "~" + strings.TrimPrefix(session.Dir, fixtureHome) + " $ "
		}
		if session.Asleep {
			screen += s.resumes[name]
			session.Asleep, session.Doing = false, being(agents.Idle, 0)
		}
		if session.Doing.Mark == agents.Finished {
			session.Doing.Mark = agents.Idle
		}
	})
	return openedSession{name: name, screen: screen}
}

// view is the session's screen, filling a terminal of the size given, as the keycaps
// drawn over its first row need.
func (o openedSession) view(size tea.WindowSizeMsg) tea.View {
	rows := strings.Split(o.screen, "\n")
	rows = append(rows[max(len(rows)-size.Height, 0):], make([]string, max(size.Height-len(rows), 0))...)
	for i, row := range rows {
		rows[i] = row + strings.Repeat(" ", max(size.Width-ansi.StringWidth(row), 0))
	}
	v := tea.NewView(strings.Join(rows, "\n"))
	v.AltScreen = true
	return v
}
