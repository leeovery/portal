package tui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// heldActs does to sessions what the picker asks, each taking until the walk has it end.
type heldActs struct{ begun chan heldAct }

type heldAct struct {
	what string
	end  chan error
}

func (h heldActs) do(what string) error {
	act := heldAct{what, make(chan error)}
	h.begun <- act
	return <-act.end
}

func (h heldActs) KillSession(name string) error { return h.do("kill " + name) }
func (h heldActs) SetLabel(name, _ string) error { return h.do("rename " + name) }

type heldSnoozer struct {
	*snoozerStub
	acts heldActs
}

func (z heldSnoozer) Snooze(s Session, _ bool) error { return z.acts.do("snooze " + s.Name) }

const leftWithActs = "left for a session with sessions acted on"

// walkAct is what the walk has asked of a session, its end still to come.
type walkAct struct {
	what, name string
	// going is what is said of the session meanwhile, empty where it is to stay.
	going string
	act   *sessionAct
}

// began notes that the key just pressed has had verb begun on the session name, shown as
// shown, before being how many things were under way.
func (w *walk) began(before int, verb, name, shown string) {
	w.Helper()
	if len(w.acts) != before+1 || w.acts[before].session.Name != name {
		w.failf("%d things are under way for sessions, want %d, the last to %s %s", len(w.acts), before+1, verb, name)
	}
	did := walkAct{what: verb + " " + name, name: name, act: w.acts[before]}
	switch verb {
	case "kill":
		did.going = shown + " is being killed."
	case "snooze":
		did.going = shown + " is being snoozed."
	}
	w.doing = append(w.doing, did)
}

// going is what is said of the session name on its way out, by verbs, empty for none.
func (w *walk) going(name string, verbs ...string) string {
	for _, did := range slices.Backward(w.doing) {
		if slices.ContainsFunc(verbs, func(verb string) bool { return did.what == verb+" "+name }) {
			return did.going
		}
	}
	return ""
}

func (w *walk) goingAtAll(name string) string { return w.going(name, "kill", "snooze") }

// requireLeft holds m, just asked for a session on its way out, to having done nothing
// but say so.
func (w *walk) requireLeft(m Model, says string) {
	w.Helper()
	if m.Selected() != "" || m.modal != modalNone || len(m.acts) != len(w.doing) || m.flashText != says {
		w.failf("it selected %q, opened modal %v, has %d things under way and says %q; want nothing done but %q said", m.Selected(), m.modal, len(m.acts), m.flashText, says)
	}
	w.tally["asked for on its way out"]++
}

// refused presses key, reporting whether it asks for what verbs keep it from doing to
// the session highlighted, on its way out by one of them.
func (w *walk) refused(key tea.KeyPressMsg, verbs ...string) bool {
	is := w.frame()
	says := w.going(w.aimed(is).key, verbs...)
	if says == "" {
		return false
	}
	w.say("%s on %v, on its way out", key, is.high)
	w.send(key)
	w.requireLeft(w.Model, says)
	if now := w.frame(); now.high != is.high {
		w.failf("the highlight went from %v to %v", is.high, now.high)
	}
	w.viewed(is, w.frame())
	return true
}

// goesOn holds the highlight to having stepped off gone, just asked to end, where it was
// on it.
func (w *walk) goesOn(is frame, gone lineID) {
	to := is.high
	if to == gone {
		to = w.step(is, is.high, onward)
		w.foldedIn = lineID{}
		w.leftIt()
	}
	if w.frame().high != to {
		w.failf("%v on its way out, the highlight went on to %v, want %v", gone, w.frame().high, to)
	}
}

// foremost is what may have begun: the first thing asked of each session.
func (w *walk) foremost() []walkAct {
	var first []walkAct
	for _, did := range w.doing {
		if !slices.ContainsFunc(first, func(f walkAct) bool { return f.name == did.name }) {
			first = append(first, did)
		}
	}
	return first
}

// ends has one of the foremost done, or fail with why.
func (w *walk) ends() (did walkAct, why error) {
	first := w.foremost()
	did = first[w.IntN(len(first))]
	end := w.awaitBegun(did, first)
	if w.IntN(3) == 0 {
		w.fails++
		why = fmt.Errorf("couldn't %s, failure %d", did.what, w.fails)
		w.tally["acts failed"]++
	}
	end <- why
	<-did.act.ended
	w.doing = slices.DeleteFunc(w.doing, func(d walkAct) bool { return d == did })
	w.say("%s is over: %v", did.what, why)
	if why == nil {
		w.sessions = w.with(did)
	}
	return did, why
}

// awaitBegun waits for did to have begun, holding everything that has to being among
// first.
func (w *walk) awaitBegun(did walkAct, first []walkAct) (end chan error) {
	w.Helper()
	for w.held[did.what] == nil || len(w.hands.begun) > 0 {
		select {
		case begun := <-w.hands.begun:
			may := slices.ContainsFunc(first, func(f walkAct) bool { return f.what == begun.what })
			if !may || w.held[begun.what] != nil {
				w.failf("it began to %s before what was asked of that session first was over", begun.what)
			}
			w.held[begun.what] = begun.end
		case <-time.After(10 * time.Second):
			w.failf("it never began to %s", did.what)
		}
	}
	end = w.held[did.what]
	delete(w.held, did.what)
	return end
}

// with is the sessions once did is done.
func (w *walk) with(did walkAct) []Session {
	if did.what == "kill "+did.name {
		return without(w.sessions, did.name)
	}
	sessions := slices.Clone(w.sessions)
	for i := range sessions {
		switch s := &sessions[i]; {
		case s.Name != did.name:
		case did.what == "snooze "+did.name:
			s.Asleep, s.Slept = true, SleptSince
		default:
			s.Label = "renamed " + did.name
		}
	}
	return sessions
}

// landsEnd is something under way for a session ending, and the picker told.
func (w *walk) landsEnd() {
	did, why := w.ends()
	w.lands(sessionActedMsg{act: did.act, listing: w.listing()})
	if why != nil && !slices.ContainsFunc(w.failures.untold, func(err error) bool { return errors.Is(err, why) }) {
		w.failf("%q isn't among what is to be told, %v", why, w.failures.untold)
	}
}

func (w *walk) confirmKill(is frame) {
	before, s := len(w.acts), w.pendingKill
	w.say("y, to kill %s", s.Name)
	w.send(press('y'))
	w.uncovers(is)
	w.viewed(is, w.frame())
	w.began(before, "kill", s.Name, s.DisplayName())
	w.goesOn(is, lineID{lineSession, s.Name})
	w.tally["kills"]++
}

func (w *walk) confirmRename(is frame) {
	before, s := len(w.acts), w.renameTarget
	w.say("enter, to rename %s", s.Name)
	w.send(keyEnter)
	w.uncovers(is)
	w.forget()
	w.began(before, "rename", s.Name, s.DisplayName())
	w.tally["renames"]++
}

// comesBack leaves for the session highlighted, where there is one and something is
// under way, and opens another picker once some of that is over, reporting whether it
// could. The new one has all the rest, and what failed to tell.
func (w *walk) comesBack() bool {
	if w.covered() || len(w.doing) == 0 {
		return false
	}
	left, _ := pressKeys(w.Model, keyEnter)
	if left.Selected() == "" {
		return false
	}
	w.tally[leftWithActs]++
	failed, rest := left.SeeThrough(io.Discard)
	want := sortedWords(failed)
	for range w.IntN(len(w.doing) + 1) {
		if _, why := w.ends(); why != nil {
			want = append(want, why.Error())
		}
	}
	w.say("back from %s in another picker, with %d things under way for sessions", left.Selected(), len(w.doing))
	w.sits(func(m *Model) {
		WithFailures(failed)(m)
		WithUnfinished(rest)(m)
		WithLeft(left.Selected())(m)
	})
	if on := w.sessionList.lineOf(lineID{lineSession, left.Selected()}); on != (lineID{}) && idOf(w.highlighted()) != on {
		w.failf("back from %s the highlight is on %v, want %v", left.Selected(), idOf(w.highlighted()), on)
	}
	slices.Sort(want)
	if got := sortedWords(w.failures.untold); len(w.acts) != len(w.doing) || !slices.Equal(got, want) {
		w.failf("the picker has %d things under way for sessions and tells of %q, want %d and %q", len(w.acts), got, len(w.doing), want)
	}
	if len(w.doing) > 0 {
		w.tally["came back to sessions acted on"]++
	}
	return true
}

// leaves closes the picker with whatever is under way, on the session highlighted or on
// none, and holds what is seen through then to all of it, and to telling of each thing
// that failed, once.
func (w *walk) leaves() {
	left, how := w.Model, "quit with sessions acted on"
	if !w.covered() && w.IntN(2) == 0 {
		if m, _ := pressKeys(w.Model, keyEnter); m.Selected() != "" {
			left, how = m, leftWithActs
		}
	}
	under := len(w.doing)
	if w.say("%s: %d", how, under); under > 0 {
		w.tally[how]++
	}
	type told struct {
		failed []error
		beside int
	}
	seen := make(chan told, 1)
	go func() {
		failed, rest := left.SeeThrough(io.Discard)
		seen <- told{append(failed, rest.SeeThrough(io.Discard)...), len(rest.acts)}
	}()
	want := slices.DeleteFunc(slices.Clone(left.failures.untold), func(err error) bool {
		_, alone := err.(aloneGone) //nolint:errorlint // only ever added bare
		return alone
	})
	for len(w.doing) > 0 {
		if _, why := w.ends(); why != nil {
			want = append(want, why)
		}
	}
	got := <-seen
	if left.Selected() != "" && got.beside != under {
		w.failf("%d of %d things went on beside the attach", got.beside, under)
	}
	if !slices.Equal(sortedWords(got.failed), sortedWords(want)) {
		w.failf("once closed it tells of %q, want %q", got.failed, want)
	}
}

func sortedWords(failed []error) []string {
	words := make([]string, len(failed))
	for i, err := range failed {
		words[i] = err.Error()
	}
	slices.Sort(words)
	return words
}
