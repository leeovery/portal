package hearing

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

// session is what is known of one session's agent.
type session struct {
	// Record is of no creation until one is known.
	agents.Record
	// last is when the latest report yet to be traced was heard, as Untraced is
	// when the first was.
	last time.Time
	// given is Untraced as records last gave it.
	given time.Time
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

// recalled is a session as the last daemon left it.
func recalled(r agents.Record) *session {
	s := &session{Record: r, last: r.Untraced, given: r.Untraced}
	for _, said := range r.Said {
		if !r.Untraced.IsZero() && said.At.After(s.last) {
			s.last = said.At
		}
	}
	return s
}

// hear takes a report, and is false for one that says nothing new.
func (s *session) hear(r programstatus.Report, now time.Time) bool {
	if s.Untraced.IsZero() {
		s.Untraced = now.UTC()
	}
	s.last = now
	return s.Said.Apply(r, now)
}

// become has the session be the creation live, which c is connected to. Of
// another than it was known of, only what c heard is that one's. It is false
// when that changes nothing said.
func (s *session) become(live backend.Session, c *connection) bool {
	if s.Created.Equal(live.Created) && s.PID == live.PID {
		return false
	}
	said := len(s.Said) > 0
	s.Created, s.PID, s.Program = live.Created.UTC(), live.PID, backend.Process{}
	s.Said = slices.DeleteFunc(s.Said, func(held programstatus.Record) bool { return held.At.Before(c.opened) })
	return said
}

// by has program be the process that reported all that isn't traced yet, none of
// it from before it started. It is false when that is the one before it.
func (s *session) by(program backend.Process) bool {
	if program.Same(s.Program) {
		return false
	}
	s.Program = backend.Process{PID: program.PID, Started: program.Started.UTC()}
	if program.Started.After(s.Untraced) {
		s.Said.GiveWay(program.Started)
	} else {
		s.Said.GiveWay(s.Untraced)
	}
	return true
}

// connected is a new connection to the session name, which takes the place of
// any before it. An ear stopped as it connected gets none: another may have the
// session by now.
func (k *keeper) connected(ctx context.Context, name string) (*connection, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if k.sessions[name] == nil {
		k.sessions[name] = &session{}
	}
	c := &connection{name: name, opened: time.Now()}
	k.sessions[name].on = c
	return c, nil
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
	if s := k.on(c); s != nil && s.hear(r, time.Now()) {
		k.changed = true
	}
	k.mu.Unlock()
	k.wake()
}

func (k *keeper) identified(c *connection, live backend.Session) {
	k.mu.Lock()
	c.identified = true
	if s := k.on(c); s != nil && s.become(live, c) {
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
			out = append(out, untraced{connection: s.on, pid: s.PID, program: s.Program, heard: s.last})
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
	if s.by(program) || !s.given.IsZero() {
		k.changed = true
	}
	if s.last.Equal(u.heard) {
		s.Untraced, s.last = time.Time{}, time.Time{}
	} else {
		// When those since began isn't kept, but it was after that one.
		s.Untraced = u.heard.Add(1).UTC()
	}
}

// records is each session's as the states file holds it.
func (k *keeper) records() agents.Records {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.changed = false
	records := agents.Records{}
	for name, s := range k.sessions {
		s.given = s.Untraced
		if r := s.Record; len(r.Said) > 0 {
			// It is written while the ears go on changing the session's own.
			r.Said = slices.Clone(r.Said)
			records[name] = r
		}
	}
	return records
}

// isChanged reports whether anything known of a session has changed since
// records was last asked, and whether that is still to be traced in part.
func (k *keeper) isChanged() (changed, tracing bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, s := range k.sessions {
		tracing = tracing || !s.Untraced.IsZero() && !s.Untraced.Equal(s.given)
	}
	return k.changed || tracing, tracing
}

// forget drops what is known of each session gone names.
func (k *keeper) forget(gone func(name string) bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.sessions, func(name string, s *session) bool {
		gone := gone(name)
		k.changed = k.changed || gone && len(s.Said) > 0
		return gone
	})
}
