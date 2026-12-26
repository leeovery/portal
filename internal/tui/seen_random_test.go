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
	seenWalks = flag.Int("seen.walks", 6, "the walks TestAListThatMovesUnderTheUser takes on each page, more if they leave out what it must cover")
)

// walk drives one page at random, holding each key and tap to the hand's rules.
type walk struct {
	*testing.T
	*rand.Rand
	*watchedPicker
	hand
	seed     uint64
	foldedIn lineID // the session a line folded, taking its highlight
	boxOn    lineID // what a filter began on
	chosen   lineID // the last match an arrow in its box stepped to, none for none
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
	w := &walk{snoozer: &snoozerStub{}, T: t, Rand: rand.New(rand.NewPCG(seed, 0)), seed: seed, page: page, tally: map[string]int{}}
	w.projects = orderedCatalog().Projects
	for range 3 + w.IntN(20) {
		if page == PageProjects {
			w.projects = append(w.projects, w.newProject())
		} else {
			w.sessions = append(w.sessions, w.newSession())
		}
	}
	w.stop = restartedAt(testNow.Add(-time.Hour))
	w.watchedPicker = watchedListOn(t, w.landsOn, w.sessions...)
	w.restorer, w.creator = &restorerStub{}, &recordingCreator{}
	w.sessionLabeller, w.themeState.source = &recordingLabeller{}, newOpenThemeSource(themeOpenTestUnion())
	w.sessionSnoozer, w.sessionRestorer, w.sessionCreator = w.snoozer, w.restorer, w.creator
	w.sessionKiller, w.groupHider, w.history = &killerStub{}, &groupHiderStub{}, newPreviewHistory(keymapParityHistory{})
	w.sessionListMode = []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent}[w.IntN(3)]
	w.activePage = page
	was := w.frame()
	w.Model = asModel(t, dropCmd(w.Update(w.listing())))
	w.Model = stood(resizedTo(t, asModel(t, dropCmd(w.Update(w.catalogNow()))), 110, 14+w.IntN(26)))
	w.hand.now = *w.watchedPicker.now
	w.noteFold(was, w.frame())
	if w.covered() {
		w.opensOn(idOf(w.highlighted()))
	}
	w.boxOn = w.sessionList.began
	if page == PageProjects {
		w.boxOn = idOf(w.projectList.Items()[0])
	}
	return w
}

// landings is how many ways a walk's picker opens: on its list, on a filter that
// matches or doesn't, or, on the sessions, on each prompt.
const landings = 6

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
	case 3:
		m.takenAsk = Taken{Session: name}
		w.tally["opened on the taken screen"]++
	}
}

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
		f := frame{height: w.termHeight, top: w.firstProjectRow(), onPage: w.projectList.Paginator.PerPage, filter: w.projectList.FilterValue(), typing: w.typing(), high: idOf(w.projectList.SelectedItem())}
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
	f := frame{from: v.from, to: v.to, height: w.termHeight, top: w.firstListRow(), screenful: max(l.Height()-1, 1), filter: l.query(), typing: w.typing(), high: idOf(l.SelectedItem())}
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

func (w *walk) covered() bool {
	return w.modal != modalNone || w.activePage == pagePreview || w.themePanel.open
}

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
	w.changed(was, is)
	w.noteTaken()
}

// noteTaken notes the taken screen up, its own session the one it covered.
func (w *walk) noteTaken() {
	if w.modal == modalTaken {
		w.last.high = lineID{lineSession, w.takenSession.Name}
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
	folds := func(id lineID) bool { return id.kind == lineGroup || id.kind == lineAsleep }
	switch {
	case !folds(is.high):
		w.foldedIn = lineID{}
	case was.high.kind == lineSession:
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
		switch w.IntN(5) {
		case 0:
			w.sessions = append(w.sessions, w.newSession())
		case 1:
			if len(w.sessions) > 1 {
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

// answers is Esc on the band that tells of the stop.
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
	want := w.step(is, is.high, by)
	w.foldedIn = lineID{}
	w.say("arrow %d from %v, to %v", by, is.high, want)
	w.send(walkKeys[by])
	if got := w.frame().high; got != want {
		w.failf("the arrow went to %v, want %v", got, want)
	}
	w.viewed(is, w.frame())
	if is.typing {
		w.chosen = cmp.Or(want, w.chosen)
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
			// Each of a run of arrows is read from the oldest picture there is, which
			// may lapse between two, and the run then ends where neither has it.
			switch {
			case w.aimedAt(is):
			case w.mixed:
				w.tally["between two pictures"]++
			default:
				w.failf("Enter acts on %v, highlighted in no list the user may have seen", want)
			}
		} else if w.resting() && w.agreed(is) {
			// An arrow is judged from the highlight as it stands, and ends no rest
			// while a picture is remembered. So several can come, in each list by its
			// own way, to the one line, and leave the keys resting.
			if w.kept {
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
	w.viewed(is, w.frame())
	w.put(id)
	w.foldedIn = lineID{}
	w.tally["marks"]++
}

// chooses is a key of the user's that may give them another list.
func (w *walk) chooses(name string, key tea.KeyPressMsg) {
	was := w.frame()
	w.say("%s", name)
	switch {
	case w.page == PageProjects:
		if w.projectList.FilterState() == list.Unfiltered {
			w.boxOn = was.lines[0]
		}
	case name != "/":
	case w.sessionList.FilterState() == list.Unfiltered:
		w.boxOn, w.chosen = cmp.Or(w.foldedIn, was.high), lineID{}
	default:
		w.chosen = was.high
	}
	w.send(key)
	is := w.frame()
	if w.page == PageSessions && was.typing && !is.typing {
		w.forget()
	}
	if !takenAway(was, is) {
		w.chose(was, is, is.high)
		w.noteFold(was, is)
		return
	}
	left := w.chosen
	if !was.typing {
		left = was.high
		w.tally["filters cleared"]++
	}
	from := left
	if w.lineOf(is, left) == (lineID{}) {
		from = w.boxOn
	}
	to := w.lineOf(is, from)
	if w.page == PageProjects && was.typing {
		to = is.lines[0]
	}
	if to != (lineID{}) && is.high != to {
		w.failf("the filter taken away, the highlight went to %v, want %v", is.high, to)
	}
	awake := cmp.Or(left, w.lineOf(is, w.boxOn), w.boxOn)
	if left != (lineID{}) && is.high != left {
		w.tally["left the match"]++
	}
	w.chose(was, is, awake)
	was.high = from
	w.noteFold(was, is)
}

// lineOf is the line of is that id is on or has folded into, none where it has gone
// or is in a hidden group.
func (w *walk) lineOf(is frame, id lineID) lineID {
	if is.has(id) {
		return id
	}
	if i := slices.IndexFunc(w.sessionList.all, func(row SessionItem) bool { return row.lineID() == id }); i >= 0 {
		row := w.sessionList.all[i]
		for _, kind := range []lineKind{lineAsleep, lineGroup} {
			into := lineID{kind, foldKey(row.Place.Group)}
			if is.has(into) && (kind == lineGroup || row.Session.Asleep) {
				return into
			}
		}
	}
	return lineID{}
}

// snooze presses z, which asks first of a session at work, or that nothing can
// tell of.
func (w *walk) snooze() {
	is := w.frame()
	want := w.aimed(is)
	if w.asleep(want.key) || w.snoozing[want.key] {
		want = lineID{}
	}
	w.say("z on %v, for %v", is.high, want)
	w.snoozer.asked = nil
	w.send(press('z'))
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

// opens puts a prompt, help, the theme panel or the preview over the list.
func (w *walk) opens() {
	is := w.frame()
	key := []tea.KeyPressMsg{press('?'), press('t'), press('k'), press('d'), press('r'), press('r'), keySpace}[w.IntN(7)]
	w.say("%s over the list, on %v", key.String(), is.high)
	w.send(key)
	if !w.covered() {
		w.chose(is, w.frame(), lineID{})
		return
	}
	w.covers(is)
	w.tally["covers"]++
}

// closes answers what is over the list, or leaves it, or steps the preview on. The
// esc of a prompt the picker opened on leaves for the session, so another key does.
func (w *walk) closes() {
	is, yes := w.frame(), w.IntN(2) == 0
	switch {
	case w.modal == modalTaken && !w.takenEnded && (yes || w.tally["watched"] == 0):
		w.send(keySpace)
		w.say("the taken session watched")
		w.tally["watched"]++
		return
	case w.activePage == pagePreview && yes:
		w.send(previewStepSessionMsg{delta: 1 - 2*w.IntN(2)})
		w.last.high = lineID{lineSession, w.preview.session}
		w.put(w.last.high)
		w.say("the preview goes on to %v", w.last.high)
		return
	case w.activePage == pagePreview:
		w.send(previewDismissedMsg{})
		if w.covered() {
			w.noteTaken()
			return
		}
		w.noteFold(*w.last, w.frame())
		is = w.frame()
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
		w.lands(w.listing())
	})
}

func (w *walk) confirmKill() {
	name := w.pendingKill.Name
	w.send(press('y'))
	w.landing = append(w.landing, func() {
		w.sessions = without(w.sessions, name)
		w.say("%s is killed", name)
		w.lands(w.listing())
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
		w.lands(tea.WindowSizeMsg{Width: 110, Height: 14 + w.IntN(26)})
	case len(w.landing) > 0 && n < 40:
		land := w.landing[0]
		w.landing = w.landing[1:]
		land()
	case w.covered():
		if n < 80 {
			w.closes()
		}
	case w.typing():
		w.types()
	case w.tellsOfStop() && n < 45:
		w.answers()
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
	case n < 69:
		w.chooses("s", press('s'))
	case n < 72:
		w.chooses("right", keyRight)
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
	if w.page == PageProjects {
		key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), keyBackspace, keyEnter, keyEnter, keyEsc}[w.IntN(7)]
		w.chooses("typed "+key.String(), key)
		return
	}
	switch key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), press(' '), press('?'), keyBackspace, keyTab, keyEsc, keyDown, keyDown}[w.IntN(10)]; key {
	case press('?'):
		is := w.frame()
		w.say("help over the box")
		w.send(key)
		w.covers(is)
		w.tally["help over the box"]++
	case keyDown:
		w.arrow()
	case keyTab:
		is := w.frame()
		hands := is.filter == "" || len(is.lines) > 0
		w.chooses("tab", key)
		if handed := !w.typing(); handed != hands {
			w.failf("tab handed the keys back %v, want %v", handed, hands)
		}
	default:
		w.chooses("typed "+key.String(), key)
	}
}

// mustCover is what the walks on each page must have done, or the rules went
// untried.
var mustCover = map[page][]string{
	PageSessions: {
		"arrows", "acted", "taps", "covers", "marks", "snoozes", "asked", "renames", "watched",
		"opened on the kill prompt", "opened on the snooze prompt", "opened on the taken screen",
		"opened on a filter", "opened on a filter nothing matches",
		"arrows in the box", "opened from the box", "help over the box", "bands",
		"filters cleared", "left the match",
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
