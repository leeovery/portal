package tui

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// moveSettle is how long a key or a tap goes on meaning what it did on the list
// as it was before something other than the user changed it: it was on its way
// already.
const moveSettle = 300 * time.Millisecond

// look is what of the list bears on what a key or a tap means. The preview over
// the whole screen covers nothing: it is a list of one line, the session it shows.
type look struct {
	picture
	// highlighted is what the keys act on.
	highlighted lineID
	filter      string
	typing      bool
	// leftOn is the match the user left the highlight on, none for none, and began
	// what a filter began on.
	leftOn, began lineID
	// read is whether the list has been, and drawn, which it isn't until it's known in
	// which mode, and covered whether a prompt, help or a card is over it, prompt being
	// which.
	read, covered bool
	prompt        modalState
	// signposted is whether a signpost is up, or the watch of its session in its place,
	// and where what has become of that.
	signposted bool
	where      Whereabouts
}

// renamed is l with its lines of the group n names being that group's under its new
// name.
func (l look) renamed(n naming) look {
	l.lines = slices.Clone(l.lines)
	for i, id := range l.lines {
		l.lines[i] = id.renamed(n)
	}
	l.headings = slices.Clone(l.headings)
	for i, heading := range l.headings {
		l.headings[i].id = heading.id.renamed(n)
	}
	l.highlighted, l.cursor = l.highlighted.renamed(n), l.cursor.renamed(n)
	l.leftOn, l.began = l.leftOn.renamed(n), l.began.renamed(n)
	return l
}

func (m Model) look() look {
	l := look{highlighted: idOf(m.highlighted()), prompt: m.modal, where: m.signpost.Where}
	l.signposted = m.modal == modalSignpost || m.watchesSignposted()
	if m.activePage == PageSessions {
		l.picture, l.read = m.sessionList.picture(), m.listReady() && m.modeResolved()
		l.filter, l.typing = m.sessionList.query(), m.sessionList.SettingFilter()
		l.top, l.leftOn, l.began = m.firstListRow(), m.sessionList.leftOn(), m.sessionList.began
		l.cursor, l.form = idOf(m.sessionList.SelectedItem()), m.previewForm()
		if l.form == previewWhole {
			l.shown, l.foot = l.highlighted, m.placedPreviewKeys()
		} else {
			l.orders, l.head = m.placedOrders(), m.headerRowAt()
		}
	}
	l.width, l.height = m.termDims()
	l.edge = m.listEdge()
	l.covered = m.modal != modalNone
	return l
}

// noteChange notes what msg changed of the list as was had it.
func (m *Model) noteChange(was look, msg tea.Msg) {
	now, own := m.look(), usersOwn(msg)
	if now.highlighted != was.highlighted && movesHighlight(msg) {
		m.pressRests = nil
	}
	switch {
	case own:
		m.noteOwn(was, now, msg)
		m.noteOwnBehind(was, now)
	case was.read && !was.covered && !now.covered:
		m.replace(was, now)
	}
	if now.asksOfWork(was) || !own && now.cameUp(was) {
		m.deafen()
	}
	switch {
	case now.signpostUp(was) && m.lastDrawn != nil:
		m.cover(*m.lastDrawn, now, own)
	case now.covered && !was.covered:
		m.cover(was, now, own)
	}
	m.uncover()
}

// deafen has no key do anything for a moment, since one on its way may have been meant
// for something else than what is up.
func (m *Model) deafen() { m.unheard = m.clock().Add(moveSettle) }

// signpostUp is whether a signpost has come up since was.
func (l look) signpostUp(was look) bool {
	return l.prompt == modalSignpost && was.prompt != modalSignpost
}

// asksOfWork is whether the prompt of a snooze or a kill has come up since was, which only
// some of them ask, and later than their key by as long as Work takes.
func (l look) asksOfWork(was look) bool {
	return l.prompt != was.prompt &&
		slices.Contains([]modalState{modalSnooze, modalSnoozeSeveral, modalKillConfirm, modalKillSeveral}, l.prompt)
}

// cameUp is whether a screen whose keys mean other things came up in place of
// was: a signpost, or the list as a preview over the whole of it went. So does one
// whose session something else has become of, or the watch of it in its place, since
// Enter then does something else. The end of a snooze is none of that: its user asked for
// it, and is waiting for it. The themes card is only where it asks for a theme, since
// otherwise it comes up by its key.
func (l look) cameUp(was look) bool {
	gone := l.prompt == modalNone && was.form == previewWhole && l.form != previewWhole
	turned := l.signposted && was.signposted && l.where != was.where && was.where != Snoozing
	asks := l.prompt == modalThemes && was.prompt != modalThemes
	return gone || turned || asks || l.signpostUp(was)
}

// noteOwn notes what the user's own key or tap changed. One that gives them another list,
// as one that hides a group or folds a heading does though no line changes, or opens or
// closes the preview, forgets every picture, and one that moves what is in view leaves no
// picture's rows to be tapped. One that changes what the header names, as a pick begun
// does, has a tap there go by what it then names. Taking the filter away ends no rest, and
// begins one where the highlight isn't on the match the user left it on or, that being
// none, on what the filter began on. An arrow or a tap has seen to the rest itself, and any
// other key leaves it.
func (m *Model) noteOwn(was, now look, msg tea.Msg) {
	typed := was.filter != now.filter
	switch {
	case typed || was.form != now.form || !was.sameLines(now.picture):
		m.forgetPictures()
	case !was.same(now.picture):
		m.pictures = m.lately()
		for i := range m.pictures {
			m.pictures[i].scrolled = true
		}
	}
	if !slices.Equal(was.orders, now.orders) {
		m.pictures = m.lately()
		for i := range m.pictures {
			m.pictures[i].orders = now.orders
		}
	}
	_, tapped := msg.(tea.MouseReleaseMsg)
	takenAway := now.filter == "" && !now.typing && (typed || was.typing) && !tapped
	if takenAway && now.highlighted != cmp.Or(was.leftOn, m.sessionList.lineOf(was.began), was.began) {
		m.restKeys()
	}
}

// noteOwnBehind notes what the user's own key did to the list behind a card, as noteOwn
// does of one on the list. A group chosen or hidden there gives them another, whose
// highlight is where they left it, unless anything else had moved it before. One whose
// lines are the same, but not its rows, as where the band over them came or went, they
// moved.
func (m *Model) noteOwnBehind(was, now look) {
	if m.lastDrawn == nil || was.same(now.picture) {
		return
	}
	last := *m.lastDrawn
	if was.sameLines(now.picture) {
		last.scrolled = true
	} else {
		last.read = false
	}
	if last.highlighted == was.highlighted {
		last.highlighted = now.highlighted
	}
	m.lastDrawn = &last
}

// cover keeps the list as it was last drawn, under what has just covered it. One the
// picker opens on covers a list no one has seen, and one a watch closes to covers a
// list seen too long ago: only its highlight says anything, since what covers it
// names that. A signpost names a session that may have no line, and the list's
// cursor is then the last one seen. One killed is under the heading of those, where the
// cursor never follows it, so the keys rest as the screen closes.
func (m *Model) cover(was, now look, own bool) {
	seen, cursor := now.highlighted, now.cursor // Two things under help over a watch.
	if now.prompt == modalSignpost {
		switch line := m.sessionList.lineOf(m.rowOf(m.signpost.session.Name).line()); {
		case line != lineID{}:
			seen = line
		case !own && was.read:
			seen = was.cursor
		}
		cursor = seen
	}
	if !was.read || was.form != now.form {
		was = now
		was.read = false
	}
	was.highlighted, was.cursor = seen, cursor
	m.lastDrawn = &was
}

// uncover has the list as it was last drawn, before something covered it, replaced
// by the one there is now, once nothing covers it any more: what changed behind
// was never seen.
func (m *Model) uncover() {
	if m.lastDrawn == nil {
		return
	}
	now := m.look()
	if now.covered {
		return
	}
	last := *m.lastDrawn
	m.lastDrawn = nil
	m.replace(last, now)
}

// sawHighlighted has the list last drawn with its highlight on id, which what covers
// it names.
func (m *Model) sawHighlighted(id lineID) {
	if m.lastDrawn == nil {
		return
	}
	last := *m.lastDrawn
	last.highlighted = id
	m.lastDrawn = &last
}

// replace leaves a picture of the list as last had it, if it was seen, and rests the
// keys where the highlight isn't on the line it was on there.
func (m *Model) replace(last, now look) {
	if last.read && !last.same(now.picture) {
		replaced := last.picture
		replaced.at = m.clock()
		m.pictures = append(m.lately(), replaced)
	}
	if last.highlighted != now.highlighted {
		m.restKeys()
	}
}

// forgetPictures has what comes next aimed at the list as it is now, or, of a
// change of the user's still on its way, as it then will be.
func (m *Model) forgetPictures() { m.pictures = nil }

// restKeys has the keys that act on the highlighted line do nothing for as long
// as one may have been meant for another.
func (m *Model) restKeys() {
	m.restBegan = m.clock()
	m.resting = m.restBegan.Add(moveSettle)
}

func (m Model) keysRest() bool { return m.clock().Before(m.resting) }

// restOn has a rest there is last as long again from now, though never past twice as
// long as one lasts, so arrows held down can't keep the keys from ever acting.
func (m *Model) restOn() {
	if m.keysRest() {
		m.resting = restedOn(m.restBegan, m.clock())
	}
}

// restedOn is until when a rest that began at began lasts, an arrow pressed in it
// now.
func restedOn(began, now time.Time) time.Time {
	return now.Add(min(moveSettle, 2*moveSettle-now.Sub(began)))
}

// lately is the pictures replaced less than a moment ago, the oldest first.
func (m Model) lately() []picture {
	return replacedSince(m.clock().Add(-moveSettle), m.pictures)
}

// replacedSince is those of pictures replaced after at, the oldest first.
func replacedSince(at time.Time, pictures []picture) []picture {
	var since []picture
	for _, p := range pictures {
		if p.at.After(at) {
			since = append(since, p)
		}
	}
	return since
}

// highlighted is what the keys act on: what the cursor of the list on screen is on,
// or the signpost's session a watch is of, which may have no line; nil for none.
func (m Model) highlighted() list.Item {
	switch {
	case m.activePage != PageSessions:
		return nil
	case m.watchesSignposted():
		return SessionItem{Session: m.signpost.session}
	}
	return m.sessionList.SelectedItem()
}

// highlight puts the cursor on the line id stands for, false when it is on none:
// folded away, hidden, filtered out or gone.
func (m *Model) highlight(id lineID) bool {
	i := indexOf(id, m.sessionList.VisibleItems())
	if i >= 0 {
		m.sessionList.Select(i)
	}
	return i >= 0
}

// chosenItem is what a key acts on: what is highlighted, or nothing while the
// keys rest.
func (m Model) chosenItem() list.Item {
	if m.keysRest() {
		return nil
	}
	return m.highlighted()
}

// seen is the list as the user saw it as they reached for an arrow.
func (m Model) seen() picture {
	if lately := m.lately(); len(lately) > 0 {
		return lately[0]
	}
	return m.look().picture
}

// asSeen is s as the user saw it as they reached for a key: asleep, though it runs by now.
func (m Model) asSeen(s Session) Session {
	s.Asleep = s.Asleep || !s.killed() && slices.Contains(m.seen().asleep, s.Name)
	return s
}

// sawAsleep is whether p had s asleep, or, having no line of it, whether it is.
func (p picture) sawAsleep(s Session) bool {
	return slices.Contains(p.asleep, s.Name) || s.Asleep && !p.holds(s.line())
}

// pressSettle is how long the key of a kill or a snooze must be let go of, once it has done
// something unasked, before it does anything again.
const pressSettle = 600 * time.Millisecond

// restPress has key, a kill's or a snooze's, do nothing until it has been quiet for a while:
// held down, k would go on to sessions the user never chose, and z undo what it had just
// done. It is counted from when each press is taken up, not from when it was made, which
// nothing tells.
func (m *Model) restPress(key string) {
	rests := map[string]time.Time{}
	maps.Copy(rests, m.pressRests)
	rests[key] = m.clock().Add(pressSettle)
	m.pressRests = rests
}

// restActed is restPress for key where it has begun anything since was, nothing asked.
func (m *Model) restActed(key string, was Model) {
	if len(m.acts) > len(was.acts) {
		m.restPress(key)
	}
}

// pressAtRest reports whether msg is a key that rests so, pressed on the list or on the
// preview over the whole screen: too soon after the last, so it does nothing.
func (m Model) pressAtRest(msg tea.KeyPressMsg) bool {
	onList := m.activePage == PageSessions && m.modal == modalNone && !m.sessionList.SettingFilter()
	return onList && msg.Mod == 0 && m.clock().Before(m.pressRests[msg.Text])
}

// movesHighlight is whether msg is an arrow, or a tap: the user choosing a line. A wheel's
// step comes as an arrow.
func movesHighlight(msg tea.Msg) bool {
	_, tapped := msg.(tea.MouseReleaseMsg)
	_, stepped := moveOf(keyAsPressed(msg))
	return tapped || stepped
}

// rowsSeen is each picture whose rows the user may still be reaching for, the
// oldest first: none from before they moved what is in view themselves.
func (m Model) rowsSeen() []picture {
	return slices.DeleteFunc(m.lately(), func(p picture) bool { return p.scrolled })
}

// tapped is what a tap at x, y is meant for, and the picture it was seen in. Once the
// screen has changed size, only a place that shows the same still can be told.
func (m Model) tapped(x, y int) (place, picture) {
	now, seen := m.look().picture, m.rowsSeen()
	if len(seen) == 0 {
		return now.on(x, y), now
	}
	resized := slices.ContainsFunc(seen, func(p picture) bool { return p.width != now.width || p.height != now.height })
	moved := slices.ContainsFunc(seen, func(p picture) bool { return p.on(x, y) != now.on(x, y) })
	if resized && moved {
		return place{}, now
	}
	return seen[0].on(x, y), seen[0]
}

// step moves the highlight to where by goes on the list as the user saw it. Where
// that is on no line now, and for a page, it goes by the list as it is now, and
// unless both agree the keys rest, being on their way to something else. It ends no
// rest, since it steps from a line the user may never have chosen.
func (m *Model) step(by move) {
	m.stepBy(by, func(p picture, from lineID) lineID { return p.after(from, by) })
}

// stepOff is step, onward, off the session highlighted, past every other being killed,
// whatever asked for that, and back up, where back is, with none left below.
func (m *Model) stepOff(back bool) {
	var going []string
	for _, a := range m.acts {
		if a.fate == dies {
			going = append(going, a.session.Name)
		}
	}
	m.stepBy(onward, func(p picture, from lineID) lineID { return p.past(from, going, back) })
}

// stepBy is step to where next has it on a list.
func (m *Model) stepBy(by move, next func(p picture, from lineID) lineID) {
	m.uncover()
	m.restOn()
	seen, now := m.seen(), m.look()
	from, sawFrom := now.highlighted, now.highlighted
	if !now.holds(from) {
		// A signpost's session whose group is hidden is watched from no line.
		from = now.cursor
		if !seen.holds(sawFrom) {
			sawFrom = seen.cursor
		}
	}
	to, meant := next(now.picture, from), next(seen, sawFrom)
	nowhere := meant == sawFrom && by != onward
	switch {
	case meant == to:
	case by.paged(), nowhere, !now.holds(meant):
		if !m.keysRest() {
			m.restKeys()
		}
	default:
		to = meant
	}
	if by.paged() {
		m.sessionList.page(to, by)
		return
	}
	if m.highlight(to) && to.kind.session() {
		m.signpost.steppedOff = to.key != m.signpost.session.Name
	}
}
