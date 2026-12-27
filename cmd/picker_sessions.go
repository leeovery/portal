package cmd

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// pickerLister serves the picker its rows, each with what its session is doing.
type pickerLister struct {
	ctx context.Context
	b   backend.Backend
}

func (l pickerLister) ListSessions() ([]tui.Session, error) {
	live, err := userSessions(l.ctx, l.b)
	if err != nil {
		return nil, err
	}
	shown, _ := readShownIndex()
	return shown.doing(readAgents(), shown.runningAndAsleep(l.ctx, l.b, live)), nil
}

// ReadSession reads the one session name as its row shows it, asking no
// other. A session an attach of it would find gone, held under no spelling or
// only another, is not found; any other failure, such as a session not
// answering, tells neither.
func (l pickerLister) ReadSession(name string) (tui.Session, bool, error) {
	live, err := l.b.Session(l.ctx, name)
	if _, gone := sessionGoneError(name, err); gone {
		return tui.Session{}, false, nil
	}
	if err != nil {
		return tui.Session{}, false, err
	}
	shown, _ := readShownIndex()
	return shown.withDoing(shown.show(live)), true, nil
}

// withDoing is row, with what its agent is doing and since when.
func (s shownIndex) withDoing(row tui.Session) tui.Session {
	return s.doing(readAgents(), []tui.Session{row})[0]
}

// readAgents is what the sessions' agents are doing. What can't be read shows
// no agent anywhere.
func readAgents() agents.Sessions {
	dir, err := state.Dir()
	if err != nil {
		return agents.Sessions{}
	}
	doing, _ := agents.In(dir).Read()
	return doing
}

// doing is sessions, each with what its agent is doing, since when it has been
// in the state its row shows and, asleep, when it went to sleep.
func (s shownIndex) doing(heard agents.Sessions, sessions []tui.Session) []tui.Session {
	for i := range sessions {
		row := &sessions[i]
		if !row.Asleep {
			row.Doing = runningDoing(heard, *row)
		} else if entry, ok := s.idx.Lookup(row.Name); ok {
			row.Doing, row.Slept = asleepDoing(heard, entry), sleptIn(s.idx.Stop(), entry)
		}
	}
	return sessions
}

// runningDoing is what a running session shows as. A shell says nothing of
// itself, nor does a program nobody hears, so either counts from when somebody
// was last in it.
func runningDoing(heard agents.Sessions, s tui.Session) agents.Doing {
	doing := heard.Shows(s.Name, s.Created, s.PID, s.Foreground)
	if doing.Since.IsZero() {
		doing.Since = lastIn(heard, s.Name, s.Created, s.PID)
	}
	return doing
}

// lastIn is when somebody was last in the session name, created at created and
// running pid, as near as can be told: the latest of its making, its agent's last
// word, if it had one, and the last look, since one who quits an agent is in its
// session, and leaves it after.
func lastIn(heard agents.Sessions, name string, created time.Time, pid int) time.Time {
	times := []time.Time{created, heard.Last(name, created, pid).Since}
	if dir, err := state.Dir(); err == nil {
		// A look that can't be read is none.
		looked, _ := state.LookedAt(dir, name)
		times = append(times, looked)
	}
	return slices.MaxFunc(times, time.Time.Compare)
}

// asleepDoing is what an asleep session showed as before it went to sleep, and
// since when it has been as it is. A snooze put it in another state, of which
// there is only when. A restart, a logout or a crash didn't, so it counts from
// the last change before that.
func asleepDoing(heard agents.Sessions, e sessionindex.Entry) agents.Doing {
	if e.Snoozed() {
		return agents.Doing{Since: e.Asleep.At}
	}
	last := heard.Showed(e.Name, e.CreatedAt, e.PID, e.Foreground.Settled)
	if last.Since.IsZero() {
		last.Since = cmp.Or(lastIn(heard, e.Name, e.CreatedAt, e.PID), e.Asleep.At)
	}
	return last
}

// pickerWatcher tells an open picker what may have changed under it. It reads
// files alone: a session begun or ended anywhere changes zmx's directory, which
// holds a socket for each, and all else Portal shows of one is in its index.
type pickerWatcher struct {
	zmxDir string
}

func newPickerWatcher(zmxDir string) pickerWatcher { return pickerWatcher{zmxDir: zmxDir} }

func (w pickerWatcher) Stamp() tui.Stamp {
	stamp := tui.Stamp{Sessions: fileStamp(w.zmxDir)}
	if dir, err := state.Dir(); err == nil {
		stamp.Sessions += fileStamp(sessionindex.Path(dir))
	}
	if path, err := projectsFilePath(); err == nil {
		stamp.Projects = fileStamp(path)
	}
	return stamp
}

// fileStamp is what path stands at: another once it has been written, or made
// or removed.
func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "none;"
	}
	return fmt.Sprintf("%d %d;", info.ModTime().UnixNano(), info.Size())
}

func (pickerWatcher) Doing(sessions []tui.Session) []tui.Session {
	heard := readAgents()
	out := make([]tui.Session, len(sessions))
	for i, s := range sessions {
		if !s.Asleep && !s.NotAnswering {
			s.Doing = runningDoing(heard, s)
		}
		out[i] = s
	}
	return out
}
