package tui

import (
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
	// said is what is said of it once it is done, if anything.
	said notice
	// keeps is that the highlight stays on its session, which the user was in as they
	// asked, for Enter to go back in.
	keeps bool
}

// actOf is an act on s, told of as doing and done.
func actOf(s Session, doing, done string, fate fate) *sessionAct {
	return &sessionAct{underWay: underWay{act: act{what: s.DisplayName(), doing: doing, done: done, of: s.Name}}, session: s, fate: fate}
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

// actOn has do make a happen, off the update loop, and reads the rows again once it
// is over, whatever its outcome: a kill that failed may still have ended the session,
// or found it gone. A highlight on a session that is to end moves on to the next at
// once, unless a keeps it. One that left it already, as it went from behind a prompt,
// stays where it is. An open of the session under way is dropped, or it would wake one just snoozed.
func (m Model) actOn(a *sessionAct, do func() error) (Model, tea.Cmd) {
	a.begin(lastOn(m.acts, a.session.Name), do)
	m.acts = append(slices.Clone(m.acts), a)
	if m.opening.name == a.session.Name {
		m.dropOpen()
	}
	if a.fate != stays && !a.keeps && idOf(m.highlighted()) == (lineID{lineSession, a.session.Name}) {
		m.step(onward)
	}
	return m, m.awaitAct(a)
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
	if msg.act.said != (notice{}) && msg.act.err == nil && msg.listing.Err == nil {
		cmd = tea.Batch(cmd, m.setDoneFlash(msg.act.said))
	}
	return m, cmd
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
	return seeThrough(w, u.left, underWayOf(u.acts))
}

func underWayOf(acts []*sessionAct) []*underWay {
	begun := make([]*underWay, len(acts))
	for i, a := range acts {
		begun[i] = &a.underWay
	}
	return begun
}
