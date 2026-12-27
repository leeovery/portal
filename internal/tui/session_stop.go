package tui

import (
	"cmp"
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// Stop is the last time the sessions stopped with no one asking them to: a
// restart of the machine, a logout or a crash. The zero Stop is none.
type Stop struct {
	// At is when, zero when nothing tells.
	At        time.Time
	Restarted bool
	// Untold is that the user hasn't opened a session since, nor said they know
	// of it.
	Untold bool
}

// StopKeeper reads the sessions' last stop, and keeps that the user knows of
// it. TellStop begins that as it is called and returns at once, so a picker that
// closes on it loses nothing: its caller finishes what is begun.
type StopKeeper interface {
	LastStop() Stop
	TellStop()
}

// Slept is when an asleep session went to sleep, by the sessions' last stop.
type Slept int

const (
	// SleptSince is one that has gone to sleep since that stop, or that there was
	// none.
	SleptSince Slept = iota
	// SleptAtStop is one that ran until the stop ended it.
	SleptAtStop
	// SleptBefore is one asleep already.
	SleptBefore
)

// WithStopKeeper has the list say, through k, what ran until the sessions last
// stopped. Without it, a session that sleeps is asleep and no more.
func WithStopKeeper(k StopKeeper) Option {
	return func(m *Model) { m.stopKeeper = k }
}

// section is what one heading stands over when the list goes by state: the
// sessions in a state, or, of those asleep once some that a stop ended have yet
// to be opened, the ones that went to sleep together.
type section struct {
	state sessionState
	slept Slept
}

// key is what its fold is remembered by, the same whatever ended the sessions.
func (s section) key() string {
	switch s.slept {
	case SleptAtStop:
		return "stopped"
	case SleptBefore:
		return "asleep before"
	}
	return s.state.look().word
}

func (s Session) stopped() bool { return s.Asleep && !s.NotAnswering && s.Slept == SleptAtStop }

func anyStopped(rows []SessionItem) bool {
	return slices.ContainsFunc(rows, func(row SessionItem) bool { return row.Session.stopped() })
}

// sectionOf is the section s is in. since is whether any session a stop ended is
// listed still: with none left, one asleep is asleep, however long it has been.
func sectionOf(s Session, since bool) section {
	at := section{state: s.state()}
	if since && at.state == stateAsleep {
		at.slept = s.Slept
	}
	return at
}

// bySection puts the sessions a stop ended first, in the order of what they were
// doing, then the rest as byState has them, those asleep before the stop after
// those that have gone to sleep since.
func bySection(a, b SessionItem) int {
	switch as, bs := a.Session.stopped(), b.Session.stopped(); {
	case as && bs:
		return cmp.Or(cmp.Compare(a.Session.wasDoing(), b.Session.wasDoing()), byRecency(a, b))
	case as:
		return -1
	case bs:
		return 1
	}
	return cmp.Or(cmp.Compare(a.Session.state(), b.Session.state()), cmp.Compare(a.Session.Slept, b.Session.Slept), byRecency(a, b))
}

// wasDoing is the state a session a stop ended was in until then, or only asleep
// where nothing tells.
func (s Session) wasDoing() sessionState {
	if s.Doing.Untold {
		return stateAsleep
	}
	return markStates[s.Doing.Mark]
}

func (s sessionState) was() string {
	if s == stateShell {
		return "was a shell"
	}
	return "was " + s.look().word
}

const (
	ranBeforeRestart = "RUNNING BEFORE THE RESTART"
	ranBeforeStop    = "RUNNING BEFORE THEY STOPPED"
	asleepBefore     = "ASLEEP BEFORE THAT"
)

// heading is what the section's heading says, stop being the sessions' last.
func (s section) heading(stop Stop) inkedText {
	look := s.state.look()
	switch {
	case s.slept == SleptAtStop && stop.Restarted:
		return inkedText{plain(textTertiary), ranBeforeRestart}
	case s.slept == SleptAtStop:
		return inkedText{plain(textTertiary), ranBeforeStop}
	case s.slept == SleptBefore:
		return inkedText{look.headingInk, asleepBefore}
	}
	return inkedText{look.headingInk, look.heading}
}

func (m Model) readStop() Stop {
	if m.stopKeeper == nil {
		return Stop{}
	}
	return m.stopKeeper.LastStop()
}

// takeInStop takes in the last stop as it was read. One the user has answered
// here stays answered, though it was read before that was kept.
func (m *Model) takeInStop(read Stop) {
	if m.stopAnswered && read.At.Equal(m.stop.At) && read.Restarted == m.stop.Restarted {
		return
	}
	m.stop, m.stopAnswered = read, false
}

// tellsOfStop reports whether the list has the stop to tell of, and room to: until
// it is answered, while a session it found running or asleep still sleeps. A
// pick, or finding, has its own use for the band's place and for Esc.
func (m Model) tellsOfStop() bool {
	return m.stop.Untold && m.activePage == PageSessions && !m.multiSelectMode &&
		m.sessionList.FilterState() == list.Unfiltered &&
		slices.ContainsFunc(m.sessionList.all, func(row SessionItem) bool {
			return row.Session.state() == stateAsleep && row.Session.Slept != SleptSince
		}) &&
		m.stopBandRows() > 0
}

// stopBandRows is how many rows of text the stop's band may take.
func (m Model) stopBandRows() int { return m.stayingBandRows() - blankUnderBand }

func (m Model) stopNotice() notice {
	what, left := "Your sessions stopped", "Everything"
	if m.stop.Restarted {
		what = "This Mac restarted"
	}
	if slices.ContainsFunc(m.sessionList.all, func(row SessionItem) bool { return !row.Session.Asleep }) {
		left = "Everything else"
	}
	return notice{text: what + whenWas(m.stop.At, m.asOf) + ". " + left + " is asleep until you open it."}
}

// whenWas is when at was as somebody at now, on their own clock, would say it,
// after a space; empty for a time nothing tells.
func whenWas(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	at = at.In(now.Location())
	days := daysBetween(at, now)
	clock := " at " + at.Format("15:04")
	switch {
	case days <= 0:
		return clock
	case days == 1:
		return " yesterday" + clock
	case days < 7:
		return " on " + at.Format("Monday") + clock
	case at.Year() == now.Year():
		return " on " + at.Format("2 January") + clock
	}
	return " on " + at.Format("2 January 2006") + clock
}

// daysBetween is how many midnights lie between at and now, on now's calendar.
func daysBetween(at, now time.Time) int {
	date := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return int(date(now).Sub(date(at)) / day)
}

// answersStop reports whether pressed answers what the band tells of the stop,
// which no other notice stands over.
func (m Model) answersStop(pressed tea.KeyPressMsg) bool {
	_, _, covered := m.flashSlotClaim()
	return keyIsCode(pressed, tea.KeyEscape) && !covered && m.tellsOfStop()
}

// answerStop takes the band down for good. Keeping that is best-effort: one that
// can't be kept is told again by the next picker.
func (m Model) answerStop() Model {
	m.stop.Untold, m.stopAnswered = false, true
	m.forgetPictures()
	if m.stopKeeper != nil {
		m.stopKeeper.TellStop()
	}
	return m
}
