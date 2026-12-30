package tui

import (
	"fmt"
	"io"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// sessionAct is something the user asked of one session: a kill, a snooze or a
// rename. It begins as it is asked for, whatever else is under way, but once what was
// asked of the same session before it is over.
type sessionAct struct {
	underWay
	session Session
	fate    fate
	do      func() error
	// said is what is said of it once it is done, if anything, and with what was asked
	// of others by the same key, whose own word is one for them all.
	said notice
	with *actedTogether
	// toldLate is that Portal says it too as it goes, where the picker closed before it was
	// done.
	toldLate bool
	// keeps is that the highlight stays on its session, which the user was in as they
	// asked, for Enter to go back in.
	keeps bool
}

// actOf is do, an act on s, told of as doing and done.
func actOf(s Session, doing, done string, fate fate, do func() error) *sessionAct {
	return &sessionAct{underWay: underWay{act: act{what: s.DisplayName(), doing: doing, done: done, of: s.Name}}, session: s, fate: fate, do: do}
}

// fate is what an act makes of its session.
type fate int

const (
	stays fate = iota
	sleeps
	dies
)

// sessionActedMsg is the end of an act, and the listing taken after it.
type sessionActedMsg struct {
	act     *sessionAct
	listing SessionsMsg
}

// actOn has a happen, off the update loop, and reads the rows again once it is over,
// whatever its outcome: a kill that failed may still have ended the session, or found it
// gone. A highlight on a session that is to end moves on to the next at once, unless a
// keeps it. One that left it already, as it went from behind a prompt, stays where it is.
// An open of the session under way is dropped, or it would wake one just snoozed. What is
// asked in a pick is of those picked, so the pick is over.
func (m Model) actOn(a *sessionAct) (Model, tea.Cmd) {
	m = m.begins(a)
	if a.fate != stays && !a.keeps && m.highlightsOneOf([]lineID{a.session.line()}) {
		m.stepOff(false)
	}
	return m, m.awaitAct(a)
}

// actsAtOnce is how many of the acts one key asks for are under way at a time. Each
// takes locks the others need, commit.lock among them, and waits only so long for one,
// so that all at once some would fail for want of it.
const actsAtOnce = 4

// actedTogether is what one key asks of several sessions, and said what is said once it
// is over, of as many as it was done to, nil for nothing.
type actedTogether struct {
	acts []*sessionAct
	said func(done int) notice
}

// actOnAll is actOn for each of all, which begin in turn, a few at a time. A highlight on
// one of them moves on, or back with none below. all are of one fate, a session's end.
func (m Model) actOnAll(all actedTogether) (Model, tea.Cmd) {
	lines, landings := make([]lineID, len(all.acts)), make([]tea.Cmd, len(all.acts))
	turns := make(chan *sessionAct, len(all.acts)) // All there will be, so nothing waits to send.
	for i, a := range all.acts {
		a.with, a.turn = &all, make(chan struct{})
		m = m.begins(a)
		lines[i], landings[i] = a.session.line(), m.awaitAct(a)
		turns <- a
	}
	close(turns)
	for range min(actsAtOnce, len(all.acts)) {
		go func() {
			for a := range turns {
				close(a.turn)
				<-a.ended
			}
		}()
	}
	if m.highlightsOneOf(lines) {
		m.stepOff(true)
	}
	return m, tea.Batch(landings...)
}

// begins is m with a under way.
func (m Model) begins(a *sessionAct) Model {
	a.begin(lastOn(m.acts, a.session.Name), a.do)
	m.acts = append(slices.Clone(m.acts), a)
	if m.opening.name == a.session.Name {
		m.dropOpen()
	}
	return m.exitMultiSelect()
}

func (m Model) highlightsOneOf(lines []lineID) bool {
	return slices.Contains(lines, idOf(m.highlighted()))
}

// saysOver is what is said as a ends, under being what still is under way: its own word,
// or as the last of several ends, theirs.
func (a *sessionAct) saysOver(under []*sessionAct) notice {
	if a.with != nil && slices.ContainsFunc(under, func(b *sessionAct) bool { return b.with == a.with }) {
		return notice{}
	}
	return a.saysDone()
}

// saysDone is what is said of a, if it was done, and as one of several, of as many of them
// as were.
func (a *sessionAct) saysDone() notice {
	if a.with != nil {
		return a.with.saysDone()
	}
	if !a.isDone() {
		return notice{}
	}
	return a.said
}

func (t *actedTogether) saysDone() notice {
	done := 0
	for _, a := range t.acts {
		if a.isDone() {
			done++
		}
	}
	if done == 0 || t.said == nil {
		return notice{}
	}
	return t.said(done)
}

// lastOn is the last of acts asked of the session name, nil for none.
func lastOn(acts []*sessionAct, name string) *underWay {
	for _, a := range slices.Backward(acts) {
		if a.session.Name == name {
			return &a.underWay
		}
	}
	return nil
}

func (m Model) awaitAct(a *sessionAct) tea.Cmd {
	return func() tea.Msg {
		<-a.ended
		return sessionActedMsg{act: a, listing: m.readListing()}
	}
}

func (m Model) landSessionActed(msg sessionActedMsg) (Model, tea.Cmd) {
	m.acts = slices.DeleteFunc(slices.Clone(m.acts), func(a *sessionAct) bool { return a == msg.act })
	if m.flashText == msg.act.going().text {
		m.clearFlash() // No longer so, and over why it failed.
	}
	if msg.act.err != nil {
		m.failures.add(msg.act.err)
	}
	m, cmd := m.applySessionsMsg(msg.listing)
	if said := msg.act.saysOver(m.acts); said != (notice{}) && msg.listing.Err == nil && !msg.act.undeleted(msg.listing.Sessions) {
		cmd = tea.Batch(cmd, m.setDoneFlash(said))
	}
	return m, cmd
}

// undeleted is whether a was to delete a killed session that sessions, read since, still
// has: brought back first, it was left.
func (a *sessionAct) undeleted(sessions []Session) bool {
	return a.session.killed() && slices.ContainsFunc(sessions, func(s Session) bool { return s.Name == a.session.Name })
}

// uselessOnce are the fates that leave each key no use on a session: one gone to sleep
// can still be renamed or killed.
var uselessOnce = map[string][]fate{
	openKeyGlyph: {sleeps, dies},
	snoozeKey:    {sleeps, dies},
	renameKey:    {dies},
	killKey:      {dies},
}

// ending is the last thing asked of the session name that leaves key no use on it, nil
// for none. The key says so and does nothing else, and no footer names it there.
func (m Model) ending(name, key string) *sessionAct {
	for _, a := range slices.Backward(m.acts) {
		if a.session.Name == name && slices.Contains(uselessOnce[key], a.fate) {
			return a
		}
	}
	return nil
}

// going is what is said of a's session while it is on its way out.
func (a *sessionAct) going() notice { return noticeOf("", a.what, " is being "+a.done+".") }

func (m Model) sayEnding(a *sessionAct) (Model, tea.Cmd) {
	cmd := m.setDoneFlash(a.going())
	return m, cmd
}

// Unfinished is what a picker that closed on a pick was still doing to sessions. It
// goes on beside the attach of it, and in the picker after, whose own it then is
// (WithUnfinished). The zero value is nothing.
type Unfinished struct {
	acts []*sessionAct
	// left is how much of the picker's wait for what it left is to come.
	left time.Duration
}

// SeeThrough is Model.SeeThrough for what u holds, over what was left of its wait,
// for Portal to call as it goes.
func (u Unfinished) SeeThrough(w io.Writer) []error {
	failed := seeThrough(w, u.left, underWayOf(u.acts))
	tellLate(w, u.acts)
	return failed
}

// tellLate says on w what is said of each of acts that is done, no picker being up to: of
// several asked for together, once, for as many as were done before Portal stopped waiting.
func tellLate(w io.Writer, acts []*sessionAct) {
	told := map[*actedTogether]bool{}
	for _, a := range acts {
		if !a.toldLate || told[a.with] {
			continue
		}
		told[a.with] = a.with != nil
		if said := a.saysDone(); said != (notice{}) {
			_, _ = fmt.Fprintln(w, said.text)
		}
	}
}

func underWayOf(acts []*sessionAct) []*underWay {
	begun := make([]*underWay, len(acts))
	for i, a := range acts {
		begun[i] = &a.underWay
	}
	return begun
}
