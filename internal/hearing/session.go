package hearing

import (
	"maps"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

// session is what is known of one session's agent.
type session struct {
	// created and pid are the creation it is known of, zero until one is.
	created time.Time
	pid     int
	records programstatus.Records
	// recalled is what the last daemon left it at, the records behind it unknown.
	// It counts beside the records heard since until the program reports for
	// itself again, or another program reports.
	recalled agents.Told
	// program is the process that reports, zero when none can be told.
	program backend.Process
	// first and last are when the earliest and the latest report that isn't traced
	// yet were heard, zero with none.
	first, last time.Time
	// on is the connection the session is heard on.
	on *connection
}

// connection is one connection to a session.
type connection struct {
	name   string
	opened time.Time
	// identified is set once the session has said which creation it is.
	identified bool
}

func recalled(r agents.Record) *session {
	return &session{created: r.Created, pid: r.PID, recalled: r.Told(), program: r.Program}
}

// hear takes a report.
func (s *session) hear(r programstatus.Report, now time.Time) {
	if r.ID == "" {
		// Said again, what is recalled is no newer than it was.
		if since := s.recalled.Since(r.State); !since.IsZero() {
			s.records.Apply(r, since)
		}
		s.recalled = agents.Told{}
	}
	s.records.Apply(r, now)
	if s.first.IsZero() {
		s.first = now
	}
	s.last = now
}

// become has the session be the creation live, which c is connected to. Of
// another than it was known of, only what c heard is that one's.
func (s *session) become(live backend.Session, c *connection) {
	if s.created.Equal(live.Created) && s.pid == live.PID {
		return
	}
	s.created, s.pid, s.program = live.Created.UTC(), live.PID, backend.Process{}
	s.countFrom(c.opened)
}

// by has program be the process that reported all that isn't traced yet. Of any
// but the one before it, only that is its own, and none from before it started.
// No two reports nobody can be told to have made are known to be the same
// program's.
func (s *session) by(program backend.Process) {
	if program.PID != 0 && program.Same(s.program) {
		return
	}
	s.program = backend.Process{PID: program.PID, Started: program.Started.UTC()}
	if program.Started.After(s.first) {
		s.countFrom(program.Started)
	} else {
		s.countFrom(s.first)
	}
}

// countFrom has nothing reported before at count.
func (s *session) countFrom(at time.Time) {
	s.recalled = agents.Told{}
	s.records.ForgetBefore(at)
}

// record is the session as the states file holds it, false for one of no known
// creation, or with no agent.
func (s *session) record() (agents.Record, bool) {
	r, ok := agents.Tell(s.recalled, &s.records).Record()
	r.Created, r.PID, r.Program = s.created, s.pid, s.program
	return r, ok && !s.created.IsZero()
}

// connected is a new connection to the session name, which takes the place of
// any before it.
func (k *keeper) connected(name string) *connection {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.sessions[name] == nil {
		k.sessions[name] = &session{}
	}
	c := &connection{name: name, opened: time.Now()}
	k.sessions[name].on = c
	return c
}

// on is the session c is the connection of, nil once another has taken its
// place. The caller holds mu.
func (k *keeper) on(c *connection) *session {
	if s := k.sessions[c.name]; s != nil && s.on == c {
		return s
	}
	return nil
}

// reported takes a report heard on c, and wakes the loop.
func (k *keeper) reported(c *connection, r programstatus.Report) {
	k.mu.Lock()
	if s := k.on(c); s != nil {
		s.hear(r, time.Now())
		k.changed = true
	}
	k.mu.Unlock()
	k.wake()
}

func (k *keeper) identified(c *connection, live backend.Session) {
	k.mu.Lock()
	c.identified = true
	if s := k.on(c); s != nil {
		s.become(live, c)
		k.changed = true
	}
	k.mu.Unlock()
	k.wake()
}

func (k *keeper) wake() {
	select {
	case k.heard <- struct{}{}:
	default:
	}
}

// untraced is a session with a report not yet traced, as it stood when asked.
type untraced struct {
	*connection
	pid     int
	program backend.Process
	heard   time.Time
}

// untraced is each session with a report to trace whose creation is known, and
// so the process to find it under.
func (k *keeper) untraced() []untraced {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []untraced
	for _, s := range k.sessions {
		if !s.last.IsZero() && s.on != nil && s.on.identified {
			out = append(out, untraced{connection: s.on, pid: s.pid, program: s.program, heard: s.last})
		}
	}
	return out
}

// traced has program be the one that reported as u says. A report heard since
// is yet to be traced.
func (k *keeper) traced(u untraced, program backend.Process) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.on(u.connection)
	if s == nil {
		return
	}
	s.by(program)
	k.changed = true
	if s.last.Equal(u.heard) {
		s.first, s.last = time.Time{}, time.Time{}
	} else {
		// When those since began isn't kept, but it was after that one.
		s.first = u.heard.Add(1)
	}
}

// records is each session's as the states file holds it.
func (k *keeper) records() agents.Records {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.changed = false
	records := agents.Records{}
	for name, s := range k.sessions {
		if r, ok := s.record(); ok {
			records[name] = r
		}
	}
	return records
}

// isChanged reports whether anything known of a session has changed since
// records was last asked.
func (k *keeper) isChanged() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.changed
}

// forget drops what is known of each session gone names.
func (k *keeper) forget(gone func(name string) bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.sessions, func(name string, _ *session) bool {
		gone := gone(name)
		k.changed = k.changed || gone
		return gone
	})
}
