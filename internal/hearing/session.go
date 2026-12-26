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
	// Record is of no creation until one is known. Its Behind is left empty, and
	// is what behind holds.
	agents.Record
	behind []*behind
	// before is Said as it was when the reports yet to be traced began.
	before programstatus.Records
	// last is when the latest report yet to be traced was heard, as Untraced is
	// when the first was.
	last time.Time
	// given is Untraced as records last gave it.
	given time.Time
	// on is the connection the session is heard on.
	on *connection
}

// maxBehind is how many programs a session keeps that are behind its last to
// report. One more takes the place of the one longest there.
const maxBehind = 8

// behind is a program that runs still, suspended say, while another reports.
type behind struct {
	agents.Record
	// spoken is Said with each report yet to be traced taken for its own, as they
	// are if it has the terminal again.
	spoken programstatus.Records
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
	s.Behind = nil
	for _, r := range r.Behind {
		s.behind = append(s.behind, &behind{Record: r})
	}
	s.await(s.saidBefore(r.Untraced))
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
		s.await(slices.Clone(s.Said))
	}
	s.last = now
	for _, b := range s.behind {
		b.spoken.Apply(r, now)
	}
	return s.Said.Apply(r, now)
}

// await readies s for reports yet to be traced, before being what was said until
// then: each may turn out to be any program's.
func (s *session) await(before programstatus.Records) {
	s.before = before
	for _, b := range s.behind {
		b.spoken = slices.Clone(b.Said)
	}
}

func (s *session) saidBefore(at time.Time) programstatus.Records {
	return slices.DeleteFunc(slices.Clone(s.Said), func(held programstatus.Record) bool { return !held.At.Before(at) })
}

// become has the session be the creation live, which c is connected to. Of
// another than it was known of, only what c heard is that one's. It is false
// when that changes nothing said.
func (s *session) become(live backend.Session, c *connection) bool {
	if s.Created.Equal(live.Created) && s.PID == live.PID {
		return false
	}
	said := len(s.Said)+len(s.behind) > 0
	s.Created, s.PID, s.Program, s.Others, s.Crowd = live.Created.UTC(), live.PID, backend.Process{}, nil, 0
	s.behind, s.before = nil, nil
	s.Said = slices.DeleteFunc(s.Said, func(held programstatus.Record) bool { return held.At.Before(c.opened) })
	return said
}

// reporters is who may have made a report: any of programs, none for nobody. In
// group, known only where a crowd is, they had the terminal.
type reporters struct {
	programs []backend.Process
	group    int
}

// include reports whether the program that reports r is one of them, as far as
// can be told.
func (who reporters) include(r agents.Record) bool {
	return shared(r.Programs(), who.programs) || r.Crowd != 0 && r.Crowd == who.group
}

// by has who be those that reported all that isn't traced yet, none of it from
// before the first of them started. They are the same agent as those before them
// if they share a program, as a helper that comes or goes leaves them. If not,
// those before them go behind them with what they had said, if they are among
// running, and what these said when they were last there, if they were, is taken
// up again. It is false when that changes nothing.
func (s *session) by(who reporters, running []agents.Record) bool {
	among := func(r agents.Record) bool {
		return slices.ContainsFunc(running, func(run agents.Record) bool {
			return reporters{programs: run.Programs(), group: run.Crowd}.include(r)
		})
	}
	were := len(s.behind)
	s.behind = slices.DeleteFunc(s.behind, func(b *behind) bool { return !among(b.Record) })
	changed := len(s.behind) < were
	nobody := len(s.Programs()) == 0 && s.Crowd == 0
	if who.include(s.Record) || nobody && len(who.programs) == 0 {
		return s.name(who) || changed
	}

	was := &behind{Record: s.Record}
	was.Untraced = time.Time{}
	was.Said = slices.DeleteFunc(s.before, func(held programstatus.Record) bool { return held.Left })
	s.Said.GiveWay(latest(s.Untraced, firstStart(who.programs)))
	if i := slices.IndexFunc(s.behind, func(b *behind) bool { return who.include(b.Record) }); i >= 0 {
		s.Said.Resume(s.behind[i].spoken)
		s.behind = slices.Delete(s.behind, i, i+1)
	}
	// One that has said nothing that is kept may yet be at work in the background.
	if among(was.Record) {
		s.behind = append([]*behind{was}, s.behind[:min(len(s.behind), maxBehind-1)]...)
	}
	s.name(who)
	return true
}

// firstStart is when the first of programs started, zero for none.
func firstStart(programs []backend.Process) time.Time {
	if len(programs) == 0 {
		return time.Time{}
	}
	return slices.MinFunc(programs, func(p, q backend.Process) int { return p.Started.Compare(q.Started) }).Started
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// name has who be those that report, and is false when they were already.
func (s *session) name(who reporters) bool {
	programs, crowd := who.programs, 0
	if len(programs) > agents.MaxTogether {
		programs, crowd = nil, who.group
	}
	were := s.Programs()
	if s.Crowd == crowd && len(were) == len(programs) && !slices.ContainsFunc(programs, func(p backend.Process) bool { return !holds(were, p) }) {
		return false
	}
	s.Program, s.Others, s.Crowd = backend.Process{}, nil, crowd
	for i, p := range programs {
		p.Started = p.Started.UTC()
		if i == 0 {
			s.Program = p
		} else {
			s.Others = append(s.Others, p)
		}
	}
	return true
}

// shared reports whether any process is among both of these.
func shared(some, others []backend.Process) bool {
	return slices.ContainsFunc(some, func(p backend.Process) bool { return holds(others, p) })
}

func holds(programs []backend.Process, p backend.Process) bool {
	return slices.ContainsFunc(programs, p.Same)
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
	pid int
	// voices is the program that last reported, then each behind it.
	voices []agents.Record
	heard  time.Time
}

// untraced is each session with a report to trace whose creation is known, and
// so the process to find it under.
func (k *keeper) untraced() []untraced {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []untraced
	for _, s := range k.sessions {
		if !s.last.IsZero() && s.on != nil && s.on.identified {
			voices := append([]agents.Record{s.Record}, s.recordsBehind()...)
			out = append(out, untraced{connection: s.on, pid: s.PID, voices: voices, heard: s.last})
		}
	}
	return out
}

// recordsBehind is what each program behind the last to report said.
func (s *session) recordsBehind() []agents.Record {
	var records []agents.Record
	for _, b := range s.behind {
		records = append(records, b.Record)
	}
	return records
}

// traced has who be those that may have reported as u says, running being which
// of its voices may still run. A report heard since is yet to be traced.
func (k *keeper) traced(u untraced, who reporters, running []agents.Record) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.on(u.connection)
	if s == nil {
		return
	}
	if s.by(who, running) || !s.given.IsZero() {
		k.changed = true
	}
	if s.last.Equal(u.heard) {
		s.Untraced, s.last = time.Time{}, time.Time{}
	} else {
		// When those since began isn't kept, but it was after that one.
		s.Untraced = u.heard.Add(1).UTC()
		s.await(s.saidBefore(s.Untraced))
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
		// A program that has said nothing that is kept may yet be at work.
		if r := s.Record; len(r.Said)+len(s.behind)+len(r.Programs()) > 0 {
			// It is written while the ears go on changing the session's own.
			r.Said, r.Behind = slices.Clone(r.Said), s.recordsBehind()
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
		k.changed = k.changed || gone && len(s.Said)+len(s.behind) > 0
		return gone
	})
}
