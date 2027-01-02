package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
)

// SignpostEvery is how long a signpost waits between reads of its session: often
// enough that it says so soon after anything becomes of that, and one session's
// read, so a screen left open for days costs next to nothing.
const SignpostEvery = 2 * time.Second

// Sighting is what has become of a session as a read found it: Session as its row
// shows it, but for one that has ended, and By where another terminal took it, empty
// when that isn't known.
type Sighting struct {
	Where   Whereabouts
	By      string
	Session Session
}

// SignpostReader reads what has become of the session at names. An error is a read
// that couldn't tell.
type SignpostReader interface {
	Sight(at Signpost) (Sighting, error)
}

// signpostWatch follows a signpost's session through reader, while the screen, or the
// preview in its place, is up.
type signpostWatch struct {
	reader SignpostReader
	// every is how long it waits between reads; zero reads none.
	every time.Duration
	// gen numbers the watches, so what an earlier one found lands on nothing. stop
	// ends the one under way, nil with none, and of is what the screen showed as it
	// began.
	gen  uint64
	stop context.CancelFunc
	of   signpost
}

func (w *signpostWatch) rest() {
	if w.stop != nil {
		w.stop()
		w.stop = nil
	}
}

// WithSignpostWatch has a signpost read its session through reader every so often.
func WithSignpostWatch(reader SignpostReader, every time.Duration) Option {
	return func(m *Model) {
		m.signpostWatch.reader, m.signpostWatch.every = reader, every
	}
}

// signpostSeenMsg is that something the screen shows has changed: what became of the
// session, or only how long ago that was.
type signpostSeenMsg struct {
	gen uint64
	// seen is what a read found, nil where only the age has changed.
	seen *Sighting
	// read is when the read began, among every read the picker has made.
	read uint64
}

// after is what the screen shows once seen is taken in. Where the session went is
// known still if it is there yet and this read couldn't tell.
func (s signpost) after(seen Sighting) signpost {
	was := s
	s.Where, s.By = seen.Where, seen.By
	switch {
	case seen.Where == Ended:
		s.By = was.By
		return s
	case seen.Where == Elsewhere && was.Where == Elsewhere && seen.By == "":
		s.By = was.By
	}
	s.session = seen.Session
	return s
}

// sameOn reports whether o shows the same as s at now, and opens as it does: one not
// answering is read again first. What its row alone would show, as what its agent is
// doing, isn't on the screen.
func (s signpost) sameOn(o signpost, now time.Time) bool {
	return s.Where == o.Where && s.says(now) == o.says(now) && s.session.DisplayName() == o.session.DisplayName() &&
		s.session.NotAnswering == o.session.NotAnswering
}

// follow reads the session every so often, off the update loop, until something the
// screen shows would change, and says nothing before then: a message redraws the
// screen, which may be left up for days.
func (w signpostWatch) follow(ctx context.Context, readings *readings, shown time.Time, now func() time.Time) tea.Msg {
	for waitedOut(ctx, w.every) {
		read := readings.begin()
		seen, err := w.reader.Sight(w.of.Signpost)
		if ctx.Err() != nil {
			return nil
		}
		switch at := now(); {
		case err == nil && !w.of.after(seen).sameOn(w.of, at):
			return signpostSeenMsg{gen: w.gen, seen: &seen, read: read}
		case w.of.says(at) != w.of.says(shown):
			return signpostSeenMsg{gen: w.gen}
		}
	}
	return nil
}

// followSignpost keeps the watch of the signpost's session to what the screen shows,
// begun again once that has changed, and ends it with the screen. There is none while the
// session is being snoozed. The watch of the list rests while the screen covers it, was
// being the picker before the message this is for: nothing it would tell of shows.
func (m *Model) followSignpost(was Model) tea.Cmd {
	var list tea.Cmd
	switch {
	case m.modal == modalSignpost:
		m.stopListWatch()
	case was.modal == modalSignpost:
		list = m.watchSessions()
	}
	w := &m.signpostWatch
	switch {
	case !m.signpost.takesNews() || w.reader == nil || w.every <= 0:
		w.rest()
		return list
	case w.stop != nil && w.of == m.signpost:
		return list
	}
	w.rest()
	w.gen++
	w.of = m.signpost
	ctx, stop := context.WithCancel(context.Background())
	w.stop = stop
	watch, readings, shown, now := *w, m.readings, m.asOf, m.agesTime
	return tea.Batch(list, func() tea.Msg { return watch.follow(ctx, readings, shown, now) })
}

// outdateSignpost lets go of why the signpost's session wasn't opened once it is
// somewhere else than was, the picker before the message this is for, had it: unless it is
// only where the open that failed has left it. Why it wasn't snoozed goes once it is
// anywhere but running in the background, which is where that left it.
func (m *Model) outdateSignpost(was Model) {
	s := m.signpost
	moved := s.Where != was.signpost.Where && !s.reopenedFrom(was.signpost)
	opens := moved && m.failures.dropNotOpened(s.session.Name)
	snoozes := s.up() && s.Where != InBackground && m.failures.dropNotSnoozed(s.session.Name)
	if opens || snoozes {
		m.resyncLayout()
	}
}

// reopenedFrom reports whether s is was, killed, as an open cut short leaves it: asleep,
// and since it was killed.
func (s signpost) reopenedFrom(was signpost) bool {
	return was.Where == Killed && s.Where == Snoozed && s.session.since().Equal(was.session.Killed)
}

// landSighting takes in what a watch of the signpost's session found. The session's
// row shows it as read too, so a row the listing caught not answering (the take that
// opened the screen detaches every client of the session, the listing's probe among
// them) answers once the session does, and one found asleep or killed is brought back as
// it is opened. A read begun before the last listing changes nothing. One that corrects the
// row is a reading as a listing is, so none begun before it puts the row back. While
// it is being opened here nothing is, since one half brought back is seen running.
func (m *Model) landSighting(msg signpostSeenMsg) tea.Cmd {
	if msg.gen != m.signpostWatch.gen || !m.signpost.takesNews() {
		return nil
	}
	m.signpostWatch.rest()
	m.asOf = m.agesTime()
	if msg.seen == nil || m.opening.name != "" || outrun(m.sessionsRead, msg.read) {
		return nil
	}
	m.signpost = m.signpost.after(*msg.seen)
	if m.signpost.Where == Ended {
		return m.endSignposted()
	}
	if m.takeInRead(m.signpost.session) {
		m.sessionsRead = max(m.sessionsRead, msg.read)
		if m.stopWatch != nil {
			return m.watchSessions()
		}
	}
	return nil
}

// reconcileSignpost holds the signpost to the listing just taken in: a session it no
// longer lists, or lists asleep but by no snooze, has ended, and any other shows as
// listed. A listing doesn't say whether a terminal has a session it finds running, so
// the title of one that was snoozed or killed waits for the watch to say. The row of one
// that was killed is taken in at once all the same, so the keys act on what runs.
func (m *Model) reconcileSignpost() tea.Cmd {
	if !m.signpost.takesNews() {
		return nil
	}
	row := m.rowOf(m.signpost.session.Name)
	if row.Name == "" || row.Asleep && !row.Snoozed {
		m.signpost.Where = Ended
		return m.endSignposted()
	}
	m.signpost.takeInRow(row)
	return nil
}

func (s *signpost) takeInRow(row Session) {
	switch {
	case row.killed():
		s.Where, s.By, s.session = Killed, "", row
	case row.Asleep:
		s.Where, s.By, s.session = Snoozed, "", row
	case s.Where != Snoozed:
		s.session = row
	}
}

// endSignposted closes the preview in the screen's place once its session has ended,
// for the screen to say so.
func (m *Model) endSignposted() tea.Cmd {
	if !m.signpost.watching {
		return nil
	}
	m.closeWatch()
	return m.fetchSessionsCmd()
}
