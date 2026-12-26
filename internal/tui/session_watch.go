package tui

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
)

// WatchSessionsEvery is how long an open list waits between its looks at what
// it shows.
const WatchSessionsEvery = time.Second

// Stamp is what the files behind the list stand at. Two that are the same say
// nothing there has changed; two that differ say only that something may have.
type Stamp struct {
	Sessions, Projects string
}

// How long the sessions go before they are listed again though no file says
// anything has changed, which none does when a session stops answering, or its
// daemon is killed outright. One that isn't answering is asked again sooner.
const (
	relistEvery      = 30 * time.Second
	relistUnanswered = 5 * time.Second
)

// SessionWatcher tells an open list what may have changed under it, at so
// little cost that it can be asked every second. It asks no session anything.
type SessionWatcher interface {
	Stamp() Stamp
	// Doing is sessions as they were given, each with what its agent is doing
	// now.
	Doing(sessions []Session) []Session
}

// WithSessionWatcher keeps the open list as its sessions are, looking through w
// every so often. Without it, the list shows what its last listing found.
func WithSessionWatcher(w SessionWatcher, every time.Duration) Option {
	return func(m *Model) {
		m.watcher, m.watchEvery = w, every
	}
}

// readings numbers the picker's reads in the order they begin, so one that
// lands late is told from the newer one it would undo. It is shared by every
// copy of the model, and by the commands that read.
type readings struct {
	last atomic.Uint64
	// listed is when the sessions were last listed, in Unix nanoseconds.
	listed atomic.Int64
}

func (r *readings) begin() uint64 {
	if r == nil {
		return 0
	}
	return r.last.Add(1)
}

// outrun reports whether one begun after read has landed already, and notes
// read as the last to land where none has. A read with no number is taken as it
// comes.
func (*readings) outrun(landed *uint64, read uint64) bool {
	if read != 0 && read < *landed {
		return true
	}
	*landed = max(*landed, read)
	return false
}

func (r *readings) noteListing(at time.Time) {
	if r != nil {
		r.listed.Store(at.UnixNano())
	}
}

func (r *readings) sinceListing(now time.Time) time.Duration {
	if r == nil {
		return 0
	}
	return time.Duration(now.UnixNano() - r.listed.Load())
}

func (m Model) stamp() Stamp {
	if m.watcher == nil {
		return Stamp{}
	}
	return m.watcher.Stamp()
}

// watchedMsg is what a watch saw change. A nil found is an age, or the day the
// stop's band tells, which the clock alone changes. listed is what the sessions' files stood at as they were
// last found to be as the list has them.
type watchedMsg struct {
	gen    uint64
	found  tea.Msg
	listed string
}

// sessionWatch is one watch of the list, begun as a listing lands. It ends with
// the first change it sees, whose landing begins the next.
type sessionWatch struct {
	model    Model
	sessions []Session
	stamp    Stamp
	stop     Stop
	// reads is when the first of the times drawn reads otherwise.
	reads time.Time
}

// watchSessions begins a watch of the sessions as last listed, in place of the
// one before it. There is none until the picker has its sessions: those behind
// a loading page are still being brought back.
func (m *Model) watchSessions() tea.Cmd {
	m.stopListWatch()
	if m.watcher == nil || m.watchEvery <= 0 || !m.sessionsLoaded {
		return nil
	}
	m.watchGen++
	ctx, stop := context.WithCancel(context.Background())
	m.stopWatch = stop
	watch := m.sessionWatch()
	return func() tea.Msg { return watch.wait(ctx) }
}

// sessionWatch is a watch of the sessions as last listed, nothing seen yet.
func (m Model) sessionWatch() sessionWatch {
	return sessionWatch{
		model: m, sessions: m.sessions, stop: m.stop, reads: m.nextReading(),
		stamp: Stamp{Sessions: m.sessionsStamp, Projects: m.projectsStamp},
	}
}

// nextReading is when the first of the times drawn next reads otherwise, zero
// where none will: the sessions' ages, and, with a stop to tell of, the day it
// was, by the calendar.
func (m Model) nextReading() time.Time {
	next := nextAge(m.sessions, m.asOf)
	if !m.stop.Untold || m.stop.At.IsZero() {
		return next
	}
	year, month, day := m.asOf.Date()
	if midnight := time.Date(year, month, day+1, 0, 0, 0, 0, m.asOf.Location()); next.IsZero() || midnight.Before(next) {
		return midnight
	}
	return next
}

// StopWatching ends the watch of the list, and of the session previewed, where
// any is under way. The picker's caller calls it once the picker has ended, since
// nothing within one sees that, and Portal may run on for days under an attach.
func (m *Model) StopWatching() {
	m.stopListWatch()
	m.preview.rest()
}

func (m *Model) stopListWatch() {
	if m.stopWatch != nil {
		m.stopWatch()
		m.stopWatch = nil
	}
}

// wait looks every so often until something shown would change, and says
// nothing until then: a message redraws the screen, and a list that nothing
// happens to must cost next to nothing.
func (w sessionWatch) wait(ctx context.Context) tea.Msg {
	ticker := time.NewTicker(w.model.watchEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if found, changed := w.look(); changed {
				return watchedMsg{gen: w.model.watchGen, found: found, listed: w.stamp.Sessions}
			}
		}
	}
}

// look is what has changed since the watch began, the sessions first: whether
// there are others, what their agents are doing, their projects, then the times
// drawn.
func (w *sessionWatch) look() (found tea.Msg, changed bool) {
	stamp := w.model.watcher.Stamp()
	if stamp.Sessions != w.stamp.Sessions || w.listingDue() {
		listing := w.model.readListing()
		if listing.Err == nil {
			w.stamp.Sessions = listing.stamp.Sessions
			if listing.Stop != w.stop || !slices.EqualFunc(listing.Sessions, w.sessions, Session.same) {
				return listing, true
			}
		}
	}
	if doing := w.model.watcher.Doing(w.sessions); !slices.EqualFunc(doing, w.sessions, Session.same) {
		// Which sessions there are is still the last listing's word, so any listing
		// begun since then outruns this, a kill's under way among them.
		return SessionsMsg{Sessions: doing, read: w.model.sessionsRead, stamp: w.stamp, Stop: w.stop}, true
	}
	if stamp.Projects != w.stamp.Projects && w.model.projectStore != nil {
		return w.model.readProjects(nil), true
	}
	return nil, !w.reads.IsZero() && !w.model.agesTime().Before(w.reads)
}

// listingDue reports whether the sessions have gone too long unlisted.
func (w sessionWatch) listingDue() bool {
	every := relistEvery
	if slices.ContainsFunc(w.sessions, func(s Session) bool { return s.NotAnswering }) {
		every = relistUnanswered
	}
	return w.model.readings.sinceListing(w.model.clock()) >= every
}

// landWatched takes in what a watch saw, unless a listing has landed since that
// watch began: that one began the next. Whatever this one saw, another goes on
// from it.
func (m Model) landWatched(msg watchedMsg) (Model, tea.Cmd) {
	if msg.gen != m.watchGen {
		return m, nil
	}
	m.sessionsStamp = msg.listed
	if msg.found == nil {
		m.asOf = m.agesTime()
		return m, m.watchSessions()
	}
	m, cmd := m.update(msg.found)
	if m.watchGen == msg.gen {
		cmd = tea.Batch(cmd, m.watchSessions())
	}
	return m, cmd
}
