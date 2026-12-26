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
	mark    agents.Mark
	since   time.Time
	// recalled is set while mark is as the last daemon left it, the records
	// behind it unknown.
	recalled bool
	// program is the process that reports, zero when none can be told.
	program backend.Process
	// untraced is when the last report was heard, zero once it is traced.
	untraced time.Time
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
	return &session{created: r.Created, pid: r.PID, mark: r.Mark, since: r.Since, program: r.Program, recalled: true}
}

// hear takes a report.
func (s *session) hear(r programstatus.Report, now time.Time) {
	if s.recalled && r.State == programstatus.Clear && r.ID != "" {
		// One record among some unknown went, so what the rest say stands.
		return
	}
	s.recalled = false
	s.records.Apply(r, now)
	s.untraced = now
	s.remark(now)
}

// remark sets the mark the records give, new only when it differs.
func (s *session) remark(now time.Time) {
	if mark := agents.MarkOf(&s.records); mark != s.mark {
		s.mark, s.since = mark, now.UTC()
	}
}

// become has the session be the creation live, which c is connected to. Of
// another than it was known of, only what c heard is that one's.
func (s *session) become(live backend.Session, c *connection, now time.Time) {
	if s.created.Equal(live.Created) && s.pid == live.PID {
		return
	}
	s.records.ForgetBefore(c.opened)
	s.created, s.pid = live.Created.UTC(), live.PID
	s.mark, s.since, s.recalled, s.program = agents.Shell, time.Time{}, false, backend.Process{}
	s.remark(now)
}

// by has program be the process that reports. What was reported before it
// started was another's, which it has taken the place of.
func (s *session) by(program backend.Process, now time.Time) {
	if program.Same(s.program) {
		return
	}
	s.program = backend.Process{PID: program.PID, Started: program.Started.UTC()}
	s.records.ForgetBefore(program.Started)
	s.remark(now)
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
	}
	k.mu.Unlock()
	k.wake()
}

func (k *keeper) identified(c *connection, live backend.Session) {
	k.mu.Lock()
	c.identified = true
	if s := k.on(c); s != nil {
		s.become(live, c, time.Now())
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
		if !s.untraced.IsZero() && s.on != nil && s.on.identified {
			out = append(out, untraced{connection: s.on, pid: s.pid, program: s.program, heard: s.untraced})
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
	s.by(program, time.Now())
	if s.untraced.Equal(u.heard) {
		s.untraced = time.Time{}
	}
}

// records is each session's as the states file holds it: one of a known
// creation, with an agent.
func (k *keeper) records() agents.Records {
	k.mu.Lock()
	defer k.mu.Unlock()
	records := agents.Records{}
	for name, s := range k.sessions {
		if s.mark != agents.Shell && !s.created.IsZero() {
			records[name] = agents.Record{Created: s.created, PID: s.pid, Mark: s.mark, Since: s.since, Program: s.program}
		}
	}
	return records
}

// forget drops what is known of each session gone names.
func (k *keeper) forget(gone func(name string) bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.sessions, func(name string, _ *session) bool { return gone(name) })
}
