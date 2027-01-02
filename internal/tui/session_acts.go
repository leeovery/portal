package tui

import (
	"io"
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
)

// sessionAct is something the user asked of one session: a kill, a snooze, a wake or
// a rename. It begins as it is asked for, whatever else is under way, but once what was
// asked of the same session before it is over.
type sessionAct struct {
	underWay
	session Session
	fate    fate
	do      func() error
	// left is what an open the user left was bringing back, nil but for a wake of that,
	// and settled is set by whichever comes first, something standing in for them there
	// or they opening the session again, and the other then doesn't happen.
	left    *bringing
	settled atomic.Bool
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
	wakes
	dies
)

// sessionActedMsg is the end of an act, and the listing taken after it.
type sessionActedMsg struct {
	act     *sessionAct
	listing SessionsMsg
}

// actOn has a happen, off the update loop, and reads the rows again once it is over,
// whatever its outcome: a kill that failed may still have ended the session, or found it
// gone. A highlight on a session being killed moves on to the next at once. One that left
// it already, as it went from behind a prompt, stays where it is, as does one on a session
// that is on the list still. An open of the session under way is dropped, or it would wake
// one just snoozed. What is asked in a pick is of those picked, so the pick is over.
func (m Model) actOn(a *sessionAct) (Model, tea.Cmd) {
	m = m.begins(a)
	if a.fate == dies && m.highlightsOneOf([]lineID{a.session.line()}) {
		m.stepOff(false)
	}
	return m, m.awaitAct(a)
}

// actsAtOnce is how many of the acts one key asks for are under way at a time. Each
// takes locks the others need, commit.lock among them, and waits only so long for one,
// so that all at once some would fail for want of it.
const actsAtOnce = 4

// actOnAll is actOn for each of acts, which begin in turn, a few at a time. A highlight on
// one of them being killed moves on, or back with none below.
func (m Model) actOnAll(acts []*sessionAct) (Model, tea.Cmd) {
	var killed []lineID
	landings := make([]tea.Cmd, len(acts))
	turns := make(chan *sessionAct, len(acts)) // All there will be, so nothing waits to send.
	for i, a := range acts {
		a.turn = make(chan struct{})
		m = m.begins(a)
		landings[i] = m.awaitAct(a)
		if a.fate == dies {
			killed = append(killed, a.session.line())
		}
		turns <- a
	}
	close(turns)
	for range min(actsAtOnce, len(acts)) {
		go func() {
			for a := range turns {
				close(a.turn)
				<-a.ended
			}
		}()
	}
	if m.highlightsOneOf(killed) {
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
	over := m.signpost.takeInEnd(msg.act)
	m, cmd := m.applySessionsMsg(msg.listing)
	// This listing may have failed, or a newer one landed before it. Rows from before the
	// snooze was over may have it marked asleep though it failed.
	current := m.sessionsRead >= msg.listing.read
	if over && (current || msg.act.err == nil) {
		cmd = tea.Batch(cmd, m.reconcileSignpost())
	}
	return m, cmd
}

// uselessOnce are the fates that leave each key no use on a session: one going to sleep
// can still be renamed or killed, and one waking be opened or renamed.
var uselessOnce = map[string][]fate{
	openKeyGlyph: {sleeps, dies},
	snoozeKey:    {sleeps, wakes, dies},
	renameKey:    {dies},
	killKey:      {wakes, dies},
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

// going is what is said of a's session until a is over.
func (a *sessionAct) going() notice { return noticeOf("", a.what, " is being "+a.done+".") }

func (m Model) sayEnding(a *sessionAct) (Model, tea.Cmd) {
	cmd := m.setInfoFlash(a.going())
	return m, cmd
}

// Unfinished is what a picker that closed on a pick was still doing to sessions. It
// goes on beside the attach of it, and in the picker after, whose own it then is
// (WithUnfinished). The zero value is no picker's.
type Unfinished struct {
	acts []*sessionAct
	// left is how much of the picker's wait for what it left is to come.
	left time.Duration
}

// Left is how long Portal waits yet, in all, for what a picker that closed began.
func (u Unfinished) Left() time.Duration { return u.left }

// SeeThrough is Model.SeeThrough for what u holds, over what was left of its wait,
// for Portal to call as it goes.
func (u Unfinished) SeeThrough(w io.Writer) []error {
	return seeThrough(w, u.left, underWayOf(u.acts))
}

func underWayOf(acts []*sessionAct) []*underWay {
	begun := make([]*underWay, len(acts))
	for i, a := range acts {
		begun[i] = &a.underWay
	}
	return begun
}
