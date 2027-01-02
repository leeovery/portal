package tui

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
)

// heldActs does to sessions what the picker asks, each taking until the walk has it end.
type heldActs struct{ begun chan heldAct }

type heldAct struct {
	what string
	// asleep is that a kill was told the user saw its session asleep.
	asleep bool
	end    chan error
}

func (h heldActs) do(what string) error { return h.hold(heldAct{what: what}) }

func (h heldActs) hold(act heldAct) error {
	act.end = make(chan error)
	h.begun <- act
	return <-act.end
}

func (h heldActs) KillSession(s Session, _ bool) error {
	return h.hold(heldAct{what: "kill " + s.Name, asleep: s.Asleep})
}
func (h heldActs) DeleteKilled(s Session) error  { return h.do("delete " + s.Name) }
func (h heldActs) SetLabel(name, _ string) error { return h.do("rename " + name) }

type heldSnoozer struct {
	*snoozerStub
	acts heldActs
}

type heldRestorer struct {
	*restorerStub
	acts heldActs
}

func (r heldRestorer) Wake(s Session) error { return r.acts.do("wake " + s.Name) }

func (z heldSnoozer) Snooze(s Session, _ bool) error { return z.acts.do("snooze " + s.Name) }

const leftWithActs = "left for a session with sessions acted on"

// walkAct is what the walk has asked of a session, its end still to come.
type walkAct struct {
	what, name string
	// going is what is said of the session meanwhile, empty where it is to stay.
	going string
	act   *sessionAct
	// asleep is that the user saw its session asleep as they asked for a kill.
	asleep bool
	// batch tells apart what each key asked of several sessions, zero of one alone.
	batch int
}

// began notes that the key just pressed has had verb begun on the session name, shown as
// shown, before being how many things were under way.
func (w *walk) began(before int, verb, name, shown string) {
	w.Helper()
	if len(w.acts) != before+1 {
		w.failf("%d things are under way for sessions, want %d", len(w.acts), before+1)
	}
	w.beganAt(before, verb, name, shown)
}

// beganAt notes that verb on the session name is the at'th thing under way.
func (w *walk) beganAt(at int, verb, name, shown string) {
	w.Helper()
	if w.acts[at].session.Name != name {
		w.failf("what is under way for %s is to be to %s %s", w.acts[at].session.Name, verb, name)
	}
	did := walkAct{what: verb + " " + name, name: name, act: w.acts[at], asleep: verb == "kill" && slices.Contains(w.sawSleeping, name)}
	if done := map[string]string{"kill": "killed", "delete": "deleted", "snooze": "snoozed", "wake": "woken"}[verb]; done != "" {
		did.going = shown + " is being " + done + "."
	}
	w.doing = append(w.doing, did)
}

// going is what is said of the session name under any of verbs, empty for none.
func (w *walk) going(name string, verbs ...string) string {
	for _, did := range slices.Backward(w.doing) {
		if slices.ContainsFunc(verbs, func(verb string) bool { return did.what == verb+" "+name }) {
			return did.going
		}
	}
	return ""
}

// anyKill are the verbs that leave a session none of any key's use, and those after what
// leaves it none of Enter's, of k's and of z's.
var (
	anyKill = []string{"kill", "delete"}
	anyEnd  = append([]string{"snooze"}, anyKill...)
	noKill  = append([]string{"wake"}, anyKill...)
	noZ     = append([]string{"wake"}, anyEnd...)
)

// goingAtAll is what is said of the session name on its way out.
func (w *walk) goingAtAll(name string) string { return w.going(name, anyEnd...) }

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

// goesOn holds the highlight to having stepped off gone, just asked to be killed, where it
// was on it, and past every other being killed, back up where back is.
func (w *walk) goesOn(is frame, gone lineID, back bool) {
	off := leaving{back: back}
	for _, did := range w.doing {
		if slices.Contains([]string{"kill " + did.name, "delete " + did.name}, did.what) {
			off.going = append(off.going, did.name)
		}
	}
	to := is.high
	if to == gone {
		to = w.stepOff(is, is.high, onward, off)
		w.foldedIn = lineID{}
		w.leftIt()
	}
	if w.frame().high != to {
		w.failf("%v on its way out, the highlight went on to %v, want %v", gone, w.frame().high, to)
	}
}

// foremost is what may have begun: the first thing asked of each session, of the first
// few still to be over of those one key asked for.
func (w *walk) foremost() []walkAct {
	var first []walkAct
	seen, turns := map[string]bool{}, map[int]int{}
	for _, did := range w.doing {
		waits := seen[did.name]
		seen[did.name] = true
		if did.batch != 0 {
			turns[did.batch]++
			waits = waits || turns[did.batch] > actsAtOnce
		}
		if !waits {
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
	if woke := did.asleep && w.runs(did.name); woke || w.IntN(3) == 0 {
		if woke { // The killer leaves one the user saw asleep, and says why.
			w.tally["kills of one that woke"]++
		}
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
			if i := slices.IndexFunc(first, func(f walkAct) bool { return f.what == begun.what }); begun.asleep != first[i].asleep {
				w.failf("told to %s, asleep %v, want %v as the user saw it", begun.what, begun.asleep, first[i].asleep)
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
	sessions := slices.Clone(w.sessions)
	if did.what == "delete "+did.name {
		return slices.DeleteFunc(sessions, func(s Session) bool { return s.Name == did.name && s.killed() })
	}
	for i := range sessions {
		switch s := &sessions[i]; {
		case s.Name != did.name:
		case s.killed(): // By somebody else, before the walk's own came to it.
		case did.what == "kill "+did.name:
			w.kills(s)
		case did.what == "snooze "+did.name:
			s.Asleep, s.Snoozed = true, true
		case did.what == "wake "+did.name:
			s.Asleep, s.Snoozed = false, false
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
	outdated := did.what == "snooze "+did.name && w.signpost.up() && w.signposted == did.name && w.where != InBackground
	if why != nil && !outdated && !slices.ContainsFunc(w.failures.untold, func(err error) bool { return errors.Is(err, why) }) {
		w.failf("%q isn't among what is to be told, %v", why, w.failures.untold)
	}
}

// kills has s killed, a moment after any other was.
func (w *walk) kills(s *Session) {
	w.killed++
	s.Killed, s.Asleep, s.Snoozed = testNow.Add(time.Duration(w.killed)*time.Second-time.Hour), false, false
}

func (w *walk) runs(name string) bool {
	return slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == name && !s.notRunning() })
}

// atWork is whether ending the session name would cut work short, or may.
func (w *walk) atWork(name string) bool {
	return !w.asleep(name) && w.snoozer.workOf(Session{Name: name}) != agents.NotAtWork
}

// toldAtWork is atWork of each of names, about to be ended so, noting which the user
// sees asleep: a kill looks at none of those.
func (w *walk) toldAtWork(way endWay, names ...string) bool {
	w.sawSleeping = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !w.sawAsleep(w.rowOf(name)) })
	if way == killing && slices.ContainsFunc(w.sawSleeping, w.runs) {
		w.tally["kills of one seen asleep as it woke"]++
	}
	return slices.ContainsFunc(names, func(name string) bool {
		return w.atWork(name) && (way != killing || !slices.Contains(w.sawSleeping, name))
	})
}

// asksZ is by, a z or a tap on it, for want, which the user saw asleep or not: it wakes one
// seen asleep, and asks to snooze any other, and does nothing where that is so by now.
func (w *walk) asksZ(is frame, want lineID, asleep bool, by tea.Msg) {
	w.Helper()
	switch {
	case want.kind != lineSession, !asleep:
		if w.asleep(want.key) {
			w.tally["zs on one seen running as it slept"]++
		}
		w.asksEnd(snoozing, is, want, by)
	case !w.asleep(want.key):
		w.tally["zs on one seen asleep as it woke"]++
		w.asksEnd(snoozing, is, lineID{}, by)
	default:
		before, shown := len(w.acts), w.rowOf(want.key).DisplayName()
		w.send(by)
		w.viewed(is, w.frame())
		if w.covered() {
			w.failf("z on %v, asleep, asks", want)
		}
		w.began(before, "wake", want.key, shown)
		w.goesOn(is, lineID{}, false)
		w.tally["wakes"]++
	}
}

// verb is what the walk calls way.
func (w endWay) verb() string { return w.words().does }

// asksEnd is by, a key or a tap, ending want so, none for nothing: asking first only of one
// at work, or to delete one killed already, and leaving one the way is no use on as it is.
func (w *walk) asksEnd(way endWay, is frame, want lineID, by tea.Msg) {
	w.Helper()
	killed := want.kind == lineKilledSession
	switch {
	case way == snoozing && (killed || w.asleep(want.key)):
		want = lineID{}
	case way == killing && killed:
		way = deleting
	}
	before, shown := len(w.acts), w.rowOf(want.key).DisplayName()
	atWork := w.toldAtWork(way, want.key)
	w.send(by)
	if want == (lineID{}) {
		if w.covered() || len(w.acts) != before {
			w.failf("%s of nothing has modal %v up, %d things begun", way.verb(), w.modal, len(w.acts)-before)
		}
		w.viewed(is, w.frame())
		return
	}
	if way != deleting && !atWork {
		w.viewed(is, w.frame())
		w.ended(way, is, want, before, shown)
		w.tally[way.verb()+"s unasked"]++
		return
	}
	if p := w.endPrompt; w.modal != way.words().modal || p.way != way || p.session.line() != want {
		w.failf("under modal %v it asks to %s %v, want to %s %v", w.modal, p.way.verb(), p.session.line(), way.verb(), want)
	}
	w.goesUnder(is)
	if way != deleting {
		w.cameUp()
	}
	w.tally[way.verb()+"s asked of"]++
}

// steppedOff is the line the highlight steps off as want is ended so: none for a snooze.
func steppedOff(way endWay, want lineID) lineID {
	if way == snoozing {
		return lineID{}
	}
	return want
}

// ended holds what was just pressed on the list is to having begun to end want so, shown as
// shown, and stepped on from one killed. before is how many things were under way.
func (w *walk) ended(way endWay, is frame, want lineID, before int, shown string) {
	w.Helper()
	w.began(before, way.verb(), want.key, shown)
	w.goesOn(is, steppedOff(way, want), false)
	w.tally[way.verb()+"s"]++
}

// confirmEnd is y on the prompt over one session.
func (w *walk) confirmEnd(is frame) {
	before, p, said := len(w.acts), w.endPrompt, w.flashText
	w.say("y, to %s %v", p.way.verb(), p.session.line())
	w.send(press('y'))
	if w.covered() && p.by.Session != "" {
		w.began(before, p.way.verb(), p.session.Name, p.session.DisplayName())
		w.onOwnSignpost(p.session.Name, Snoozing)
		w.opensOnTaken()
		w.tally["snoozing screens asked of"]++
		return
	}
	w.uncovers(is)
	w.viewed(is, w.frame())
	if p.way == deleting && !slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == p.session.Name && s.Killed.Equal(p.session.Killed) }) {
		if w.covered() || len(w.acts) != before || w.flashText != said || w.frame().high != is.high {
			w.failf("%s is killed no more, and y did something: %d more things under way, saying %q", p.session.Name, len(w.acts)-before, w.flashText)
		}
		w.tally["deletes of one brought back"]++
		return
	}
	w.ended(p.way, is, p.session.line(), before, p.session.DisplayName())
}

// pickActs presses z or k over a pick, which asks of those picked that it is of use on,
// or does it at once where that needs no asking.
func (w *walk) pickActs() {
	w.clearFlash()
	way, verbs := killing, noKill
	if w.IntN(2) == 0 {
		way, verbs = snoozing, noZ
	}
	key := press(rune(way.words().key[0]))
	if w.quieted(key.Text) {
		w.pressesOn(key)
		return
	}
	if picked := w.orderedMarkedSessions(); way == snoozing && len(picked) > 1 && w.IntN(4) == 0 {
		w.sleepElsewhere(picked) // Chance alone seldom has every one asleep.
		w.waits(moveSettle)
	}
	is, before := w.frame(), len(w.acts)
	marked, seen := w.orderedMarkedSessions(), w.pictured(is)
	w.say("%s over a pick of %d", key, len(marked))
	w.requireCounted(way, marked)
	running := slices.DeleteFunc(slices.Clone(marked), func(name string) bool { return seen.asleepIn(w.rowOf(name)) })
	switch {
	case len(marked) == 0:
		w.send(key)
		w.viewed(is, w.frame())
		if w.covered() || !w.multiSelectMode || len(w.acts) != before || w.flashText != "" {
			w.failf("%s with none picked did something", key)
		}
	case len(marked) == 1:
		s := w.rowOf(marked[0])
		if says := w.going(s.Name, verbs...); says != "" {
			w.send(key)
			w.requireLeft(w.Model, says)
			w.viewed(is, w.frame())
		} else if way == snoozing {
			w.asksZ(is, s.line(), len(running) == 0, key)
		} else {
			w.asksEnd(way, is, s.line(), key)
		}
		w.tally["one picked acted on"]++
	case way == snoozing && len(running) == 0:
		w.wakesPicked(is, marked, key)
	case way == snoozing:
		w.asksPicked(way, is, running, key)
	default:
		w.asksPicked(way, is, marked, key)
	}
	if ended := !w.multiSelectMode; ended != (len(w.acts) > before) {
		w.failf("%s ended the pick, %v, having begun %d things", key, ended, len(w.acts)-before)
	} else if ended {
		w.pickOver()
		w.keepsPressing(key)
	}
}

// noneLeft holds key, just pressed over a pick with none that it is of use on, to having
// said so and done nothing.
func (w *walk) noneLeft(is frame, key tea.KeyPressMsg) {
	w.Helper()
	if w.covered() || !strings.HasPrefix(w.flashText, "Nothing picked is left to ") {
		w.failf("%s with none left opened modal %v and says %q", key, w.modal, w.flashText)
	}
	w.viewed(is, w.frame())
	w.tally["none picked left"]++
}

// asksPicked is key, over a pick of more than one, ending names so.
func (w *walk) asksPicked(way endWay, is frame, names []string, key tea.KeyPressMsg) {
	w.Helper()
	left, before := w.usefulOn(names, way), len(w.acts)
	shown, atWork := w.shownAs(left), w.toldAtWork(way, left...)
	w.send(key)
	if len(left) == 0 {
		w.noneLeft(is, key)
		return
	}
	if way == killing && !atWork {
		w.viewed(is, w.frame())
		w.endedSeveral(way, is, left, shown, before)
		w.tally["several killed unasked"]++
		return
	}
	if got := w.asksOf(); !w.covered() || !slices.Equal(got, left) || len(w.several.sessions) != len(left) {
		w.failf("%s asks of %q, want %q", key, got, left)
	}
	w.goesUnder(is)
	w.cameUp()
	w.tally["several asked of"]++
}

// wakesPicked is key, a z over a pick of names, more than one, each seen asleep: it wakes
// those that sleep yet, asking nothing.
func (w *walk) wakesPicked(is frame, names []string, key tea.KeyPressMsg) {
	w.Helper()
	left, before := w.wakeable(names), len(w.acts)
	shown := w.shownAs(left)
	w.send(key)
	if len(left) == 0 {
		w.noneLeft(is, key)
		return
	}
	w.viewed(is, w.frame())
	if w.covered() {
		w.failf("z on %v, asleep, asks", names)
	}
	w.begunSeveral("wake", left, shown, before)
	w.goesOn(is, lineID{}, true)
	w.tally["several woken"]++
}

// keepsPressing is key just pressed having done something so unasked: it may be held down
// then, or pressed twice.
func (w *walk) keepsPressing(key tea.KeyPressMsg) {
	w.quiets(key.Text)
	for range w.IntN(5) {
		w.waits(time.Duration(w.IntN(700)) * time.Millisecond)
		if !w.quieted(key.Text) {
			return
		}
		w.pressesOn(key)
	}
}

// pressesOn is by, a k or a z or a tap on that, too soon after one that acted unasked, which
// does nothing.
func (w *walk) pressesOn(by tea.Msg) {
	key := cmp.Or(keyText(by), snoozeKey) // Only z has a place to tap.
	is, before, says := w.frame(), len(w.acts), w.flashText
	w.say("%s again on %v", key, is.high)
	w.send(by)
	if now := w.frame(); len(w.acts) != before || w.covered() || now.high != is.high || w.flashText != says || !now.samePlaces(is) {
		w.failf("it did something: %d more things under way, modal %v, the highlight on %v, saying %q", len(w.acts)-before, w.modal, now.high, w.flashText)
	}
	w.quiets(key)
	w.tally[key+"s held or doubled"]++
}

func keyText(msg tea.Msg) string {
	key, _ := msg.(tea.KeyPressMsg)
	return key.Text
}

// requireCounted holds the footer to naming the key of way with how many of names, those
// picked, it is of use on, and not at all with none: z wakes them where each is asleep.
func (w *walk) requireCounted(way endWay, names []string) {
	w.Helper()
	useful, does := len(w.usefulOn(names, way)), way.verb()
	if way == snoozing && !slices.ContainsFunc(names, func(name string) bool { return !w.asleep(name) }) {
		useful, does = len(w.wakeable(names)), "wake"
	}
	i := slices.IndexFunc(w.footerEntries(), func(e keymapEntry) bool { return e.Key == way.words().key })
	if named := i >= 0; named != (useful > 0) || named && w.footerEntries()[i].Action != fmt.Sprintf("%s %d", does, useful) {
		w.failf("%s is of use on %d of those picked, and the footer names %v", does, useful, w.footerEntries())
	}
}

// asksOf are the sessions the prompt over a pick asks of.
func (w *walk) asksOf() []string {
	var names []string
	for _, of := range w.several.sessions {
		names = append(names, of.Name)
	}
	return names
}

// usefulOn is each of names ending it so is of any use on now.
func (w *walk) usefulOn(names []string, way endWay) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		if way == killing {
			return w.going(name, noKill...) != ""
		}
		return w.going(name, noZ...) != "" || w.asleep(name)
	})
}

// wakeable is each of names that sleeps with nothing under way that leaves z no use on it.
func (w *walk) wakeable(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return w.going(name, noZ...) != "" || !w.asleep(name) })
}

// shownAs is each of names as the list shows it.
func (w *walk) shownAs(names []string) []string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = w.rowOf(name).DisplayName()
	}
	return shown
}

// confirmSeveral is y, for what a prompt over a pick asks, of each it is still of use on.
func (w *walk) confirmSeveral(is frame) {
	way := w.several.way
	listed := slices.DeleteFunc(w.asksOf(), func(name string) bool {
		return !slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == name && !s.killed() })
	})
	left, before := w.usefulOn(listed, way), len(w.acts)
	shown := make([]string, len(left)) // As the prompt named each: a label may have changed since.
	for i, name := range left {
		of := slices.IndexFunc(w.several.sessions, func(of severalOf) bool { return of.Name == name })
		shown[i] = w.several.sessions[of].DisplayName()
	}
	w.say("y, to %s %v", way.verb(), left)
	w.send(press('y'))
	w.uncovers(is)
	w.viewed(is, w.frame())
	w.endedSeveral(way, is, left, shown, before)
	w.tally["several to "+way.verb()]++
}

// endedSeveral holds what was just pressed on the list is to having begun to end each of
// names so, shown as shown, the pick over, before being how many things were under way.
func (w *walk) endedSeveral(way endWay, is frame, names, shown []string, before int) {
	w.Helper()
	w.begunSeveral(way.verb(), names, shown, before)
	gone := lineID{}
	if is.high.kind == lineSession && slices.Contains(names, is.high.key) {
		gone = steppedOff(way, is.high)
	}
	w.goesOn(is, gone, true)
}

// begunSeveral holds what was just pressed to having begun verb on each of names, shown as
// shown, and ended the pick.
func (w *walk) begunSeveral(verb string, names, shown []string, before int) {
	w.Helper()
	if w.multiSelectMode || w.covered() || len(w.acts) != before+len(names) {
		w.failf("the pick is up %v, under modal %v, with %d more things under way, want %d", w.multiSelectMode, w.modal, len(w.acts)-before, len(names))
	}
	w.batches++
	for i, name := range names {
		w.beganAt(before+i, verb, name, shown[i])
		w.doing[len(w.doing)-1].batch = w.batches
	}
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
	if on := w.sessionList.lineOf(w.lineCalled(left.Selected())); on != (lineID{}) && idOf(w.highlighted()) != on {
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
