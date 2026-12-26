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
// from up to to being on screen, the first on the row top, and the list up to the
// column edge. high is what the keys act on: the line highlighted, or the session
// that a preview over the whole screen shows in the list's place.
type frame struct {
	lines             []lineID
	from, to, top     int
	edge              int
	screenful, onPage int
	cursor, high      lineID
	filter            string
	typing            bool
	form              previewForm
	// foot is the keys the whole-screen preview's last row names, on footRow.
	foot    []footKey
	footRow int
}

// footKey is a key drawn in cells from from up to to.
type footKey struct {
	name     string
	from, to int
}

// spot is what a place on the screen is of: a line of the list, or a key of the
// preview's footer beside the session that shows.
type spot struct {
	id  lineID
	key string
}

func (f frame) on(x, y int) spot {
	if f.form != previewWhole {
		if x >= f.edge {
			return spot{}
		}
		return spot{id: f.row(y)}
	}
	for _, k := range f.foot {
		if x >= k.from-1 && x <= k.to && (y == f.footRow || y == f.footRow-1) {
			return spot{f.high, k.name}
		}
	}
	return spot{}
}

func (f frame) row(y int) lineID {
	if i := y - f.top + f.from; f.from <= i && i < f.to {
		return f.lines[i]
	}
	return lineID{}
}

func (f frame) has(id lineID) bool { return id != lineID{} && slices.Contains(f.lines, id) }

func (f frame) samePlaces(o frame) bool {
	same := f.from == o.from && f.to == o.to && f.top == o.top && slices.Equal(f.lines, o.lines)
	same = same && f.form == o.form && f.edge == o.edge && f.footRow == o.footRow && slices.Equal(f.foot, o.foot)
	return same && (f.form != previewWhole || f.high == o.high)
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
	case sessionAbove, sessionBelow:
		way := map[move]int{sessionAbove: n - 1, sessionBelow: 1}[by]
		for i := 1; i <= n; i++ {
			if id := stops[(at+way*i)%n]; id.kind == lineSession {
				return id, true
			}
		}
		return from, true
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
	unheard  time.Time // until when a screen that came up by itself takes no key
	stepped  bool      // the rest is one an arrow began, or left standing
	behind   lineID    // what was highlighted as a prompt opened
	foldedIn lineID    // the session a line folded, taking its highlight
	boxOn    lineID    // what was highlighted as the filter's box opened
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
	if was.form == previewWhole && is.form != previewWhole {
		h.unheard = h.now.Add(moveSettle)
	}
}

// chose is a key or a tap of the user's that gave the list as it is now.
func (h *hand) chose(was, is frame) {
	switch {
	case was.filter != is.filter, !slices.Equal(was.lines, is.lines) && was.high != is.high:
		h.frames, h.older, h.dead = nil, nil, time.Time{}
	case !slices.Equal(was.lines, is.lines), was.form != is.form:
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
	if (by == sessionAbove || by == sessionBelow) && to.kind != lineSession {
		to = is.high // There is no other to show.
	}
	h.stepped = h.resting()
	return to
}

func (h *hand) stepTo(is frame, by move) lineID {
	from := is.high
	if !is.has(from) {
		from = is.cursor // A session watched whose group is hidden is on no line.
	}
	to, ok := is.after(from, by)
	if !ok {
		to = is.high
	}
	if len(h.frames) == 0 {
		h.dead, h.older = time.Time{}, nil
		return to
	}
	meant, told := h.frames[0].after(from, by)
	for _, frames := range [][]replacedFrame{h.older, h.frames} {
		for i, f := range frames {
			frames[i].aim, _ = f.after(f.aim, by)
			frames[i].aimedAt = h.now
		}
	}
	switch {
	case told && meant == to && ok:
	case told && is.has(meant) && by != pageUp && by != pageDown && (meant != from || by == pastSnoozed):
		return meant
	default:
		h.rest()
	}
	return to
}

// tapped is what a tap at x, y is meant for, there now or not, and whether every
// screen it may have been aimed at has the same there.
func (h *hand) tapped(is frame, x, y int) (p spot, agreed bool) {
	p, agreed = is.on(x, y), true
	resized := false
	for _, f := range h.frames {
		agreed = agreed && f.on(x, y) == is.on(x, y)
		resized = resized || f.resized
	}
	switch {
	case resized && !agreed:
		return spot{}, false
	case len(h.frames) > 0:
		p = h.frames[0].on(x, y)
	}
	if p.id.kind != lineSession && p.id.kind != lineProject {
		return spot{}, agreed
	}
	return p, agreed
}

// gaveWay is whether the preview over the whole screen went a moment ago by no
// key of the user's, whose keys were for that.
func (h *hand) gaveWay() bool { return h.now.Before(h.unheard) }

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
	landing  []func()
	made     int
	snoozer  *snoozerStub
	restorer *restorerStub
	creator  *recordingCreator
	foots    map[string][]footKey
	watch    lineID // the session taken, for as long as the watch is of it
	trace    []string
	tally    map[string]int
}

func newWalk(t *testing.T, seed uint64, page page) *walk {
	w := &walk{T: t, Rand: rand.New(rand.NewPCG(seed, 0)), seed: seed, page: page, tally: map[string]int{}, foots: map[string][]footKey{}}
	w.projects = orderedCatalog().Projects
	for range 3 + w.IntN(20) {
		w.sessions = append(w.sessions, w.newSession())
		if page == PageProjects {
			w.projects = append(w.projects, w.newProject())
		}
	}
	w.watchedPicker = watchedList(t, w.sessions...)
	w.snoozer, w.restorer, w.creator = &snoozerStub{}, &restorerStub{}, &recordingCreator{}
	w.sessionSnoozer, w.sessionRestorer, w.sessionCreator = w.snoozer, w.restorer, w.creator
	w.sessionKiller, w.groupHider, w.history = &killerStub{}, &groupHiderStub{}, newPreviewHistory(keymapParityHistory{})
	w.sessionListMode = []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent}[w.IntN(3)]
	w.activePage = page
	w.Model = stood(resizedTo(t, asModel(t, dropCmd(w.Update(w.catalogNow()))), w.width(), 14+w.IntN(26)))
	w.hand.now = *w.watchedPicker.now
	return w
}

// width is one with the preview over the whole screen, or beside either width of
// list.
func (w *walk) width() int { return []int{73, 110, 110, 160}[w.IntN(4)] }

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
	s.Asleep = w.IntN(5) == 0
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
		f := frame{edge: w.termWidth, cursor: idOf(w.projectList.SelectedItem()), top: w.firstProjectRow(), onPage: w.projectList.Paginator.PerPage, filter: w.projectList.FilterValue(), typing: w.typing(), high: idOf(w.projectList.SelectedItem())}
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
	high := idOf(l.SelectedItem())
	f := frame{form: w.previewForm(), edge: w.termWidth, cursor: high, from: v.from, to: v.to, top: w.firstListRow(), screenful: max(l.Height()-1, 1), filter: l.FilterValue(), typing: w.typing(), high: high}
	for _, line := range lines {
		f.lines = append(f.lines, line.id)
	}
	switch f.form {
	case previewBeside:
		f.edge = map[bool]int{false: 46, true: 64}[w.termWidth >= 150]
	case previewWhole:
		f.edge, f.high = 0, lineID{lineSession, w.preview.session}
		if !w.covered() {
			f.foot, f.footRow = w.footOf(), w.termHeight-1
		}
	}
	return f
}

// footOf reads the whole-screen preview's keys off the row that draws them, once
// for each it can be.
func (w *walk) footOf() []footKey {
	row := fmt.Sprint(w.termWidth, w.multiSelectMode, w.watchingTaken)
	if _, read := w.foots[row]; !read {
		w.foots[row] = w.readFoot()
	}
	return w.foots[row]
}

func (w *walk) readFoot() []footKey {
	rows := strings.Split(ansi.Strip(w.View().Content), "\n")
	row := []rune(rows[len(rows)-1])
	var foot []footKey
	for name, drawn := range map[string]string{"open": "⏎ open", "next": "↑↓ next session", "snooze": "z snooze", "back": "␣ back"} {
		at := strings.Index(string(row), drawn)
		if at < 0 {
			continue
		}
		from := len([]rune(string(row)[:at]))
		k := footKey{name, from, from + len([]rune(drawn))}
		if name == "back" { // To the end of what it goes back to.
			k.to = len([]rune(strings.TrimRight(string(row), " ")))
		}
		foot = append(foot, k)
	}
	slices.SortFunc(foot, func(a, b footKey) int { return a.from - b.from })
	return foot
}

// requireDrawn holds the frame to what the screen shows.
func (w *walk) requireDrawn(f frame) {
	w.Helper()
	rows := strings.Split(ansi.Strip(w.View().Content), "\n")
	if f.form == previewWhole {
		if !strings.Contains(rows[0], "preview "+f.high.key+" ") || !slices.ContainsFunc(f.foot, func(k footKey) bool { return k.name == "back" }) {
			w.failf("the preview of %v is drawn\n%s", f.high, strings.Join(rows, "\n"))
		}
		return
	}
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

func (w *walk) covered() bool { return w.modal != modalNone }

func (w *walk) whole() bool { return !w.covered() && w.previewForm() == previewWhole }

func (w *walk) typing() bool {
	if w.page == PageProjects {
		return w.projectList.SettingFilter()
	}
	return w.sessionList.SettingFilter()
}

// lands is msg changing the list, as none of the user's doing.
func (w *walk) lands(msg tea.Msg) {
	was, covered, prompt := w.frame(), w.covered(), w.modal
	w.send(msg)
	is := w.frame()
	_, resized := msg.(tea.WindowSizeMsg)
	switch {
	case w.watch == lineID{}:
		w.requireKept(was, is)
	case w.covered():
		w.watch = lineID{}
	case is.high != w.watch || is.form != previewWhole:
		w.failf("the watch of %v turned to %v by itself", w.watch, is.high)
	}
	w.noteFold(was, is)
	if !covered {
		w.changed(was, is, resized)
	}
	if w.modal == modalTaken && prompt != modalTaken {
		w.behind, w.unheard = lineID{lineSession, w.takenSession.Name}, w.hand.now.Add(moveSettle)
	}
}

// requireKept holds a change to leaving the highlight on its line, wherever that
// now is.
func (w *walk) requireKept(was, is frame) {
	w.Helper()
	if was.high == is.high || w.typing() && is.filter != "" || w.covered() {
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
		switch w.IntN(4) {
		case 0:
			w.sessions = append(w.sessions, w.newSession())
		case 1:
			if len(w.sessions) > 2 {
				w.sessions = slices.Delete(w.sessions, i, i+1)
			}
		default:
			w.remark(&w.sessions[i])
		}
	}
	w.say("the sessions change, to %d", len(w.sessions))
	w.lands(SessionsMsg{Sessions: slices.Clone(w.sessions)})
}

var walkKeys = map[move]tea.KeyPressMsg{
	sessionAbove: keyUp, sessionBelow: keyDown,
	lineUp: keyUp, lineDown: keyDown, pageUp: {Code: tea.KeyUp, Mod: tea.ModCtrl}, pageDown: pageDownKey,
}

func (w *walk) arrow() {
	by := []move{lineUp, lineDown, lineUp, lineDown, lineDown, pageUp, pageDown}[w.IntN(7)]
	is := w.frame()
	switch {
	case is.form == previewWhole:
		by = []move{sessionAbove, sessionBelow}[w.IntN(2)]
	case is.form == previewBeside && by.paged():
		by = lineDown // The keys of a page are the box's.
	}
	want := w.step(is, by)
	w.foldedIn = lineID{}
	w.say("arrow %d from %v, to %v", by, is.high, want)
	w.send(walkKeys[by])
	if got := w.frame().high; got != want {
		w.failf("the arrow went to %v, want %v", got, want)
	}
	w.steppedOff()
	w.tally["arrows"]++
}

// steppedOff ends the watch being of the session taken once another shows.
func (w *walk) steppedOff() {
	if w.watch != (lineID{}) && w.frame().high != w.watch {
		w.watch = lineID{}
		w.tally["steps off a watch"]++
	}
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
	switch msg := opened(cmd).(type) {
	case broughtBackMsg:
		return lineID{lineSession, msg.name}
	case SessionCreatedMsg:
		return lineID{lineProject, w.creator.dir}
	default:
		w.failf("an open ran %T", msg)
	}
	return lineID{}
}

// aimed is what the acting keys may act on: the highlight, if it is one they act
// on and they aren't resting.
func (w *walk) aimed(is frame) lineID {
	if w.resting() || is.high.kind != lineSession && is.high.kind != lineProject {
		return lineID{}
	}
	return is.high
}

// probe presses the acting keys and taps a place, each on a copy.
func (w *walk) probe() {
	is := w.frame()
	switch {
	case w.modal == modalTaken:
		w.probeTaken()
		return
	case w.covered() || w.snoozing[is.high.key]: // One going to sleep is not opened.
		return
	case w.gaveWay():
		w.probeNothing(is)
	case !w.typing() && (!w.multiSelectMode || is.form == previewWhole):
		w.probeKeys(is)
	}
	if !w.multiSelectMode || is.form == previewWhole {
		w.probeTap(is)
	}
}

func (w *walk) probeKeys(is frame) {
	want := w.aimed(is)
	if m, cmd := pressKeys(w.Model, keyEnter); w.opened(m, cmd) != want {
		w.failf("Enter opened %v, want %v", w.opened(m, cmd), want)
	}
	asks := want.key
	if is.form == previewWhole {
		asks = "" // It has no such key.
	}
	ends, _ := pressKeys(w.Model, press(map[page]rune{PageSessions: 'k', PageProjects: 'd'}[w.page]))
	if asked := ends.pendingKill.Name + ends.pendingDeletePath; asked != asks {
		w.failf("the kill key asked of %q, want %q", asked, asks)
	}
	w.tally["keys"]++
	if want != (lineID{}) {
		w.tally["acted"]++
		if is.form == previewWhole {
			w.tally["acted over the whole screen"]++
		}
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

// probeNothing holds every key to doing nothing just as the preview over the
// whole screen went by itself.
func (w *walk) probeNothing(is frame) {
	for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keyDown, press('k'), press('x')} {
		m, cmd := pressKeys(w.Model, key)
		if m.Selected() != "" || quits(cmd) || m.modal != modalNone || idOf(m.sessionList.SelectedItem()) != is.cursor || m.activePage != PageSessions {
			w.failf("%s, pressed as the preview went by itself, did something", key)
		}
	}
	w.tally["keys as a preview went"]++
}

// probeTaken holds the taken prompt to its session, and to hearing nothing when
// it has only now opened by itself.
func (w *walk) probeTaken() {
	m, cmd := pressKeys(w.Model, keyEnter)
	got := w.opened(m, cmdUnless(m.modal == modalNone && w.takenEnded, cmd))
	want := lineID{lineSession, w.takenSession.Name}
	if w.takenEnded || w.hand.now.Before(w.unheard) {
		want = lineID{}
	}
	if got != want {
		w.failf("Enter at the taken prompt opened %v, want %v", got, want)
	}
	if w.hand.now.Before(w.unheard) {
		for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keySpace, press('q')} {
			if m, cmd := pressKeys(w.Model, key); m.modal != modalTaken || quits(cmd) {
				w.failf("%s, pressed as the prompt opened by itself, did something", key)
			}
		}
		w.tally["keys at a prompt that opened by itself"]++
	}
}

func cmdUnless(not bool, cmd tea.Cmd) tea.Cmd {
	if not {
		return nil
	}
	return cmd
}

// somewhere is a place on the screen, on the preview's footer as often as not.
func (w *walk) somewhere(is frame) (x, y int) {
	if len(is.foot) > 0 && w.IntN(4) > 0 {
		k := is.foot[w.IntN(len(is.foot))]
		return k.from + w.IntN(k.to-k.from), is.footRow
	}
	x = pointerX
	if w.IntN(4) == 0 {
		x = w.IntN(w.termWidth)
	}
	return x, w.IntN(w.termHeight)
}

func (w *walk) probeTap(is frame) {
	x, y := w.somewhere(is)
	meant, agreed := w.tapped(is, x, y)
	want := lineID{}
	switch {
	case meant.key == "" && is.has(meant.id), meant.key == "open" && meant.id == is.high:
		want = meant.id
	case meant.key != "" && meant.key != "open":
		return // finger taps those.
	}
	if w.snoozing[want.key] {
		return
	}
	updated, cmd := w.tap(w.Model, x, y)
	got := w.opened(updated, cmd)
	if got != want {
		w.failf("a tap at %d, %d, meant for %v, opened %v, want %v", x, y, meant, got, want)
	}
	if want != (lineID{}) {
		w.tally["taps"]++
	} else if there := is.on(x, y); agreed && (there.id.kind == lineSession || there.id.kind == lineProject) {
		w.failf("the tap at %d, %d did nothing, though every screen has %v there", x, y, there)
	}
}

func (w *walk) tap(m Model, x, y int) (Model, tea.Cmd) {
	m, _ = pointerUpdate(w.T, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return pointerUpdate(w.T, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// finger taps a key of the whole-screen preview's footer, the list free to change
// while the finger is down, for however long.
func (w *walk) finger() {
	is := w.frame()
	x, y := w.somewhere(is)
	meant, _ := w.tapped(is, x, y)
	w.say("a finger down at %d, %d, for %v", x, y, meant)
	w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if w.IntN(2) == 0 {
		w.pass([]time.Duration{0, 100, 1000}[w.IntN(3)] * time.Millisecond)
		*w.watchedPicker.now = w.hand.now
		w.change()
		is = w.frame()
	}
	w.say("the finger up, on %v", is.high)
	up := tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	asked := len(w.snoozer.asked)
	switch {
	case w.whole() && meant.key == "back":
		w.closes(up)
		return
	case w.whole() && meant.key != "" && meant.id == is.high && (meant.key == "next" || !w.snoozing[is.high.key]):
	default:
		w.send(up)
		if got := w.frame(); got.high != is.high || got.form != is.form || w.Selected() != "" || len(w.snoozer.asked) != asked {
			w.failf("the tap meant for %v acted, over %v", meant, is.high)
		}
		return
	}
	w.tally["fingers"]++
	switch meant.key {
	case "open":
		m, cmd := pointerUpdate(w.T, w.Model, up)
		if got := w.opened(m, cmd); got != meant.id {
			w.failf("the tap opened %v, want %v", got, meant.id)
		}
		w.tapPress = nil
	case "next":
		w.touched(meant.id)
		want := w.step(is, sessionBelow)
		w.send(up)
		if got := w.frame().high; got != want {
			w.failf("the tap went on to %v, want %v", got, want)
		}
		w.steppedOff()
	case "snooze":
		w.touched(meant.id)
		w.snoozes(is, meant.id, up)
	}
}

// taken has another terminal take a session, whose prompt opens by itself.
func (w *walk) taken() {
	i := slices.IndexFunc(w.sessions, func(s Session) bool { return !s.Asleep && !w.snoozing[s.Name] })
	if i < 0 {
		return
	}
	name := w.sessions[i].Name
	w.say("%s is taken", name)
	was := w.frame()
	w.takenAsk = Taken{Session: name}
	w.send(SessionsMsg{Sessions: slices.Clone(w.sessions)})
	is := w.frame()
	if w.modal != modalTaken {
		w.failf("no prompt opened")
	}
	w.changed(was, is, false)
	w.foldedIn = lineID{}
	w.behind, w.unheard = lineID{lineSession, w.takenSession.Name}, w.hand.now.Add(moveSettle)
	w.tally["taken"]++
}

// closes is a key or a tap that closes the preview over the whole screen: to the
// list, or to the prompt a watch was opened from.
func (w *walk) closes(by tea.Msg) {
	was, watched := w.frame(), w.watchingTaken
	w.send(by)
	is := w.frame()
	w.say("the preview closed, on %v", is.high)
	w.watch = lineID{}
	if w.covered() != watched || is.form == previewWhole {
		w.failf("it closed on modal %v, watching %v", w.modal, watched)
	}
	if watched {
		w.behind, w.unheard = lineID{lineSession, w.takenSession.Name}, time.Time{}
		w.forget()
		if was.high != w.behind {
			w.dead = time.Time{}
		}
		return
	}
	if is.high != was.high {
		w.failf("the preview of %v closed on %v", was.high, is.high)
	}
	w.chose(was, is)
}

// toggles opens or closes the preview from the list.
func (w *walk) toggles() {
	was := w.frame()
	w.say("␣ on %v", was.high)
	w.send(keySpace)
	is := w.frame()
	if is.high != was.high {
		w.failf("␣ on %v went to %v", was.high, is.high)
	}
	w.chose(was, is)
	if is.form != was.form {
		w.tally["previews"]++
	}
}

// mark taps a row while several are being picked, the list free to change while
// the finger is down.
func (w *walk) mark() {
	y := w.IntN(w.termHeight)
	meant, _ := w.tapped(w.frame(), pointerX, y)
	id := meant.id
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
	w.say("z on %v, for %v", is.high, want)
	w.snoozes(is, want, press('z'))
}

// snoozes is by snoozing want, or nothing: one asleep, or on its way there, is
// left as it is.
func (w *walk) snoozes(is frame, want lineID, by tea.Msg) {
	if i := slices.IndexFunc(w.sessions, func(s Session) bool { return s.Name == want.key }); i >= 0 && w.sessions[i].Asleep || w.snoozing[want.key] {
		want = lineID{}
	}
	w.snoozer.asked = nil
	w.send(by)
	if got := strings.Join(w.snoozer.asked, " "); got != want.key {
		w.failf("it snoozed %q, want %q", got, want.key)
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
			w.sessions[i].Asleep = w.sessions[i].Asleep || w.sessions[i].Name == want.key
		}
		w.say("%s is asleep", want.key)
		w.lands(snoozedMsg{name: want.key, listing: SessionsMsg{Sessions: slices.Clone(w.sessions)}})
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
	key := []tea.KeyPressMsg{press('?'), press('k'), press('d')}[w.IntN(3)]
	w.say("%s over the list, on %v", key.String(), is.high)
	w.send(key)
	if w.covered() {
		w.behind, w.unheard = is.high, time.Time{}
		w.tally["prompts"]++
	}
}

func (w *walk) uncovers() {
	if w.hand.now.Before(w.unheard) {
		return
	}
	watched := w.modal == modalTaken && !w.takenEnded && w.IntN(3) > 0
	if watched {
		w.watch = lineID{lineSession, w.takenSession.Name}
		w.send(keySpace)
		w.tally["watches"]++
	} else {
		w.send(keyEsc)
	}
	is := w.frame()
	w.say("and closed, on %v", is.high)
	if watched && (is.high != w.watch || !w.whole()) {
		w.failf("the watch of %v shows %v", w.watch, is.high)
	}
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
		w.lands(tea.WindowSizeMsg{Width: w.width(), Height: 14 + w.IntN(26)})
	case len(w.landing) > 0 && n < 40:
		land := w.landing[0]
		w.landing = w.landing[1:]
		land()
	case w.covered():
		if n < 70 {
			w.uncovers()
		}
	case w.gaveWay():
	case w.whole():
		switch {
		case n < 60:
			w.arrow()
		case n < 80:
			w.finger()
		case n < 86 && !w.multiSelectMode && !w.watchingTaken:
			w.snooze()
		case n < 90:
			w.covers()
		default:
			w.closes([]tea.Msg{keySpace, keyEsc}[w.IntN(2)])
		}
	case w.typing():
		w.types()
	case n < 68:
		w.arrow()
	case n < 70:
		w.chooses("/", keySlash)
	case w.page == PageSessions && n < 73:
		w.toggles()
	case w.page == PageSessions && n < 75 && !w.multiSelectMode && !w.filtered():
		w.taken()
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
	key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), {Code: tea.KeyBackspace}, keyEnter, keyEnter, keyEsc}[w.IntN(7)]
	w.chooses("typed "+key.String(), key)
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
			wanted := map[string][]string{
				"projects": {"arrows", "acted", "taps", "prompts"},
				"sessions": {"arrows", "acted", "taps", "prompts", "previews", "acted over the whole screen", "fingers", "watches", "steps off a watch", "keys at a prompt that opened by itself"},
			}[name]
			for _, what := range wanted {
				if tally[what] == 0 && *seenSeed == 0 {
					t.Errorf("no walk had any %s", what)
				}
			}
		})
	}
}
