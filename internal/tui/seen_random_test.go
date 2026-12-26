package tui

import (
	"cmp"
	"flag"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

var seenSeed = flag.Uint64("seen.seed", 0, "walk TestAListThatMovesUnderTheUser from this seed alone")

// frame is a page's list as it stands: what each of its lines is, those from
// from up to to being on screen, the first on the row top.
type frame struct {
	lines             []lineID
	from, to, top     int
	screenful, onPage int
	high              lineID
	filter            string
	typing            bool
}

func (f frame) row(y int) lineID {
	if i := y - f.top + f.from; f.from <= i && i < f.to {
		return f.lines[i]
	}
	return lineID{}
}

func (f frame) has(id lineID) bool { return id != lineID{} && slices.Contains(f.lines, id) }

func (f frame) samePlaces(o frame) bool {
	return f.from == o.from && f.to == o.to && f.top == o.top && slices.Equal(f.lines, o.lines)
}

// stops is each line the highlight can be on, in order.
func (f frame) stops() []lineID {
	var stops []lineID
	for _, id := range f.lines {
		if id != (lineID{}) && !slices.Contains(stops, id) {
			stops = append(stops, id)
		}
	}
	return stops
}

// after is where by goes from the line from: false where the frame has no such
// line.
func (f frame) after(from lineID, by move) (lineID, bool) {
	stops := f.stops()
	at := slices.Index(stops, from)
	if at < 0 {
		return lineID{}, false
	}
	n := len(stops)
	switch by {
	case lineUp:
		return stops[(at+n-1)%n], true
	case lineDown:
		return stops[(at+1)%n], true
	case pastSnoozed:
		for _, id := range stops[at+1:] {
			if id.kind == lineSession {
				return id, true
			}
		}
		return from, true
	case pageUp:
		return f.pageFrom(stops, at, -1), true
	}
	return f.pageFrom(stops, at, 1), true
}

func (f frame) pageFrom(stops []lineID, at, way int) lineID {
	if f.onPage > 0 {
		pages := (len(stops) + f.onPage - 1) / f.onPage
		if page := at/f.onPage + way; page < 0 || page >= pages {
			return stops[at]
		}
		return stops[min(at+way*f.onPage, len(stops)-1)]
	}
	line := slices.Index(f.lines, stops[at])
	for reach := f.screenful; reach > 0; reach-- {
		if to := line + way*reach; to >= 0 && to < len(f.lines) && f.lines[to] != (lineID{}) {
			return f.lines[to]
		}
	}
	return stops[at]
}

// replacedFrame is a frame the user may still be aiming at. aim is what would be
// highlighted had it stayed, by the user's keys since.
type replacedFrame struct {
	frame
	at      time.Time
	resized bool
	aim     lineID
	// aimedAt is when a key was last pressed that may have been meant for it: what
	// follows at once was on its way with that key.
	aimedAt time.Time
}

func (f replacedFrame) meant(now time.Time) bool {
	return now.Sub(f.at) < moveSettle || now.Sub(f.aimedAt) < moveSettle
}

// hand is the rules of what a key and a tap mean, kept beside the picker's own
// reading of them: what the user may still be aiming at, and until when the keys
// that act on the highlight do nothing.
type hand struct {
	now      time.Time
	frames   []replacedFrame
	older    []replacedFrame // forgotten, but a key just pressed was meant for them
	dead     time.Time
	stepped  bool   // the rest is one an arrow began, or left standing
	behind   lineID // what was highlighted as a prompt opened
	foldedIn lineID // the session a line folded, taking its highlight
	boxOn    lineID // what was highlighted as the filter's box opened
}

func (h *hand) pass(d time.Duration) {
	h.now = h.now.Add(d)
	for len(h.frames) > 0 && h.now.Sub(h.frames[0].at) >= moveSettle {
		h.older, h.frames = append(h.older, h.frames[0]), h.frames[1:]
	}
	h.older = slices.DeleteFunc(h.older, func(f replacedFrame) bool { return !f.meant(h.now) })
}

func (h *hand) rest()         { h.dead, h.stepped = h.now.Add(moveSettle), false }
func (h *hand) resting() bool { return h.now.Before(h.dead) }

// changed is a change of none of the user's doing, the list on screen.
func (h *hand) changed(was, is frame, resized bool) {
	replaced := replacedFrame{frame: was, at: h.now, resized: resized, aim: was.high}
	switch {
	case !was.samePlaces(is):
		h.frames = append(h.frames, replaced)
	case was.high != is.high:
		h.older = append(h.older, replaced)
	}
	if was.high != is.high {
		h.rest()
	}
}

// chose is a key or a tap of the user's that gave the list as it is now.
func (h *hand) chose(was, is frame) {
	switch {
	case was.filter != is.filter, !slices.Equal(was.lines, is.lines) && was.high != is.high:
		h.frames, h.older, h.dead = nil, nil, time.Time{}
	case !slices.Equal(was.lines, is.lines):
		h.forget()
	case was.high != is.high && len(h.frames) == 0:
		h.dead, h.older = time.Time{}, nil
	}
}

// forget has nothing more read from the frames. What was highlighted in them is
// still what the user may take to be.
func (h *hand) forget() { h.older, h.frames = append(h.older, h.frames...), nil }

// step is where by takes the highlight on the list as it is.
func (h *hand) step(is frame, by move) lineID {
	to := h.stepTo(is, by)
	h.stepped = h.resting()
	return to
}

func (h *hand) stepTo(is frame, by move) lineID {
	to, ok := is.after(is.high, by)
	if !ok {
		to = is.high
	}
	if len(h.frames) == 0 {
		h.dead, h.older = time.Time{}, nil
		return to
	}
	meant, told := h.frames[0].after(is.high, by)
	for _, frames := range [][]replacedFrame{h.older, h.frames} {
		for i, f := range frames {
			frames[i].aim, _ = f.after(f.aim, by)
			frames[i].aimedAt = h.now
		}
	}
	switch {
	case told && meant == to && ok:
	case told && is.has(meant) && by != pageUp && by != pageDown && (meant != is.high || by == pastSnoozed):
		return meant
	default:
		h.rest()
	}
	return to
}

// tapped is what a tap on the row y is meant for, on a line now or not, and
// whether every list it may have been aimed at has the same there.
func (h *hand) tapped(is frame, y int) (id lineID, agreed bool) {
	id, agreed = is.row(y), true
	resized := false
	for _, f := range h.frames {
		agreed = agreed && f.row(y) == is.row(y)
		resized = resized || f.resized
	}
	switch {
	case resized && !agreed:
		return lineID{}, false
	case len(h.frames) > 0:
		id = h.frames[0].row(y)
	}
	if id.kind != lineSession && id.kind != lineProject {
		return lineID{}, agreed
	}
	return id, agreed
}

// agreed is whether every list the user may have been looking at has the same line
// highlighted, after their keys since, as the list as it is.
func (h *hand) agreed(is frame) bool {
	elsewhere := func(f replacedFrame) bool { return f.aim != is.high }
	return !slices.ContainsFunc(h.older, elsewhere) && !slices.ContainsFunc(h.frames, elsewhere)
}

func (h *hand) touched(id lineID) {
	h.dead, h.older = time.Time{}, nil
	for i := range h.frames {
		h.frames[i].aim = id
	}
}

// walk drives one page at random, holding each key and tap to the hand's rules.
type walk struct {
	*testing.T
	*rand.Rand
	*watchedPicker
	hand
	seed     uint64
	page     page
	sessions []Session
	projects []project.Project
	hidden   []string
	// stop is the sessions' last stop, as anything read now has it.
	stop     Stop
	landing  []func()
	made     int
	snoozer  *snoozerStub
	restorer *restorerStub
	creator  *recordingCreator
	trace    []string
	tally    map[string]int
}

func newWalk(t *testing.T, seed uint64, page page) *walk {
	w := &walk{T: t, Rand: rand.New(rand.NewPCG(seed, 0)), seed: seed, page: page, tally: map[string]int{}}
	w.projects = orderedCatalog().Projects
	for range 3 + w.IntN(20) {
		w.sessions = append(w.sessions, w.newSession())
		if page == PageProjects {
			w.projects = append(w.projects, w.newProject())
		}
	}
	w.stop = restartedAt(testNow.Add(-time.Hour))
	w.watchedPicker = watchedList(t, w.sessions...)
	w.snoozer, w.restorer, w.creator = &snoozerStub{}, &restorerStub{}, &recordingCreator{}
	w.sessionSnoozer, w.sessionRestorer, w.sessionCreator = w.snoozer, w.restorer, w.creator
	w.sessionKiller, w.groupHider, w.history = &killerStub{}, &groupHiderStub{}, newPreviewHistory(keymapParityHistory{})
	w.sessionListMode = []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent}[w.IntN(3)]
	w.activePage = page
	was := w.frame()
	w.Model = asModel(t, dropCmd(w.Update(w.listing())))
	w.Model = stood(resizedTo(t, asModel(t, dropCmd(w.Update(w.catalogNow()))), 110, 14+w.IntN(26)))
	w.hand.now = *w.watchedPicker.now
	w.noteFold(was, w.frame())
	return w
}

func (w *walk) newSession() Session {
	w.made++
	s := Session{Name: fmt.Sprintf("s%02d", w.made)}
	s.Project = []string{acmeAPI, acmeSite, lumenApp, notes, ""}[w.IntN(5)]
	w.remark(&s)
	return s
}

func (w *walk) remark(s *Session) {
	marks := []agents.Mark{agents.Asking, agents.Finished, agents.Working, agents.Idle, agents.Shell}
	s.Doing = agents.Doing{Mark: marks[w.IntN(len(marks))], Since: testNow.Add(-time.Duration(w.IntN(600)) * time.Minute)}
	s.Asleep, s.Slept = w.IntN(4) == 0, SleptSince
	if s.Asleep {
		s.Slept = []Slept{SleptAtStop, SleptBefore, SleptSince}[w.IntN(3)]
	}
}

func (w *walk) listing() SessionsMsg {
	return SessionsMsg{Sessions: slices.Clone(w.sessions), Stop: w.stop}
}

func (w *walk) newProject() project.Project {
	w.made++
	return project.Project{Path: fmt.Sprintf("/code/p%02d", w.made), Name: fmt.Sprintf("p%02d", w.made)}
}

func (w *walk) catalogNow() ProjectsLoadedMsg {
	return ProjectsLoadedMsg{Projects: slices.Clone(w.projects), Groups: orderedCatalog(w.hidden...).Groups}
}

func (w *walk) say(format string, args ...any) {
	w.trace = append(w.trace, fmt.Sprintf("%6dms ", w.hand.now.Sub(testNow).Milliseconds())+fmt.Sprintf(format, args...))
}

func (w *walk) failf(format string, args ...any) {
	w.Helper()
	w.Fatalf("%s\nreplay with -seen.seed=%d\n%s", fmt.Sprintf(format, args...), w.seed, strings.Join(w.trace[max(len(w.trace)-20, 0):], "\n"))
}

func (w *walk) frame() frame {
	if w.page == PageProjects {
		f := frame{top: w.firstProjectRow(), onPage: w.projectList.Paginator.PerPage, filter: w.projectList.FilterValue(), typing: w.typing(), high: idOf(w.projectList.SelectedItem())}
		for _, item := range w.projectList.VisibleItems() {
			f.lines = append(f.lines, idOf(item), idOf(item))
		}
		f.from = w.projectList.Paginator.Page * f.onPage * 2
		f.to = min(f.from+f.onPage*2, len(f.lines))
		return f
	}
	l := w.sessionList
	lines := l.lines()
	v := l.view(lines)
	f := frame{from: v.from, to: v.to, top: w.firstListRow(), screenful: max(l.Height()-1, 1), filter: l.FilterValue(), typing: w.typing(), high: idOf(l.SelectedItem())}
	for _, line := range lines {
		f.lines = append(f.lines, line.id)
	}
	return f
}

// requireDrawn holds the frame to what the screen shows.
func (w *walk) requireDrawn(f frame) {
	w.Helper()
	rows := strings.Split(ansi.Strip(w.View().Content), "\n")
	for y := range rows {
		id := f.row(y)
		if id.kind != lineSession && id.kind != lineProject {
			continue
		}
		drawn := rows[y]
		if id.kind == lineProject { // Its name on one row, and its path on the next.
			drawn = strings.Join(rows[max(y-1, 0):min(y+2, len(rows))], "\n")
		}
		if !strings.Contains(drawn, id.key) {
			w.failf("row %d is %v, but the screen has %q\n%s", y, id, drawn, strings.Join(rows, "\n"))
		}
	}
}

func (w *walk) send(msg tea.Msg) tea.Cmd {
	updated, cmd := w.Update(msg)
	w.Model = asModel(w.T, updated)
	return cmd
}

func (w *walk) covered() bool { return w.modal != modalNone || w.activePage == pagePreview }

func (w *walk) typing() bool {
	if w.page == PageProjects {
		return w.projectList.SettingFilter()
	}
	return w.sessionList.SettingFilter()
}

// lands is msg changing the list, as none of the user's doing.
func (w *walk) lands(msg tea.Msg) {
	was := w.frame()
	w.send(msg)
	is := w.frame()
	w.requireKept(was, is)
	w.noteFold(was, is)
	if _, resized := msg.(tea.WindowSizeMsg); !w.covered() {
		w.changed(was, is, resized)
	}
}

// requireKept holds a change to leaving the highlight on its line, wherever that
// now is, but on the first match of a project still being typed.
func (w *walk) requireKept(was, is frame) {
	w.Helper()
	if was.high == is.high || w.page == PageProjects && w.typing() && is.filter != "" {
		return
	}
	if is.has(was.high) && is.high != w.foldedIn {
		w.failf("the highlight went from %v to %v, though its line is still there", was.high, is.high)
	}
}

// noteFold notes a session whose line folded away, taking the highlight to the
// one it folded into: it goes back with the session.
func (w *walk) noteFold(was, is frame) {
	if was.high == is.high {
		return
	}
	w.foldedIn = lineID{}
	if was.high.kind == lineSession && (is.high.kind == lineGroup || is.high.kind == lineAsleep) {
		w.foldedIn = was.high
	}
}

// change is something elsewhere: up to three things at once.
func (w *walk) change() {
	if w.page == PageProjects {
		if w.IntN(2) == 0 || len(w.projects) < 3 {
			w.projects = slices.Insert(w.projects, w.IntN(len(w.projects)+1), w.newProject())
		}
		if w.IntN(2) == 0 && len(w.projects) > 1 {
			i := w.IntN(len(w.projects))
			w.projects = slices.Delete(slices.Clone(w.projects), i, i+1)
		}
		w.say("the projects are now %d", len(w.projects))
		w.lands(w.catalogNow())
		return
	}
	w.sessions = slices.Clone(w.sessions)
	for range 1 + w.IntN(3) {
		i := w.IntN(len(w.sessions))
		switch w.IntN(5) {
		case 0:
			w.sessions = append(w.sessions, w.newSession())
		case 1:
			if len(w.sessions) > 2 {
				w.sessions = slices.Delete(w.sessions, i, i+1)
			}
		case 2:
			w.stops()
		default:
			w.remark(&w.sessions[i])
		}
	}
	w.say("the sessions change, to %d", len(w.sessions))
	w.lands(w.listing())
}

// stops is the last stop told of elsewhere, or, once it has been, another.
func (w *walk) stops() {
	if w.stop.Untold {
		w.stop.Untold = false
	} else {
		w.stop = restartedAt(w.stop.At.Add(time.Minute))
	}
	w.say("the stop is now %+v", w.stop)
}

// answers is Esc on the band that tells of the stop, which the list moves up
// into.
func (w *walk) answers() {
	is := w.frame()
	w.say("esc, the band answered")
	w.send(keyEsc)
	if now := w.frame(); w.tellsOfStop() || now.high != is.high {
		w.failf("the band shows %v, the highlight on %v, want it down and still on %v", w.tellsOfStop(), now.high, is.high)
	}
	w.stop.Untold = false
	w.forget()
	w.tally["bands"]++
}

var walkKeys = map[move]tea.KeyPressMsg{
	lineUp: keyUp, lineDown: keyDown, pageUp: {Code: tea.KeyUp, Mod: tea.ModCtrl}, pageDown: pageDownKey,
}

func (w *walk) arrow() {
	by := []move{lineUp, lineDown, lineUp, lineDown, lineDown, pageUp, pageDown}[w.IntN(7)]
	is := w.frame()
	want := w.step(is, by)
	w.foldedIn = lineID{}
	w.say("arrow %d from %v, to %v", by, is.high, want)
	w.send(walkKeys[by])
	if got := w.frame().high; got != want {
		w.failf("the arrow went to %v, want %v", got, want)
	}
	if is.typing {
		w.boxOn = want // What an arrow chose is what Esc goes back to.
		w.tally["arrows in the box"]++
	}
	w.tally["arrows"]++
}

// opened is what an Enter or a tap led to, run on a copy that is then let go.
func (w *walk) opened(m Model, cmd tea.Cmd) lineID {
	if m.Selected() != "" {
		return lineID{lineSession, m.Selected()}
	}
	if cmd == nil {
		return lineID{}
	}
	w.creator.dir = ""
	switch msg := cmd().(type) {
	case broughtBackMsg:
		return lineID{lineSession, msg.name}
	default:
		return lineID{lineProject, w.creator.dir}
	}
}

// aimed is what the acting keys may act on: the highlight, if it is one they act
// on and they aren't resting.
func (w *walk) aimed(is frame) lineID {
	if w.resting() || is.high.kind != lineSession && is.high.kind != lineProject {
		return lineID{}
	}
	return is.high
}

// probe presses the acting keys and taps a row, each on a copy.
func (w *walk) probe() {
	is := w.frame()
	if w.multiSelectMode || w.covered() || w.snoozing[is.high.key] {
		return // One going to sleep is not opened.
	}
	if !w.typing() || w.page == PageSessions {
		want := w.aimed(is)
		if m, cmd := pressKeys(w.Model, keyEnter); w.opened(m, cmd) != want {
			w.failf("Enter opened %v, want %v", w.opened(m, cmd), want)
		}
		if !w.typing() {
			ends, _ := pressKeys(w.Model, press(map[page]rune{PageSessions: 'k', PageProjects: 'd'}[w.page]))
			if asked := ends.pendingKill.Name + ends.pendingDeletePath; asked != want.key {
				w.failf("the kill key asked of %q, want %q", asked, want.key)
			}
		} else if want != (lineID{}) {
			w.tally["opened from the box"]++
		}
		w.tally["keys"]++
		if want != (lineID{}) {
			w.tally["acted"]++
		} else if w.resting() && w.agreed(is) {
			// An arrow is judged from the highlight as it stands, and ends no rest
			// while a frame is remembered. So several can come, in each list by its
			// own way, to the one line, and leave the keys resting.
			if w.stepped {
				w.tally["rested on the line meant"]++
			} else {
				w.failf("Enter did nothing, though every list has %v highlighted", is.high)
			}
		}
	}
	y := w.IntN(w.termHeight)
	want, agreed := w.tapped(is, y)
	if !is.has(want) {
		want = lineID{}
	}
	if w.snoozing[want.key] {
		return
	}
	updated, cmd := tapAt(w.T, w.Model, y)
	if got := w.opened(updated, cmd); got != want {
		w.failf("a tap on row %d opened %v, want %v", y, got, want)
	}
	if want != (lineID{}) {
		w.tally["taps"]++
	} else if k := is.row(y).kind; agreed && (k == lineSession || k == lineProject) {
		w.failf("the tap on row %d did nothing, though every list has %v there", y, is.row(y))
	}
}

// mark taps a row while several are being picked, the list free to change while
// the finger is down.
func (w *walk) mark() {
	y := w.IntN(w.termHeight)
	id, _ := w.tapped(w.frame(), y)
	w.say("a finger down on row %d, for %v", y, id)
	w.send(tea.MouseClickMsg{X: pointerX, Y: y, Button: tea.MouseLeft})
	if w.IntN(3) == 0 {
		w.pass(time.Duration(w.IntN(400)) * time.Millisecond)
		*w.watchedPicker.now = w.hand.now
		w.change()
	}
	is := w.frame()
	if !is.has(id) {
		id = lineID{}
	}
	was := w.IsSessionSelected(id.key)
	before := len(w.selectedSessions)
	w.send(tea.MouseReleaseMsg{X: pointerX, Y: y, Button: tea.MouseLeft})
	if id == (lineID{}) {
		if len(w.selectedSessions) != before || w.frame().high != is.high {
			w.failf("the tap marked something, want nothing")
		}
		return
	}
	if w.IsSessionSelected(id.key) == was || w.frame().high != id {
		w.failf("the tap left %v as it was, the highlight on %v", id, w.frame().high)
	}
	w.touched(id)
	w.foldedIn = lineID{}
	w.tally["marks"]++
}

// chooses is a key of the user's that may give them another list.
func (w *walk) chooses(name string, key tea.KeyPressMsg) {
	was := w.frame()
	w.say("%s", name)
	w.send(key)
	is := w.frame()
	if w.page == PageSessions && was.typing && !is.typing {
		w.forget() // The box closed at the user's word.
	}
	w.chose(was, is)
	if name == "/" {
		w.boxOn = cmp.Or(w.foldedIn, was.high)
	}
	if was.filter != "" && is.filter == "" && was.typing {
		was.high = w.boxOn // An emptied box puts the highlight back.
	}
	w.noteFold(was, is)
}

func (w *walk) snooze() {
	is := w.frame()
	want := w.aimed(is)
	i := slices.IndexFunc(w.sessions, func(s Session) bool { return s.Name == want.key })
	if i >= 0 && w.sessions[i].Asleep || w.snoozing[want.key] {
		want = lineID{}
	}
	w.snoozer.asked = nil
	w.say("z on %v, for %v", is.high, want)
	w.send(press('z'))
	if got := strings.Join(w.snoozer.asked, " "); got != want.key {
		w.failf("z snoozed %q, want %q", got, want.key)
	}
	if want == (lineID{}) {
		return
	}
	if to := w.step(is, pastSnoozed); w.frame().high != to {
		w.failf("the snooze went on to %v, want %v", w.frame().high, to)
	}
	w.foldedIn = lineID{}
	w.tally["snoozes"]++
	w.landing = append(w.landing, func() {
		w.sessions = slices.Clone(w.sessions)
		for i := range w.sessions {
			if w.sessions[i].Name == want.key {
				w.sessions[i].Asleep, w.sessions[i].Slept = true, SleptSince
			}
		}
		w.say("%s is asleep", want.key)
		w.lands(snoozedMsg{name: want.key, listing: w.listing()})
	})
}

// hides asks for a group to go, or every one back, whose list comes later.
func (w *walk) hides() {
	key, hidden := keyG, []string(nil)
	if len(w.hidden) == 0 {
		group := groupOf(w.chosenItem())
		if w.resting() {
			group = ""
		}
		if key = keyH; group == "" || !w.sessionList.byGroup() {
			w.say("h, on nothing to hide")
			w.send(key)
			return
		}
		hidden = []string{group}
	}
	if w.sessionList.searching() {
		return
	}
	w.say("the hidden groups to be %q", hidden)
	w.send(key)
	w.forget()
	w.landing = append(w.landing, func() {
		w.hidden = hidden
		w.say("the hidden groups are %q", hidden)
		w.lands(w.catalogNow())
	})
}

// covers opens a prompt or the preview over the list.
func (w *walk) covers() {
	is := w.frame()
	key := []tea.KeyPressMsg{press('?'), press('k'), press('d'), keySpace}[w.IntN(4)]
	w.say("%s over the list, on %v", key.String(), is.high)
	w.send(key)
	if w.covered() {
		w.behind = is.high
		w.tally["prompts"]++
	}
	if w.activePage == pagePreview {
		w.forget()
	}
}

func (w *walk) uncovers() {
	if w.activePage == pagePreview {
		w.send(previewDismissedMsg{})
	} else {
		w.send(keyEsc)
	}
	is := w.frame()
	w.say("and closed, on %v", is.high)
	if is.high != w.behind {
		w.older = append(w.older, replacedFrame{aim: w.behind, aimedAt: w.hand.now})
		w.rest()
	}
}

func (w *walk) act() {
	w.pass([]time.Duration{0, 10, 40, 90, 140, 250, 400}[w.IntN(7)] * time.Millisecond)
	*w.watchedPicker.now = w.hand.now
	switch n := w.IntN(100); {
	case n < 22:
		w.change()
	case n < 26:
		w.say("resized")
		w.lands(tea.WindowSizeMsg{Width: 110, Height: 14 + w.IntN(26)})
	case len(w.landing) > 0 && n < 40:
		land := w.landing[0]
		w.landing = w.landing[1:]
		land()
	case w.covered():
		if n < 70 {
			w.uncovers()
		}
	case w.typing():
		w.types()
	case w.tellsOfStop() && n < 45:
		w.answers()
	case n < 68:
		w.arrow()
	case n < 72:
		w.chooses("/", keySlash)
	case w.filtered() && n < 78:
		w.chooses("esc, the filter cleared", keyEsc)
	case w.page == PageProjects:
		if n < 88 {
			w.covers()
		}
	case w.multiSelectMode && n < 94:
		w.mark()
	case w.multiSelectMode:
		w.chooses("esc, picking no more", keyEsc)
	case n < 76:
		w.chooses("s", press('s'))
	case n < 80:
		w.chooses("right", keyRight)
	case n < 84:
		w.hides()
	case n < 91:
		w.snooze()
	case n < 96:
		w.covers()
	default:
		want := w.aimed(w.frame())
		w.chooses("m", press('m'))
		if len(w.selectedSessions) > 1 || len(w.selectedSessions) == 1 && !w.IsSessionSelected(want.key) || len(w.selectedSessions) == 0 && want != (lineID{}) {
			w.failf("m marked %v, want %v", w.selectedSessions, want)
		}
	}
}

func (w *walk) filtered() bool {
	return !w.multiSelectMode && (w.sessionList.FilterState() == list.FilterApplied || w.projectList.FilterState() == list.FilterApplied)
}

func (w *walk) types() {
	if w.page == PageProjects {
		key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), keyBackspace, keyEnter, keyEnter, keyEsc}[w.IntN(7)]
		w.chooses("typed "+key.String(), key)
		return
	}
	switch key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), press(' '), keyBackspace, keyTab, keyEsc, keyDown, keyDown}[w.IntN(9)]; key {
	case keyDown:
		w.arrow()
	case keyTab:
		searching, hadMatches := w.sessionList.searching(), len(w.frame().lines) > 0
		w.chooses("tab", key)
		if handed := !w.typing(); handed != (!searching || hadMatches) {
			w.failf("tab handed the keys back %v, with matches %v", handed, hadMatches)
		}
	default:
		w.chooses("typed "+key.String(), key)
	}
}

// Changes, keys and taps at random, held to a model of the rules. No key or tap
// ever acts on what the user can't have meant, and none does nothing where the
// lists they may have been looking at agree on what it means.
func TestAListThatMovesUnderTheUser(t *testing.T) {
	seeds := []uint64{*seenSeed}
	if *seenSeed == 0 {
		seeds = make([]uint64, 12)
		for i := range seeds {
			seeds[i] = rand.Uint64()
		}
	}
	for name, page := range map[string]page{"sessions": PageSessions, "projects": PageProjects} {
		t.Run(name, func(t *testing.T) {
			tally := map[string]int{}
			for _, seed := range seeds {
				w := newWalk(t, seed, page)
				for i := range 250 {
					w.act()
					if i%25 == 0 && !w.covered() {
						w.requireDrawn(w.frame())
					}
					w.probe()
				}
				for what, n := range w.tally {
					tally[what] += n
				}
			}
			t.Logf("%v", tally)
			reached := []string{"arrows", "acted", "taps", "prompts"}
			if page == PageSessions {
				reached = append(reached, "arrows in the box", "opened from the box", "bands")
			}
			for _, what := range reached {
				if tally[what] == 0 {
					t.Errorf("no walk had any %s", what)
				}
			}
		})
	}
}
