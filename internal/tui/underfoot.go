package tui

import (
	"maps"
	"time"
)

// moveSettle is how long a line of the list that something other than the user
// has just moved is acted on by nothing: a key or a tap that soon was meant for
// what stood there before.
const moveSettle = 300 * time.Millisecond

// underfoot is what the list has moved under the user, as they last looked:
// when each row of the screen, and the cursor, came to be on another line of
// the list by no act of theirs.
type underfoot struct {
	rows      map[int]time.Time
	underHand time.Time
}

// cursor reports whether the cursor's line has just changed as of now.
func (u underfoot) cursor(now time.Time) bool { return justMoved(u.underHand, now) }

// row reports whether the line on screen row y has just changed as of now.
func (u underfoot) row(y int, now time.Time) bool { return justMoved(u.rows[y], now) }

func justMoved(at, now time.Time) bool { return !at.IsZero() && now.Sub(at) < moveSettle }

// sight is what of the list is on screen: what each row of the terminal shows,
// and what the cursor is on.
type sight struct {
	rows   map[int]lineID
	cursor lineID
}

func (s sight) same(o sight) bool { return s.cursor == o.cursor && maps.Equal(s.rows, o.rows) }

// sessionsDrawn is what the sessions page has on screen: nothing until the
// picker has settled on its opening page, or while another page, a modal or the
// filter's box has the user's eye.
func (m Model) sessionsDrawn() sight {
	if !m.defaultPageEvaluated || m.activePage != PageSessions || m.modal != modalNone || m.sessionList.SettingFilter() {
		return sight{}
	}
	d := sight{rows: map[int]lineID{}, cursor: idOf(m.sessionList.SelectedItem())}
	lines := m.sessionList.lines()
	v := m.sessionList.view(lines)
	for i := v.from; i < v.to; i++ {
		if lines[i].item >= 0 {
			d.rows[m.firstListRow()+i-v.from] = lines[i].id
		}
	}
	return d
}

// noteMoves notes what a message of anyone's but the user's has moved, was
// being what was on screen before it.
func (m *Model) noteMoves(was sight) {
	now := m.clock()
	is := m.sessionsDrawn()
	next := underfoot{rows: map[int]time.Time{}, underHand: m.underfoot.underHand}
	for y, id := range is.rows {
		if before, shown := was.rows[y]; shown && before != id {
			next.rows[y] = now
		} else if at, moved := m.underfoot.rows[y]; moved {
			next.rows[y] = at
		}
	}
	if was.cursor != (lineID{}) && was.cursor != is.cursor {
		next.underHand = now
	}
	m.underfoot = next
}
