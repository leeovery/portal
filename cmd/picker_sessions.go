package cmd

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// pickerLister serves the picker its rows, each with what its session is doing, and
// the killed sessions kept still.
type pickerLister struct {
	ctx context.Context
	b   backend.Backend
	// terminals is what the picker knows of them, nil for nothing.
	terminals *terminalWatch
}

func (l pickerLister) ListSessions() ([]tui.Session, error) {
	live, err := userSessions(l.ctx, l.b)
	if err != nil {
		return nil, err
	}
	shown, _ := readShownIndex()
	sessions := shown.runningAndAsleep(l.ctx, l.b, live)
	cmp.Or(l.terminals, &terminalWatch{b: l.b}).list(sessions)
	return append(shown.doing(readAgents(), sessions), shown.killed(time.Now(), live)...), nil
}

// ReadSession reads the one session name as its row shows it, but for whether a
// terminal is on it, asking no other. A session an attach of it would find gone, held under no spelling or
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
// in the state its row shows.
func (s shownIndex) doing(heard agents.Sessions, sessions []tui.Session) []tui.Session {
	for i := range sessions {
		row := &sessions[i]
		if !row.Asleep {
			row.Doing = runningDoing(heard, *row)
		} else if entry, ok := s.idx.Lookup(row.Name); ok {
			row.Doing = asleepDoing(heard, entry)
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

// asleepDoing is since when an asleep session has been as it is. A snooze put it
// in another state. A restart, a logout or a crash didn't, so it counts from its
// agent's last change before it, or, with none heard or a shell last found at its
// prompt there, from when somebody was last in it, as it did while it ran.
func asleepDoing(heard agents.Sessions, e sessionindex.Entry) agents.Doing {
	if e.Snoozed() {
		return agents.Doing{Since: e.Asleep.At}
	}
	if last := heard.Last(e.Name, e.CreatedAt, e.PID).Since; !last.IsZero() && !e.Foreground.Prompt {
		return agents.Doing{Since: last}
	}
	return agents.Doing{Since: cmp.Or(lastIn(heard, e.Name, e.CreatedAt, e.PID), e.Asleep.At)}
}

// pickerWatcher tells an open picker what may have changed under it. It reads
// files alone: a session begun or ended anywhere changes zmx's directory, which
// holds a socket for each, and all else Portal shows of one is in its index.
type pickerWatcher struct {
	zmxDir    string
	terminals *terminalWatch
}

func newPickerWatcher(zmxDir string, terminals *terminalWatch) pickerWatcher {
	return pickerWatcher{zmxDir: zmxDir, terminals: terminals}
}

type terminalCounter interface {
	Attached() (map[string]backend.Terminals, error)
}

// terminalWatch tells which sessions a terminal somebody sees is on as terminals come and
// go. To count
// them lists every process, so it does only as the runners' directory changes, which
// each of Portal's own attaches changes as it begins, switches and ends. A terminal on
// zmx itself is told at the next listing.
type terminalWatch struct {
	b  terminalCounter
	mu sync.Mutex
	// runners is what that directory stood at as they were last counted, and again
	// whether to count them once more: a runner is there a moment before its session
	// has the terminal.
	runners string
	again   bool
	// on is which sessions had one when that could last be told.
	on map[string]bool
}

// count takes in which sessions a terminal is on. One that fails tells of some: any other
// stays as it was.
func (w *terminalWatch) count() error {
	attached, err := w.b.Attached()
	if err == nil || w.on == nil {
		w.on = make(map[string]bool, len(attached))
	}
	for name, terminals := range attached {
		w.on[name] = terminals.Seen > 0
	}
	return err
}

func (w *terminalWatch) set(sessions []tui.Session) {
	for i, s := range sessions {
		sessions[i].Attached = w.on[s.Name] && !s.NotAnswering
	}
}

// list sets which of sessions, just listed, a terminal is on. One whose count fails has
// the next look count again.
func (w *terminalWatch) list(sessions []tui.Session) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.count(); err != nil {
		w.again = true
	}
	w.set(sessions)
}

// mark sets which of sessions a terminal is on, where that may have changed. What can't
// be told stays as it was.
func (w *terminalWatch) mark(sessions []tui.Session) {
	dir, err := state.Dir()
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	runners := fileStamp(runnerreg.New(dir).Dir())
	changed := runners != w.runners
	if !changed && !w.again {
		return
	}
	w.runners, w.again = runners, changed
	_ = w.count()
	w.set(sessions)
}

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

func (w pickerWatcher) Doing(sessions []tui.Session) []tui.Session {
	heard := readAgents()
	out := make([]tui.Session, len(sessions))
	for i, s := range sessions {
		if !s.Asleep && !s.NotAnswering && s.Killed.IsZero() {
			s.Doing = runningDoing(heard, s)
		}
		out[i] = s
	}
	w.terminals.mark(out)
	return out
}
