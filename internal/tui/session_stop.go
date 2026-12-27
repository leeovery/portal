package tui

import (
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

// WithStopKeeper has the list say, through k, that the sessions stopped.
func WithStopKeeper(k StopKeeper) Option {
	return func(m *Model) { m.stopKeeper = k }
}

func (m Model) readStop() Stop {
	if m.stopKeeper == nil {
		return Stop{}
	}
	return m.stopKeeper.LastStop()
}

// asleepSince reports whether s has slept since stop, or from before it: no snooze has
// put it to sleep since.
func (s Session) asleepSince(stop Stop) bool {
	return s.state() == stateAsleep && (!s.Snoozed || !s.Doing.Since.After(stop.At))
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
			return row.Session.asleepSince(m.stop)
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
