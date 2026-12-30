package tui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/sessionindex"
)

// SessionKiller ends sessions, and deletes those already killed.
type SessionKiller interface {
	// KillSession returns once s has ended and is kept under Killed, or with why it isn't, the
	// user's to read. asked is that the user was asked about what it cuts short: unasked, one
	// that has begun something since is left running, and that is why. s asleep is one the user
	// saw asleep: running since, it is left so, and that is why.
	KillSession(s Session, asked bool) error
	// DeleteKilled removes what is kept of the killed session s, for good. One brought back or
	// gone since is left, and is no failure.
	DeleteKilled(s Session) error
}

// KilledFor is how long a killed session is kept.
const KilledFor = sessionindex.KilledFor

// killedKeys are the keys for a session that are of any use on one killed.
var killedKeys = []string{openKeyGlyph, previewKeyGlyph, killKey}

func (s Session) killed() bool { return !s.Killed.IsZero() }

// notRunning is whether s is only what was saved of it: that is all there is to preview,
// and opening it makes it again.
func (s Session) notRunning() bool { return s.Asleep || s.killed() }

// takes reports whether key, one for a session, is of any use on s as it is.
func (s Session) takes(key string) bool {
	if s.killed() {
		return slices.Contains(killedKeys, key)
	}
	return key != snoozeKey || !s.Asleep
}

// byKilled puts the last killed first.
func byKilled(a, b SessionItem) int {
	return cmp.Or(b.Session.Killed.Compare(a.Session.Killed), byName(a, b))
}

// killedLeft is how long one killed at killed is kept yet, as of now.
func killedLeft(killed, now time.Time) time.Duration {
	return min(max(KilledFor-now.Sub(killed), 0), KilledFor)
}

// leftLabel is that in one unit, less than a minute counting as one, and empty once it is
// up.
func leftLabel(killed, now time.Time) string {
	left := killedLeft(killed, now)
	if left == 0 {
		return ""
	}
	unit, word := ageUnit(left)
	return fmt.Sprintf("%d%s%s", max(left/unit, 1), word[:1], leftWord)
}

// leftWord ends a leftLabel, the longest of which takes leftCells.
const (
	leftWord  = " left"
	leftCells = len("23h") + len(leftWord)
)

// nextLeft is when leftLabel, as of from, next reads otherwise, zero when it never will.
func nextLeft(killed, from time.Time) time.Time {
	left := killedLeft(killed, from)
	unit, _ := ageUnit(left)
	switch {
	case left == 0:
		return time.Time{}
	case left < 2*time.Minute:
		return killed.Add(KilledFor)
	}
	return killed.Add(KilledFor - left/unit*unit + 1)
}

// handleKillKey kills the sessions picked or the one highlighted, or deletes one already
// killed. Once it has killed any unasked it rests.
func (m Model) handleKillKey() (tea.Model, tea.Cmd) {
	next, cmd := m.killsHere()
	if len(next.acts) > len(m.acts) {
		next.restKill()
	}
	return next, cmd
}

func (m Model) killsHere() (Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.actOnPicked(killing)
	}
	si, ok := m.chosenSession()
	switch {
	case !ok:
		return m, nil
	case si.Session.killed():
		return m.askEnd(deleting, si.Session, SessionAsk{})
	}
	return m.askEnd(killing, m.asSeen(si.Session), SessionAsk{})
}
