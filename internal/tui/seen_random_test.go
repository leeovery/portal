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

var (
	seenSeed  = flag.Uint64("seen.seed", 0, "walk TestAListThatMovesUnderTheUser from this seed alone")
	seenWalks = flag.Int("seen.walks", landings, "the walks TestAListThatMovesUnderTheUser takes on each page, more if they leave out what it must cover")
)

// walk drives one page at random, holding each key and tap to the hand's rules.
type walk struct {
	*testing.T
	*rand.Rand
	*watchedPicker
	hand
	seed     uint64
	foldedIn lineID // the session a line folded, taking its highlight
	boxOn    lineID // the session, or the line, a filter began on
	head     lineID // the head of the projects as a filter began
	page     page
	sessions []Session
	projects []project.Project
	hidden   []string
	landing  []func()
	made     int
	snoozer  *snoozerStub
	restorer *restorerStub
	creator  *recordingCreator
	watch    lineID // the taken session, for as long as the watch shows it
	foots    map[string][]footKey
	trace    []string
	tally    map[string]int
}

func newWalk(t *testing.T, seed uint64, page page) *walk {
	w := &walk{snoozer: &snoozerStub{}, T: t, Rand: rand.New(rand.NewPCG(seed, 0)), seed: seed, page: page, tally: map[string]int{}, foots: map[string][]footKey{}}
	w.projects = orderedCatalog().Projects
	for range 3 + w.IntN(20) {
		if page == PageProjects {
			w.projects = append(w.projects, w.newProject())
		} else {
			w.sessions = append(w.sessions, w.newSession())
		}
	}
	w.watchedPicker = watchedListOn(t, w.landsOn, w.sessions...)
	w.restorer, w.creator = &restorerStub{}, &recordingCreator{}
	w.sessionLabeller, w.themeState.source = &recordingLabeller{}, newOpenThemeSource(themeOpenTestUnion())
	w.sessionSnoozer, w.sessionRestorer, w.sessionCreator = w.snoozer, w.restorer, w.creator
	w.sessionKiller, w.groupHider, w.history = &killerStub{}, &groupHiderStub{}, newPreviewHistory(keymapParityHistory{})
	w.sessionListMode = []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent}[w.IntN(3)]
	w.activePage = page
	w.Model = stood(resizedTo(t, asModel(t, dropCmd(w.Update(w.catalogNow()))), w.width(), 14+w.IntN(26)))
	w.hand.now = *w.watchedPicker.now
	if w.covered() {
		w.opensOn(idOf(w.highlighted()))
	}
	w.boxOn, w.head = w.sessionList.resting, idOf(w.projectList.Items()[0])
	return w
}

// landings is how many ways a walk's picker opens: on its list, on a filter that
// matches or doesn't, or, on the sessions, on each prompt, the taken one twice, since
// nothing else leads to a watch.
const landings = 7

func (w *walk) landsOn(m *Model) {
	switch w.seed % landings {
	case 4:
		m.initialFilter = "0"
		w.tally["opened on a filter"]++
	case 5:
		m.initialFilter = "zz"
		w.tally["opened on a filter nothing matches"]++
	}
	awake := slices.IndexFunc(w.sessions, func(s Session) bool { return !s.Asleep })
	if awake < 0 || w.page == PageProjects {
		return
	}
	m.sessionSnoozer, m.askedKiller = w.snoozer, &killerStub{}
	switch name := w.sessions[awake].Name; w.seed % landings {
	case 1:
		m.killAsk = name
		w.tally["opened on the kill prompt"]++
	case 2:
		w.snoozer.working = append(w.snoozer.working, name)
		m.snoozeAsk = name
		w.tally["opened on the snooze prompt"]++
	case 3, 6:
		m.takenAsk = Taken{Session: name}
		w.tally["opened on the taken screen"]++
	}
}

// width is one with the preview over the whole screen, or beside either width of
// list.
func (w *walk) width() int { return []int{73, 73, 110, 160}[w.IntN(4)] }

func (w *walk) newSession() Session {
	w.made++
	s := Session{Name: fmt.Sprintf("s%02d", w.made)}
	s.Project = []string{acmeAPI, acmeSite, lumenApp, notes, ""}[w.IntN(5)]
	w.remark(&s)
	switch w.IntN(5) {
	case 0:
		w.snoozer.working = append(w.snoozer.working, s.Name)
	case 1:
		w.snoozer.untold = append(w.snoozer.untold, s.Name)
	}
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
		f := frame{height: w.termHeight, width: w.termWidth, edge: w.termWidth, top: w.firstProjectRow(), onPage: w.projectList.Paginator.PerPage, filter: w.projectList.FilterValue(), typing: w.typing(), high: idOf(w.projectList.SelectedItem())}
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
	f := frame{from: v.from, to: v.to, height: w.termHeight, width: w.termWidth, edge: w.termWidth, top: w.firstListRow(), screenful: max(l.Height()-1, 1), filter: l.FilterValue(), typing: w.typing(), cursor: idOf(l.SelectedItem()), form: w.previewForm()}
	f.high = f.cursor
	for _, line := range lines {
		f.lines = append(f.lines, line.id)
	}
	switch {
	case f.form == previewBeside && f.width >= 150:
		f.edge = 64
	case f.form == previewBeside:
		f.edge = 46
	case f.form == previewWhole && !w.covered():
		f.edge, f.high, f.foot = 0, lineID{lineSession, w.preview.session}, w.footOf()
	}
	return f
}

// footOf reads the whole-screen preview's keys off the row that draws them, once for
// each it can be.
func (w *walk) footOf() []footKey {
	row := fmt.Sprint(w.termWidth, w.multiSelectMode, w.watchingTaken)
	if _, read := w.foots[row]; !read {
		w.foots[row] = w.readFoot()
	}
	return w.foots[row]
}

func (w *walk) readFoot() []footKey {
	rows := strings.Split(ansi.Strip(w.View().Content), "\n")
	row := strings.TrimRight(rows[len(rows)-1], " ")
	var foot []footKey
	for name, drawn := range map[string]string{"open": "⏎ open", "next": "↑↓ next session", "snooze": "z snooze", "back": "␣ back"} {
		before, _, on := strings.Cut(row, drawn)
		if !on {
			continue
		}
		from := len([]rune(before))
		k := footKey{name, from, from + len([]rune(drawn))}
		if name == "back" { // It goes on to say where to.
			k.to = len([]rune(row))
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
		titled := slices.ContainsFunc(rows, func(row string) bool {
			return strings.Contains(row, "─ preview ") && strings.Contains(row, f.high.key+" ")
		})
		if !titled || !slices.ContainsFunc(f.foot, func(k footKey) bool { return k.name == "back" }) {
			w.failf("the preview of %v is drawn, with %v\n%s", f.high, f.foot, strings.Join(rows, "\n"))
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

func (w *walk) covered() bool {
	return w.modal != modalNone || w.themePanel.open
}

func (w *walk) whole() bool { return !w.covered() && w.previewForm() == previewWhole }

func (w *walk) typing() bool {
	if w.page == PageProjects {
		return w.projectList.SettingFilter()
	}
	return w.sessionList.SettingFilter()
}

// lands is msg changing the list, as none of the user's doing.
func (w *walk) lands(msg tea.Msg) {
	was, prompt := w.frame(), w.modal
	w.send(msg)
	is := w.frame()
	if w.modal == modalTaken && prompt != modalTaken {
		w.noteFold(was, is)
		seen := was.cursor
		if w.last != nil {
			seen = w.last.cursor
		}
		w.closedWatch(is, seen)
		w.cameUp()
		w.tally["watches closed by the list"]++
		return
	}
	if w.watch == (lineID{}) || w.covered() {
		w.requireKept(was, is)
	} else if is.high != w.watch || is.form != previewWhole {
		w.failf("the watch of %v turned to %v by itself", w.watch, is.high)
	}
	w.noteFold(was, is)
	w.changed(was, is)
}

// closedWatch notes the prompt of the session taken up in the place of its watch:
// what was highlighted is that session's line, or seen where it has none.
func (w *walk) closedWatch(is frame, seen lineID) {
	line := w.sessionList.lineOf(lineID{lineSession, w.takenSession.Name})
	w.opensOn(cmp.Or(line, seen))
	w.aimAt(w.last.high)
	w.watch = lineID{}
}

// requireKept holds a change to leaving the highlight on its line, wherever that
// now is.
func (w *walk) requireKept(was, is frame) {
	w.Helper()
	if was.high == is.high || w.typing() && is.filter != "" {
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
	listed := slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == was.high.key })
	folds := func(id lineID) bool { return id.kind == lineGroup || id.kind == lineAsleep }
	switch {
	case !folds(is.high):
		w.foldedIn = lineID{}
	case was.high.kind == lineSession && listed: // One that has gone left only a neighbour.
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
	for len(w.sessions) < 2 {
		w.sessions = append(w.sessions, w.newSession())
	}
	for range 1 + w.IntN(3) {
		i := w.IntN(len(w.sessions))
		switch w.IntN(4) {
		case 0:
			w.sessions = append(w.sessions, w.newSession())
		case 1:
			if len(w.sessions) > 1 {
				w.sessions = slices.Delete(w.sessions, i, i+1)
			}
		default:
			w.remark(&w.sessions[i])
		}
	}
	w.say("the sessions change, to %d", len(w.sessions))
	w.lands(SessionsMsg{Sessions: slices.Clone(w.sessions)})
}

// ends is the taken session ending while its watch is up, and maybe a neighbour.
func (w *walk) ends() {
	w.sessions = without(w.sessions, w.takenSession.Name)
	if len(w.sessions) > 2 && w.IntN(2) == 0 {
		w.sessions = without(w.sessions, w.frame().cursor.key)
	}
	w.say("the taken session ends, leaving %d", len(w.sessions))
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
	want := w.step(is, is.high, by)
	w.foldedIn = lineID{}
	w.say("arrow %d from %v, to %v", by, is.high, want)
	w.send(walkKeys[by])
	if got := w.frame().high; got != want {
		w.failf("the arrow went to %v, want %v", got, want)
	}
	w.stepped(is)
	w.tally["arrows"]++
}

// stepped notes an arrow, or a tap for one, on the list is.
func (w *walk) stepped(is frame) {
	now := w.frame()
	w.viewed(is, now)
	if !w.watchingTaken {
		return
	}
	w.watch = lineID{}
	if taken := w.takenSession.Name; now.high.key == taken {
		w.watch = now.high
	} else {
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
	case !w.heard():
		w.probeDeaf(is)
		return
	case w.multiSelectMode && !w.whole() || w.covered() || w.snoozing[is.high.key]:
		return // One going to sleep is not opened.
	case !w.typing():
		w.probeKeys(is)
	}
	w.probeTap(is)
}

// probeDeaf holds every key to doing nothing as a screen has come up by itself.
func (w *walk) probeDeaf(is frame) {
	for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keySpace, keyDown, press('q'), press('k'), press('x')} {
		m, cmd := pressKeys(w.Model, key)
		if m.Selected() != "" || quits(cmd) || m.modal != w.modal || m.activePage != w.activePage || m.previewForm() != is.form || idOf(m.sessionList.SelectedItem()) != is.cursor {
			w.failf("%s did something, pressed as the screen came up by itself", key)
		}
	}
	w.tally["deaf"]++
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
	switch {
	case want != lineID{}:
		w.tally["acted"]++
		if is.form == previewWhole {
			w.tally["acted over the whole screen"]++
		}
		// Each of a run of arrows is read from the oldest picture there is, which may
		// lapse between two, and the run then ends where neither has it.
		switch {
		case w.aimedAt(is):
		case w.mixed:
			w.tally["between two pictures"]++
		default:
			w.failf("Enter acts on %v, highlighted in no list the user may have seen", want)
		}
	case !w.resting() || !w.agreed(is):
	case w.kept:
		// An arrow is judged from the highlight as it stands, and ends no rest. So
		// several can come, in each list by its own way, to the one line, and leave the
		// keys resting.
		w.tally["rested on the line meant"]++
	default:
		w.failf("Enter did nothing, though every list has %v highlighted", is.high)
	}
}

// somewhere is a place on the screen, on the preview's footer as often as not.
func (w *walk) somewhere(is frame) (x, y int) {
	switch {
	case len(is.foot) > 0 && w.IntN(4) > 0:
		k := is.foot[w.IntN(len(is.foot))]
		return k.from + w.IntN(k.to-k.from), is.height - 1
	case w.IntN(4) == 0:
		return w.IntN(is.width), w.IntN(is.height)
	}
	return pointerX, w.IntN(is.height)
}

func (w *walk) probeTap(is frame) {
	x, y := w.somewhere(is)
	meant, agreed := w.tapped(is, x, y)
	want := lineID{}
	switch {
	case meant.key == "" && is.has(meant.id), meant.key == "open" && is.form == previewWhole && meant.id == is.high:
		want = meant.id
	case meant.key != "" && meant.key != "open":
		return // finger taps those.
	}
	if w.snoozing[want.key] {
		return
	}
	updated, cmd := w.tap(x, y)
	if got := w.opened(updated, cmd); got != want {
		w.failf("a tap at %d, %d, meant for %v, opened %v, want %v", x, y, meant, got, want)
	}
	if want != (lineID{}) {
		w.tally["taps"]++
	} else if there := is.on(x, y).id.kind; agreed && (there == lineSession || there == lineProject) {
		w.failf("the tap at %d, %d did nothing, though every screen has %v there", x, y, is.on(x, y))
	}
}

func (w *walk) tap(x, y int) (Model, tea.Cmd) {
	m, _ := pointerUpdate(w.T, w.Model, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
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
	w.say("and up, on %v", is.high)
	up := tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	going := w.snoozing[is.high.key] && meant.key != "next"
	switch {
	case w.whole() && meant.key == "back":
		w.shuts(up)
		return
	case !w.whole() || meant.key == "" || meant.id != is.high || going:
		w.snoozer.asked = nil
		w.send(up)
		if got := w.frame(); got.high != is.high || got.form != is.form || w.Selected() != "" || len(w.snoozer.asked) > 0 {
			w.failf("the tap meant for %v acted, over %v", meant, is.high)
		}
		return
	}
	w.tally["fingers"]++
	switch meant.key {
	case "open": // On a copy, as an open leaves the picker.
		m, cmd := pointerUpdate(w.T, w.Model, up)
		if got := w.opened(m, cmd); got != meant.id {
			w.failf("the tap opened %v, want %v", got, meant.id)
		}
		w.tapPress = nil
	case "next":
		want := w.step(is, is.high, sessionBelow)
		w.send(up)
		if got := w.frame().high; got != want {
			w.failf("the tap went on to %v, want %v", got, want)
		}
		w.stepped(is)
	case "snooze":
		w.put(meant.id)
		w.snoozes(is, meant.id, up)
	}
}

// shuts is a key or a tap that closes the preview over the whole screen: to the
// list, or to the prompt its watch was opened from.
func (w *walk) shuts(by tea.Msg) {
	was, watched := w.frame(), w.watchingTaken
	w.send(by)
	is := w.frame()
	w.say("the preview shut, on %v", is.high)
	if w.covered() != watched || is.form == previewWhole {
		w.failf("it shut on modal %v, watching %v", w.modal, watched)
	}
	if watched {
		w.forget()
		w.closedWatch(is, is.cursor)
		return
	}
	if is.high != was.high {
		w.failf("the preview of %v shut on %v", was.high, is.high)
	}
	w.chose(was, is, lineID{})
}

// toggles opens or shuts the preview from the list.
func (w *walk) toggles() {
	was := w.frame()
	w.say("␣ on %v", was.high)
	w.send(keySpace)
	is := w.frame()
	if is.high != was.high {
		w.failf("␣ on %v went to %v", was.high, is.high)
	}
	w.chose(was, is, lineID{})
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
	w.viewed(is, w.frame())
	w.put(id)
	w.foldedIn = lineID{}
	w.tally["marks"]++
}

// chooses is a key of the user's that may give them another list.
func (w *walk) chooses(name string, key tea.KeyPressMsg) {
	was := w.frame()
	w.say("%s", name)
	if name == "/" {
		w.boxOn = cmp.Or(w.foldedIn, was.high)
	}
	if w.page == PageProjects && w.projectList.FilterState() == list.Unfiltered {
		w.head = idOf(w.projectList.Items()[0])
	}
	w.send(key)
	is := w.frame()
	w.chose(was, is, w.back(is))
	if was.filter != "" && is.filter == "" && was.typing {
		was.high = w.boxOn // An emptied box puts the highlight back.
	}
	w.noteFold(was, is)
}

// back is where the box goes back to on the list as it is, none where that has gone.
func (w *walk) back(is frame) lineID {
	if w.page == PageProjects {
		return w.head
	}
	folded := is.high.kind == lineGroup || is.high.kind == lineAsleep
	if folded && slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == w.boxOn.key }) {
		return is.high
	}
	return w.boxOn
}

// snooze presses z, which asks first of a session at work, or that nothing can
// tell of.
func (w *walk) snooze() {
	is := w.frame()
	want := w.aimed(is)
	w.say("z on %v, for %v", is.high, want)
	w.snoozes(is, want, press('z'))
}

// snoozes is by snoozing want, or asking of it, but leaving one asleep, or on its
// way there, as it is.
func (w *walk) snoozes(is frame, want lineID, by tea.Msg) {
	if w.asleep(want.key) || w.snoozing[want.key] {
		want = lineID{}
	}
	w.snoozer.asked = nil
	w.send(by)
	if w.modal == modalSnooze {
		if w.pendingSnooze.Name != want.key {
			w.failf("z asks of %q, want %q", w.pendingSnooze.Name, want.key)
		}
		w.covers(is)
		w.tally["asked"]++
		return
	}
	w.snoozed(is, want)
}

func (w *walk) asleep(name string) bool {
	return slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == name && s.Asleep })
}

// snoozed holds the key just pressed on the list is to having snoozed want, none
// for nothing, and stepped on.
func (w *walk) snoozed(is frame, want lineID) {
	if got := strings.Join(w.snoozer.asked, " "); got != want.key {
		w.failf("it snoozed %q, want %q", got, want.key)
	}
	if want == (lineID{}) {
		return
	}
	to := is.high
	if to == want {
		to = w.step(is, is.high, pastSnoozed)
	}
	if w.frame().high != to {
		w.failf("the snooze went on to %v, want %v", w.frame().high, to)
	}
	w.viewed(is, w.frame())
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
		group := groupOf(w.highlighted())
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

// opens puts a prompt, help or the theme panel over the list.
func (w *walk) opens() {
	key := []tea.KeyPressMsg{press('?'), press('t'), press('k'), press('d'), press('r'), press('r')}[w.IntN(6)]
	w.puts(key)
}

func (w *walk) helps() { w.puts(press('?')) }

func (w *walk) puts(key tea.KeyPressMsg) {
	is := w.frame()
	w.say("%s over the list, on %v", key.String(), is.high)
	w.send(key)
	if !w.covered() {
		w.chose(is, w.frame(), lineID{})
		return
	}
	w.covers(is)
	w.tally["covers"]++
}

// closes answers what is over the list, or leaves it, for a taken session's watch
// maybe. The esc of a prompt the picker opened on leaves for the session, so another key does.
func (w *walk) closes() {
	is, yes := w.frame(), w.IntN(2) == 0
	switch {
	case w.modal == modalTaken && !w.takenEnded && (yes || w.tally["watched"] < 2):
		w.watch = lineID{lineSession, w.takenSession.Name}
		w.send(keySpace)
		w.say("the taken session watched")
		w.tally["watched"]++
		if now := w.frame(); now.high != w.watch || !w.whole() {
			w.failf("the watch of %v shows %v", w.watch, now.high)
		}
		w.last = nil
		w.forget()
		w.aimAt(w.watch)
		return
	case w.modal == modalSnooze && (yes || w.snoozeFromInside):
		w.say("y, on %v", is.high)
		w.snoozer.asked = nil
		pending := lineID{lineSession, w.pendingSnooze.Name}
		w.send(press('y'))
		w.uncovers(is)
		w.snoozed(is, pending)
		return
	case w.modal == modalRename && yes:
		w.confirmRename()
		w.uncovers(is)
		w.forget()
		return
	case w.modal == modalKillConfirm && yes:
		w.confirmKill()
	case w.modal == modalDeleteProject && yes:
		w.confirmDelete()
	case w.killFromInside:
		w.send(press('d'))
	default:
		w.send(keyEsc)
	}
	w.uncovers(is)
	w.say("and closed, on %v", w.frame().high)
}

func (w *walk) confirmRename() {
	name := w.renameTarget.Name
	w.send(keyEnter)
	w.tally["renames"]++
	w.landing = append(w.landing, func() {
		w.sessions = slices.Clone(w.sessions)
		for i := range w.sessions {
			if w.sessions[i].Name == name {
				w.sessions[i].Label = "renamed " + name
			}
		}
		w.say("%s is renamed", name)
		w.lands(SessionsMsg{Sessions: slices.Clone(w.sessions)})
	})
}

func (w *walk) confirmKill() {
	name := w.pendingKill.Name
	w.send(press('y'))
	w.landing = append(w.landing, func() {
		w.sessions = without(w.sessions, name)
		w.say("%s is killed", name)
		w.lands(SessionsMsg{Sessions: slices.Clone(w.sessions)})
	})
}

func (w *walk) confirmDelete() {
	path := w.pendingDeletePath
	w.send(press('y'))
	w.landing = append(w.landing, func() {
		w.projects = slices.DeleteFunc(slices.Clone(w.projects), func(p project.Project) bool { return p.Path == path })
		w.say("%s is deleted", path)
		w.lands(w.catalogNow())
	})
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
	case !w.heard():
	case w.covered():
		if n < 80 {
			w.closes()
		}
	case w.whole():
		switch {
		case n < 58:
			w.arrow()
		case n < 74:
			w.finger()
		case n < 86 && w.watchingTaken:
			w.ends()
		case n < 86 && !w.multiSelectMode:
			w.snooze()
		case n < 90:
			w.helps()
		default:
			w.shuts([]tea.Msg{keySpace, keyEsc}[w.IntN(2)])
		}
	case w.typing():
		w.types()
	case n < 62:
		w.arrow()
	case n < 66:
		w.chooses("/", keySlash)
	case w.filtered() && n < 72:
		w.chooses("esc, the filter cleared", keyEsc)
	case w.page == PageProjects:
		if n < 88 {
			w.opens()
		}
	case w.multiSelectMode && n < 96:
		w.mark()
	case w.multiSelectMode:
		w.chooses("esc, picking no more", keyEsc)
	case n < 68:
		w.chooses("s", press('s'))
	case n < 70:
		w.chooses("right", keyRight)
	case n < 73:
		w.toggles()
	case n < 75:
		w.hides()
	case n < 86:
		w.snooze()
	case n < 95:
		w.opens()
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

// mustCover is what the walks on each page must have done, or the rules went
// untried.
var mustCover = map[page][]string{
	PageSessions: {
		"arrows", "acted", "taps", "covers", "marks", "snoozes", "asked", "renames",
		"previews", "acted over the whole screen", "fingers", "watched", "steps off a watch", "watches closed by the list", "deaf",
		"opened on the kill prompt", "opened on the snooze prompt", "opened on the taken screen",
		"opened on a filter", "opened on a filter nothing matches",
	},
	PageProjects: {"arrows", "acted", "taps", "covers", "opened on a filter", "opened on a filter nothing matches"},
}

// Changes, keys and taps at random, held to a model of the rules. No key or tap
// ever acts on what the user can't have meant, and none does nothing where the
// lists they may have been looking at agree on what it means.
func TestAListThatMovesUnderTheUser(t *testing.T) {
	const enough = 200
	for name, page := range map[string]page{"sessions": PageSessions, "projects": PageProjects} {
		t.Run(name, func(t *testing.T) {
			if *seenSeed != 0 {
				newWalk(t, *seenSeed, page).walk()
				return
			}
			tally := map[string]int{}
			covered := func() bool {
				return !slices.ContainsFunc(mustCover[page], func(what string) bool { return tally[what] == 0 })
			}
			for i := 0; i < *seenWalks || !covered() && i < enough; i++ {
				w := newWalk(t, rand.Uint64N(1<<60)*landings+uint64(i%landings), page)
				w.walk()
				for what, n := range w.tally {
					tally[what] += n
				}
			}
			t.Logf("%v", tally)
			if !covered() {
				t.Errorf("%d walks left out some of %q", enough, mustCover[page])
			}
		})
	}
}

func (w *walk) walk() {
	for i := range 150 {
		w.act()
		if i%25 == 0 && !w.covered() {
			w.requireDrawn(w.frame())
		}
		w.probe()
	}
}
