package tui

import (
	"cmp"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"reflect"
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
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

var (
	seenSeed  = flag.Uint64("seen.seed", 0, "walk TestAListThatMovesUnderTheUser from this seed alone")
	seenWalks = flag.Int("seen.walks", landings, "the walks TestAListThatMovesUnderTheUser takes, more if they leave out what it must cover")
)

// walk drives the picker at random, holding each key and tap to the hand's rules.
type walk struct {
	*testing.T
	*rand.Rand
	*watchedPicker
	hand
	sitting
	seed     uint64
	themeDir *countingThemeSource
	sessions []Session
	dirs     []string // where a session may be
	stored   *memoryProjects
	// stop is the sessions' last stop, as anything read now has it.
	stop Stop
	// doing is what the walk has asked of sessions, held what of it has begun, by what it
	// is, and how to have it end, and fails how many have failed.
	doing []walkAct
	// batches counts the keys that asked for something of several sessions.
	batches int
	// sawSleeping are those of the sessions last asked to be ended that the user saw asleep.
	sawSleeping []string
	hands       heldActs
	held        map[string]chan error
	fails       int
	made        int
	killed      int
	snoozer     *snoozerStub
	restorer    *restorerStub
	foots       map[string][]footKey
	headers     map[string]header
	trace       []string
	tally       map[string]int
}

// sitting is what the walk knows of the picker it is at, and of none after it.
type sitting struct {
	foldedIn lineID // the session a line folded, taking its highlight
	boxOn    lineID // what a filter began on
	chosen   lineID // the match the user last left the highlight on, none for none
	// saved counts the saves whose end is on its way or has landed.
	saved map[*underWay]bool
	// failure is the last failure on screen that is to last, by its gen, and escaped
	// what the one that has had its Esc says.
	failure uint64
	escaped string
	landing []func()
	cards   cardHand
	picks   agentHand
	only    *string // the group shown alone, nil for none
	// lookedIn are the headings of the hidden groups the user has opened, which one shown
	// again stays.
	lookedIn map[lineID]bool
	asked    string       // the group a prompt asks to delete
	gone     bool         // whether that has gone since
	stack    []modalState // the cards open, the last on top
	taken    lineID       // the line of the taken session, for as long as the watch shows it
	// signposted is the session a signpost opened for, and where what a listing has said
	// of it since, which never says who has one that runs.
	signposted string
	where      Whereabouts
	// own is whether the user's own key put that up.
	own bool
}

func newWalk(t *testing.T, seed uint64) *walk {
	w := &walk{snoozer: &snoozerStub{}, restorer: &restorerStub{}, T: t, Rand: rand.New(rand.NewPCG(seed, 0)), seed: seed, tally: map[string]int{}, foots: map[string][]footKey{}, headers: map[string]header{}, held: map[string]chan error{}, hands: heldActs{make(chan heldAct, 1000)}}
	w.stored = &memoryProjects{catalog: orderedCatalog()}
	w.themeDir = themesIn(t, t.TempDir())
	themetest.WriteWithCanvas(t, w.themeDir.Dir, "broken"+theme.FileExtension, "nonsense")
	w.dirs = []string{acmeAPI, acmeSite, lumenApp, notes, ""}
	if w.IntN(2) == 0 { // Each in a project, one group can hold them all.
		w.dirs = w.dirs[:4]
	}
	for range 3 + w.IntN(20) {
		w.sessions = append(w.sessions, w.makes())
	}
	w.stop = restartedAt(testNow.Add(-time.Hour))
	w.sits(w.landsOn)
	return w
}

// sits opens a picker, staged by landsOn before its first list is read.
func (w *walk) sits(landsOn func(*Model)) {
	t := w.T
	w.sitting, w.hand = sitting{saved: map[*underWay]bool{}, lookedIn: map[lineID]bool{}}, hand{}
	w.watchedPicker = watchedListOn(t, landsOn, w.sessions...)
	w.sessionLabeller, w.themeState.source = w.hands, w.themeDir
	w.sessionSnoozer, w.sessionRestorer, w.sessionCreator = w.snoozes(), w.wakes(), quietCreator{}
	w.projectStore, w.projectEditor, w.groupEditor, w.aliasEditor = w.stored, w.stored, w.stored, &smAliasEditor{}
	w.sessionKiller, w.history = w.hands, newPreviewHistory(keymapParityHistory{})
	w.sessionListMode = walkRound[w.IntN(len(walkRound))]
	w.Model = inPair(t, w.Model)
	WithAgents(walkAgents[:w.IntN(len(walkAgents)+1)])(&w.Model)
	was := w.frame()
	w.Model = asModel(t, dropCmd(w.Update(w.listing())))
	w.Model = stood(resizedTo(t, asModel(t, dropCmd(w.Update(w.readProjects()))), w.width(), 14+w.IntN(26)))
	w.hand.now = *w.watchedPicker.now
	if w.own { // As it was before it was stood, since its Esc is heard even then.
		w.deafen()
		w.cameUp()
	}
	if !w.modeResolved() {
		w.Model = deliver(t, w.Model, darkBg)
		w.cameUp()
	}
	w.noteFold(was, w.frame())
	switch {
	case w.cardUp() && w.modal != modalThemes:
		w.opensOn(lineID{})
		w.opensCard(modalNewSession)
		w.cards.asked(w.foldersShown())
		w.requireFolder()
	case w.signposted != "":
		w.hearsOfTaken()
		w.opensOnTaken()
	case w.covered():
		w.opensOn(idOf(w.highlighted()))
	}
	for at := len(w.doing); at < len(w.acts); at++ { // What the picker was opened to do, unasked.
		s := w.acts[at].session
		w.beganAt(at, map[fate]string{dies: "kill", sleeps: "snooze"}[w.acts[at].fate], s.Name, s.DisplayName())
	}
	w.boxOn = w.sessionList.began
}

// landings is how many ways a walk's picker opens: on its list, on a filter that
// matches or doesn't, on the card a command opens, with nothing typed in it or
// something, on the themes, none being picked, or on each prompt, the taken one twice,
// since nothing else leads to a watch, and the one a snooze from inside asks or leaves up
// twice, since it is any of several.
const landings = 12

func (w *walk) landsOn(m *Model) {
	switch w.seed % landings {
	case 4:
		m.initialFilter = []string{"0", "r"}[w.IntN(2)]
		w.tally["opened on a filter"]++
	case 5:
		m.initialFilter = "zz"
		w.tally["opened on a filter nothing matches"]++
	case 7:
		*m = m.WithCommand([]string{"make"}, "")
		w.tally["opened on the card"]++
	case 8:
		*m = m.WithCommand([]string{"make"}, "a")
		w.tally["opened on the card typed in"]++
	case 10: // The terminal says which mode it is in last of all.
		m.themeState.nomination = testBuiltinPair(w.T)
		m.themeState.gate = newNominationGate(m.themeState.nomination)
		m.armAppearanceDetection()
		m.themeState.persister, m.themeState.source = &storedThemes{path: filepath.Join(w.TempDir(), "config.json")}, w.themeDir
		w.tally["opened on the themes"]++
	}
	awake := slices.IndexFunc(w.sessions, func(s Session) bool { return !s.notRunning() })
	if awake < 0 {
		return
	}
	m.sessionSnoozer, m.sessionKiller = w.snoozes(), w.hands
	switch name := w.sessions[awake].Name; w.seed % landings {
	case 1:
		m.sessionAsk = SessionAsk{Session: name, Kill: true}
		if w.IntN(2) == 0 {
			w.tally["opened killing a session"]++
			break
		}
		w.snoozer.working = append(w.snoozer.working, name)
		w.tally["opened on the kill prompt"]++
	case 2, 11:
		ended := slices.IndexFunc(w.sessions, Session.notRunning)
		switch {
		case ended >= 0 && w.IntN(4) == 0: // Since the key was pressed.
			name = w.sessions[ended].Name
			w.onOwnSignpost(name, Elsewhere)
			w.tally["opened to snooze one that had ended"]++
		case !w.atWork(name) && w.IntN(3) > 0:
			w.onOwnSignpost(name, Snoozing)
			w.tally["opened snoozing a session"]++
		default:
			w.snoozer.working = append(w.snoozer.working, name)
			w.tally["opened on the snooze prompt"]++
		}
		m.sessionAsk = SessionAsk{Session: name}
	case 9:
		m.left = name
		w.tally["opened on the session left"]++
	case 3, 6:
		if killed := slices.IndexFunc(w.sessions, Session.killed); killed >= 0 && w.IntN(3) == 0 {
			w.signposted, w.where = w.sessions[killed].Name, Killed
			m.signpostAsk = Signpost{Session: w.signposted, Where: Killed}
			w.tally["opened on the killed screen"]++
			return
		}
		w.signposted = name
		m.signpostAsk = Signpost{Session: name}
		w.tally["opened on the taken screen"]++
	}
}

func (w *walk) snoozes() heldSnoozer { return heldSnoozer{w.snoozer, w.hands} }
func (w *walk) wakes() heldRestorer  { return heldRestorer{w.restorer, w.hands} }

// width is one with the preview over the whole screen, or beside either width of
// list.
func (w *walk) width() int { return []int{73, 73, 110, 160}[w.IntN(4)] }

func (w *walk) makes() Session {
	w.made++
	s := Session{Name: fmt.Sprintf("s%02d", w.made)}
	s.Project = w.dirs[w.IntN(len(w.dirs))]
	w.remark(&s)
	if w.IntN(3) == 0 {
		s.Label = "renamed " + s.Name
	}
	switch w.IntN(5) {
	case 0:
		w.snoozer.working = append(w.snoozer.working, s.Name)
	case 1:
		w.snoozer.untold = append(w.snoozer.untold, s.Name)
	}
	if w.IntN(8) == 0 {
		w.kills(&s)
	}
	return s
}

func (w *walk) remark(s *Session) {
	s.Killed = time.Time{} // Brought back, where it was.
	marks := []agents.Mark{agents.Asking, agents.Waiting, agents.Working, agents.Unheard, agents.Shell}
	s.Doing = agents.Doing{Mark: marks[w.IntN(len(marks))], Since: testNow.Add(-time.Duration(w.IntN(600)) * time.Minute)}
	s.Asleep = w.IntN(4) == 0
	s.Snoozed = s.Asleep && w.IntN(2) == 0
}

func (w *walk) listing() SessionsMsg {
	return SessionsMsg{Sessions: slices.Clone(w.sessions), Stop: w.stop}
}

func (w *walk) say(format string, args ...any) {
	w.trace = append(w.trace, fmt.Sprintf("%6dms ", w.hand.now.Sub(testNow).Milliseconds())+fmt.Sprintf(format, args...))
}

func (w *walk) failf(format string, args ...any) {
	w.Helper()
	w.Fatalf("%s\nreplay with -seen.seed=%d\n%s", fmt.Sprintf(format, args...), w.seed, strings.Join(w.trace[max(len(w.trace)-20, 0):], "\n"))
}

func (w *walk) frame() frame {
	l := w.sessionList
	lines := l.lines()
	v := l.view(lines)
	f := frame{from: v.from, to: v.to, height: w.termHeight, width: w.termWidth, edge: w.termWidth, top: w.firstListRow(), screenful: max(l.Height()-1, 1), filter: l.query(), typing: w.typing(), cursor: idOf(l.SelectedItem()), form: w.previewForm()}
	f.high, f.headings = f.cursor, map[lineID]stands{}
	for _, line := range lines {
		f.lines = append(f.lines, line.id)
		if line.heading() {
			f.headings[line.id] = w.stand(line.id)
		}
		if line.id.kind == lineSession && w.rowOf(line.id.key).Asleep {
			f.asleep = append(f.asleep, line.id.key)
		}
	}
	switch {
	case f.form == previewBeside && f.width >= 150:
		f.edge = 64
	case f.form == previewBeside:
		f.edge = 46
	case f.form == previewWhole:
		f.edge, f.foot = 0, w.footOf()
		switch watched := w.taken != (lineID{}); {
		case w.where == Snoozing && (w.covered() && watched || !w.covered() && w.watchesSignposted()):
			f.high = w.watchedLine()
		case !w.covered():
			f.high = w.lineCalled(w.preview.session)
		case watched: // Under help the watch is of its session still.
			f.high = w.lineCalled(w.taken.key)
		}
	}
	if f.form != previewWhole {
		h := w.headerOf()
		f.orders, f.head = h.orders, h.row
	}
	return f
}

// header is the orders the list's header names, and the row it is on.
type header struct {
	orders []footKey
	row    int
}

var walkRound = []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent}

var walkOrders = map[string]prefs.SessionListMode{"all": prefs.ModeAll, "by state": prefs.ModeByState, "by group": prefs.ModeByGroup, "most recent": prefs.ModeMostRecent}

// headerOf reads the orders off the row that draws them, once for each it can be.
func (w *walk) headerOf() header {
	is := fmt.Sprint(w.termWidth, w.multiSelectMode, w.sessionList.FilterState())
	if _, read := w.headers[is]; !read {
		w.headers[is] = w.readHeader()
	}
	return w.headers[is]
}

func (w *walk) readHeader() header {
	bare := w.Model
	bare.modal = modalNone
	bare.themeState.gate = appearanceGate{pinned: true}
	y, text := headerOn(w.T, bare)
	h := header{row: y}
	for name := range walkOrders {
		if before, _, on := strings.Cut(string(text), " "+name+" "); on {
			from := len([]rune(before))
			h.orders = append(h.orders, footKey{name, from, from + len(name) + 2})
		}
	}
	slices.SortFunc(h.orders, func(a, b footKey) int { return a.from - b.from })
	return h
}

// footOf reads the whole-screen preview's keys off the row that draws them, once for
// each it can be.
func (w *walk) footOf() []footKey {
	shown := idOf(w.highlighted()).key
	s := w.rowOf(shown)
	row := fmt.Sprint(w.termWidth, w.multiSelectMode, w.signpost.watching, len(w.selectedSessions), s.Asleep, s.killed(), w.ending(shown, openKeyGlyph) != nil, w.ending(shown, snoozeKey) != nil, w.markedGoing())
	if _, read := w.foots[row]; !read {
		w.foots[row] = w.readFoot()
	}
	return w.foots[row]
}

// markedGoing is whether any session marked is on its way out, which leaves Enter none to open.
func (w *walk) markedGoing() bool {
	return slices.ContainsFunc(w.orderedMarkedSessions(), func(name string) bool { return w.ending(name, openKeyGlyph) != nil })
}

func (w *walk) readFoot() []footKey {
	bare := w.Model // What covers the preview hides its keys, and moves none.
	bare.modal = modalNone
	rows := strings.Split(ansi.Strip(bare.View().Content), "\n")
	row := strings.TrimRight(rows[len(rows)-1], " ")
	enter := "⏎ attach"
	if n := len(w.selectedSessions); w.multiSelectMode && n > 0 {
		enter = fmt.Sprintf("⏎ open %d selected", n)
	} else if w.multiSelectMode {
		enter = "⏎ stop picking"
	}
	z := "z snooze"
	if s, on := w.highlighted().(SessionItem); on && s.Session.Asleep {
		z = "z wake"
	}
	var foot []footKey
	for name, drawn := range map[string]string{"open": enter, "next": "↑↓ session", "z": z, "back": "␣ back"} {
		before, _, on := strings.Cut(row, drawn)
		if !on {
			continue
		}
		from := len([]rune(before))
		foot = append(foot, footKey{name, from, from + len([]rune(drawn))})
	}
	slices.SortFunc(foot, func(a, b footKey) int { return a.from - b.from })
	return foot
}

// frameOnceUnflashed is the frame as a key moves in it: any key takes a flash down
// first, so a page is as long as the room that leaves.
func (w *walk) frameOnceUnflashed() frame {
	flashed := w.Model
	defer func() { w.Model = flashed }()
	w.clearFlash()
	return w.frame()
}

// requireDrawn holds the frame to what the screen shows.
func (w *walk) requireDrawn(f frame) {
	w.Helper()
	rows := strings.Split(ansi.Strip(w.View().Content), "\n")
	if f.form == previewWhole {
		titled := slices.ContainsFunc(rows, func(row string) bool {
			return strings.Contains(row, "─ ◉ preview ") && strings.Contains(row, f.high.key+" ")
		})
		if !titled || !slices.ContainsFunc(f.foot, func(k footKey) bool { return k.name == "back" }) {
			w.failf("the preview of %v is drawn, with %v\n%s", f.high, f.foot, strings.Join(rows, "\n"))
		}
		return
	}
	for y := range rows {
		id := f.row(y)
		if id.kind.session() && !strings.Contains(rows[y], id.key) {
			w.failf("row %d is %v, but the screen has %q\n%s", y, id, rows[y], strings.Join(rows, "\n"))
		}
		if asleep := slices.Contains(f.asleep, id.key); id.kind == lineSession && strings.Contains(string([]rune(rows[y])[:6]), "⏾") != asleep {
			w.failf("row %d is of a session asleep, %v, but the screen has %q", y, asleep, rows[y])
		}
		if hidden := w.isHidden(id); id.kind == lineGroup && strings.Contains(rows[y], "  "+hiddenLabel) != hidden {
			w.failf("row %d is of a hidden group, %v, but the screen has %q", y, hidden, rows[y])
		}
	}
}

func (w *walk) send(msg tea.Msg) tea.Cmd {
	updated, cmd := w.Update(msg)
	w.Model = asModel(w.T, updated)
	w.awaitSaves()
	w.awaitFailure()
	if w.escaped != w.failures.said() {
		w.escaped = ""
	}
	return cmd
}

// goesUnder is the user's own key having put something over the list is, any flash there
// taken down with it.
func (w *walk) goesUnder(is frame) {
	w.viewed(is, w.frame())
	w.covers(is)
}

func (w *walk) covered() bool {
	return w.modal != modalNone
}

func (w *walk) whole() bool { return !w.covered() && w.previewForm() == previewWhole }

func (w *walk) typing() bool { return w.sessionList.SettingFilter() }

// lands is msg changing the list, as none of the user's doing.
func (w *walk) lands(msg tea.Msg) {
	was, prompt, before, hidden := w.frame(), w.modal, w.foldersShown(), w.hiddenGroups()
	from := w.where
	w.send(msg)
	w.endsSnooze(msg)
	is := w.frame()
	w.followGroups()
	w.followHidden(hidden, was.high)
	if listsRows(prompt) {
		w.cards.other(before, w.foldersShown(), w.hand.now)
		w.requireFolder()
	}
	if prompt == modalAgents {
		w.picks.other(before, w.foldersShown(), w.hand.now)
		w.requireAgent()
	}
	w.hearsOfTaken()
	if signposted := prompt == modalSignpost || w.taken != (lineID{}); signposted && w.where != from && from != Snoozing {
		w.cameUp()
		w.tally["signposts turned"]++
		if w.where == Killed {
			w.tally["signposts turned to killed"]++
		}
	}
	if w.signpost.up() {
		w.requireSignpost()
	}
	if w.taken != (lineID{}) { // Killed since, or opened again, it has another line.
		w.taken = w.watchedLine()
	}
	if w.modal == modalSignpost && prompt != modalSignpost {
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
	if w.taken == (lineID{}) {
		w.requireKept(was, is)
	} else if is.high != w.taken || is.form != previewWhole {
		w.failf("the watch of %v turned to %v by itself", w.taken, is.high)
	}
	w.noteFold(was, is)
	w.changed(was, is)
}

// onOwnSignpost is the user's own key having put up, or being about to, the signpost of the
// session name, which is where.
func (w *walk) onOwnSignpost(name string, where Whereabouts) {
	w.signposted, w.where, w.own = name, where, true
}

// opensOnTaken holds the signpost just put up to being the one it should, the highlight on
// its session's line, over a list nobody has seen.
func (w *walk) opensOnTaken() {
	w.Helper()
	w.requireSignpost()
	w.requireOnTaken(w.frame().cursor)
	w.opensOn(cmp.Or(w.sessionList.lineOf(w.takenLine()), w.frame().cursor))
}

// endsSnooze takes in msg where it is the end of the snooze the signpost waits on.
func (w *walk) endsSnooze(msg tea.Msg) {
	over, ok := msg.(sessionActedMsg)
	if !ok || w.where != Snoozing || over.act.session.Name != w.signposted || over.act.fate != sleeps {
		return
	}
	switch {
	case w.signpost.watching:
		w.tally["snoozing screens watched"]++
	case w.modal == modalSignpost:
		w.tally["snoozing screens"]++
	default:
		w.tally["snoozing screens left"]++
	}
	if w.where = Snoozed; over.act.err != nil {
		w.where = InBackground
		w.tally["snoozing screens that failed"]++
	}
}

// takenLine is the line of the session the signpost is for, as what is so elsewhere has
// it: that it had as it ran, once it has gone.
func (w *walk) takenLine() lineID {
	i := slices.IndexFunc(w.sessions, func(s Session) bool { return s.Name == w.signposted })
	if i < 0 {
		return lineID{lineSession, w.signposted}
	}
	return w.sessions[i].line()
}

// watchedLine is the line of what the watch of it shows: that it had as it ran, for as long
// as it is being snoozed.
func (w *walk) watchedLine() lineID {
	if w.where == Snoozing {
		return lineID{lineSession, w.signposted}
	}
	return w.takenLine()
}

// hearsOfTaken takes in what a listing just landed says has become of the session the
// signpost is for. One that has ended is followed no more, and none says anything of one
// being snoozed.
func (w *walk) hearsOfTaken() {
	if w.signposted == "" || w.where == Ended || w.where == Snoozing {
		return
	}
	i := slices.IndexFunc(w.sessions, func(s Session) bool { return s.Name == w.signposted })
	switch {
	case i < 0, w.sessions[i].Asleep && !w.sessions[i].Snoozed:
		w.where = Ended
	case w.sessions[i].killed():
		w.where = Killed
	case w.sessions[i].Asleep:
		w.where = Snoozed
	}
}

// requireSignpost holds the signpost to the session it opened for, and to what has become
// of that.
func (w *walk) requireSignpost() {
	w.Helper()
	if at := w.signpost; !at.up() || at.session.Name != w.signposted || at.Where != w.where {
		w.failf("the signpost has %q at %v, want %q at %v", at.session.Name, at.Where, w.signposted, w.where)
	}
}

// requireOnTaken holds the list's own cursor to being on the line of the session the
// signpost is for, where that has one it goes to.
func (w *walk) requireOnTaken(cursor lineID) {
	w.Helper()
	taken := w.takenLine()
	if line := w.sessionList.lineOf(taken); !taken.kind.killed() && line != (lineID{}) && cursor != line {
		w.failf("the cursor is on %v, want %v, the line of %v", cursor, line, taken)
	}
}

// foldsTaken notes the line the cursor has gone to for taken, its own or the heading it has
// folded into. One killed takes it nowhere.
func (w *walk) foldsTaken(taken, line lineID) {
	switch {
	case line == lineID{}, taken.kind.killed():
	case line == taken:
		w.foldedIn = lineID{}
	default:
		w.foldedIn = taken
	}
}

// closedWatch notes the prompt of the session taken up in the place of its watch:
// what was highlighted is that session's line, folded into its heading maybe, as one killed
// is, which takes the cursor nowhere, or seen where it has none.
func (w *walk) closedWatch(is frame, seen lineID) {
	taken := w.takenLine()
	line := w.sessionList.lineOf(taken)
	w.foldsTaken(taken, line)
	if w.where != Ended {
		w.requireOnTaken(is.cursor)
	}
	w.opensOn(cmp.Or(line, seen))
	w.goesTo(w.last.high)
	w.taken = lineID{}
}

// requireKept holds a change to leaving the highlight on its line, wherever that
// now is, or with the session that folded into it, wherever that goes.
func (w *walk) requireKept(was, is frame) {
	w.Helper()
	left := is.filter != "" && len(is.lines) == 0
	if is.typing != (was.typing || left) {
		w.failf("the box went from open %v to %v by itself, %d lines found", was.typing, is.typing, len(is.lines))
	}
	if left && !was.typing {
		w.tally["last matches gone"]++
	}
	followed := is.high == w.foldedIn || w.foldedInto(w.foldedIn, is.high)
	if was.high != is.high && is.has(was.high) && !followed {
		w.failf("the highlight went from %v to %v, though its line is still there", was.high, is.high)
	}
	if theirs := is.high.kind.killed() && !was.high.kind.killed() && was.high != (lineID{}); theirs && !is.first().kind.killed() {
		w.failf("the highlight went from %v to %v, of those killed, though there are others", was.high, is.high)
	}
}

// noteFold notes a session whose line folded away, taking the highlight to the
// one it folded into: it goes back with the session.
func (w *walk) noteFold(was, is frame) {
	switch {
	case w.foldedInto(was.cursor, is.cursor):
		w.foldedIn = was.cursor
	case !w.foldedInto(w.foldedIn, is.cursor):
		w.foldedIn = lineID{}
	}
}

// foldedInto is whether the session id is one of those line stands for.
func (w *walk) foldedInto(id, line lineID) bool {
	return id.kind.session() && line != (lineID{}) && w.headingOf(id) == line
}

// headingOf is the heading the session id is under, none in an order that has none.
func (w *walk) headingOf(id lineID) lineID {
	if id.kind == lineKilledSession && w.only == nil && !w.sessionList.searching() && w.rowOf(id.key).line() == id {
		return killedLine
	}
	i := slices.IndexFunc(w.sessionList.all, func(row SessionItem) bool { return row.lineID() == id })
	if i < 0 || w.sessionList.searching() || !w.offered(w.sessionList.all[i]) {
		return lineID{}
	}
	row := w.sessionList.all[i]
	switch w.sessionListMode {
	case prefs.ModeByGroup:
		return groupLine(row.Place.Group)
	case prefs.ModeByState:
		return row.Session.state().line()
	}
	return lineID{}
}

// offered is whether the list has row, folded away or not: it is of the group shown alone,
// or with none, of no hidden one but by group.
func (w *walk) offered(row SessionItem) bool {
	if w.only != nil {
		return project.SameGroup(row.Place.Group, *w.only)
	}
	return w.sessionListMode == prefs.ModeByGroup || !w.isHidden(groupLine(row.Place.Group))
}

// change is something elsewhere: up to three things at once.
func (w *walk) change() {
	if w.IntN(4) == 0 || w.asked != "" && w.IntN(2) == 0 {
		w.projectsChange()
		return
	}
	if (w.filtered() || w.IntN(4) == 0) && w.IntN(2) == 0 && w.matchesGo() {
		return
	}
	if w.IntN(2) == 0 && w.askedOfWakes() {
		return
	}
	w.sessions = slices.Clone(w.sessions)
	for len(w.sessions) < 2 {
		w.sessions = append(w.sessions, w.makes())
	}
	for range 1 + w.IntN(3) {
		i := w.IntN(len(w.sessions))
		switch w.IntN(6) {
		case 0:
			w.sessions = append(w.sessions, w.makes())
		case 1:
			if len(w.sessions) > 1 {
				w.sessions = slices.Delete(w.sessions, i, i+1)
			}
		case 2:
			w.stops()
		case 3: // Killed elsewhere, or by its time gone by no more.
			if s := &w.sessions[i]; !s.killed() {
				w.kills(s)
			} else if len(w.sessions) > 1 {
				w.sessions = slices.Delete(w.sessions, i, i+1)
			}
		default:
			w.remark(&w.sessions[i])
		}
	}
	w.say("the sessions change, to %d", len(w.sessions))
	w.lands(w.listing())
}

// matchesGo ends every session a filter has found, or renames each, reporting whether
// there was any, and any other to leave.
func (w *walk) matchesGo() bool {
	left := slices.DeleteFunc(slices.Clone(w.sessions), func(s Session) bool {
		return indexOf(lineID{lineSession, s.Name}, w.sessionList.matches) >= 0
	})
	if len(left) == 0 || len(left) == len(w.sessions) {
		return false
	}
	if w.IntN(2) == 0 {
		w.say("every match ends")
	} else {
		left = w.unlabelled()
		w.say("every match is renamed")
	}
	w.sessions = left
	w.lands(w.listing())
	return true
}

// askedOfWakes brings back elsewhere each session the user has asked, or is asked, to end,
// reporting whether there was any.
func (w *walk) askedOfWakes() bool {
	asked := w.asksOf()
	for _, did := range w.doing {
		asked = append(asked, did.name)
	}
	if w.modal == modalDelete {
		asked = append(asked, w.endPrompt.session.Name)
	}
	return w.wakesElsewhere(asked)
}

// wakesElsewhere brings back elsewhere each of names that is asleep, or killed, reporting whether
// there was any.
func (w *walk) wakesElsewhere(names []string) bool {
	woke := false
	w.sessions = slices.Clone(w.sessions)
	for i := range w.sessions {
		if s := &w.sessions[i]; s.notRunning() && slices.Contains(names, s.Name) {
			s.Asleep, s.Snoozed, s.Killed, woke = false, false, time.Time{}, true
		}
	}
	if woke {
		w.say("what isn't running, of %v, wakes", names)
		w.lands(w.listing())
	}
	return woke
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

// saidOver is whether anything that passes is said in the band's place.
func (w *walk) saidOver() bool { return w.failing() || w.flashed() }

// flashed is whether anything is said there over any failure.
func (w *walk) flashed() bool { return w.flashText != "" || w.saysForName() != "" }

func (w *walk) failing() bool { return w.failures.said() != "" }

// escs presses Esc on the list, noting which failure has it, if one is what is said.
func (w *walk) escs() tea.Cmd {
	if !w.flashed() {
		w.escaped = w.failures.said()
	}
	return w.send(keyEsc)
}

// closesBeside is Esc with the preview beside the list, but in a filter's box or for the
// first on a failure: it closes that, and changes nothing else. It reports whether it was so.
func (w *walk) closesBeside() bool {
	is := w.frame()
	if is.form != previewBeside || is.typing || w.failing() && w.escaped == "" {
		return false
	}
	w.say("esc, the preview beside the list")
	stop, picking, alone := w.tellsOfStop(), w.multiSelectMode, w.alone
	cmd := w.escs()
	now := w.frame()
	if now.form != previewNowhere || quits(cmd) {
		w.failf("esc left the preview in form %d, quitting %v", now.form, quits(cmd))
	}
	if now.high != is.high || now.filter != is.filter || now.typing != is.typing || !slices.Equal(now.lines, is.lines) || w.tellsOfStop() != stop || w.multiSelectMode != picking || w.alone != alone {
		w.failf("esc closing the preview did more, from %v to %v", is.high, now.high)
	}
	w.chose(is, now, lineID{})
	w.tally["previews closed by esc"]++
	return true
}

// answers is Esc on the band that tells of the stop, or on what is said over it, which
// is all it then answers.
func (w *walk) answers() {
	if w.closesBeside() {
		return
	}
	is := w.frame()
	if w.saidOver() {
		w.say("esc, on what is over the band")
		if w.escs(); w.flashText != "" || !w.tellsOfStop() {
			w.failf("the flash reads %q, the band under it shows %v, want the band alone", w.flashText, w.tellsOfStop())
		}
		w.chose(is, w.frame(), lineID{})
		return
	}
	w.say("esc, the band answered")
	w.send(keyEsc)
	if now := w.frame(); w.tellsOfStop() || now.high != is.high {
		w.failf("the band shows %v, the highlight on %v, want it down and still on %v", w.tellsOfStop(), now.high, is.high)
	}
	w.stop.Untold = false
	w.forget()
	w.tally["bands"]++
}

// takenEnds is the taken session ending while its watch is up, and maybe a neighbour, or
// only killed.
func (w *walk) takenEnds() {
	if i := slices.IndexFunc(w.sessions, func(s Session) bool { return s.Name == w.signposted && !s.killed() }); i >= 0 && w.IntN(2) == 0 {
		w.sessions = slices.Clone(w.sessions)
		w.kills(&w.sessions[i])
		w.say("the taken session is killed")
		w.lands(w.listing())
		return
	}
	w.sessions = without(w.sessions, w.signposted)
	if len(w.sessions) > 2 && w.IntN(2) == 0 {
		w.sessions = without(w.sessions, w.frame().cursor.key)
	}
	w.say("the taken session ends, leaving %d", len(w.sessions))
	w.lands(w.listing())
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
	w.arrowBy(by)
}

// arrowBy presses the arrow of by.
func (w *walk) arrowBy(by move) {
	is := w.frame()
	if is.typing {
		w.browses(walkKeys[by])
		return
	}
	want := w.step(w.frameOnceUnflashed(), is.high, by)
	if want != is.high {
		w.chosenAnother()
	}
	w.foldedIn = lineID{}
	w.say("arrow %d from %v, to %v", by, is.high, want)
	w.send(walkKeys[by])
	if got := w.frame().high; got != want {
		w.failf("the arrow went to %v, want %v", got, want)
	}
	w.stepped(is)
	w.leftIt()
	w.tally["arrows"]++
}

// killsKilled goes to those killed, the last of the list, and presses k on one.
func (w *walk) killsKilled() {
	for range 40 {
		switch high := w.frame().high; {
		case high.kind == lineKilledSession && !w.resting():
			w.kill()
			return
		case high == killedLine && !w.killedOpen && !w.resting():
			w.pressFold(keyEnter)
		case high == killedLine && w.killedOpen:
			w.arrowBy(lineDown)
		default:
			w.arrowBy(lineUp)
		}
		w.waits(100 * time.Millisecond)
	}
}

// browses presses key, which hands the keys from the box to the first thing found.
func (w *walk) browses(key tea.KeyPressMsg) {
	was, is := w.frame(), w.frameOnceUnflashed()
	if is.filter == "" || len(is.lines) == 0 {
		w.chooses(key.String()+", nothing found", key)
		if !w.typing() {
			w.failf("%s closed the box on nothing", key)
		}
		return
	}
	want := w.hand.browses(is)
	w.say("%s to what was found, to %v", key, want)
	w.send(key)
	if got := w.frame(); got.high != want || got.typing {
		w.failf("it went to %v, the box open %v, want %v", got.high, got.typing, want)
	}
	if key != keyTab && key != keyEnter && want != was.high {
		w.chosenAnother()
	}
	w.viewed(was, w.frame())
	w.leftIt()
	w.tally["matches browsed"]++
}

// leftIt notes the highlight as left by the user on the match it is on, if a filter
// stands.
func (w *walk) leftIt() {
	if w.finding() {
		w.chosen = cmp.Or(w.frame().cursor, w.chosen)
	}
}

// stepped notes an arrow, or a tap for one, on the list is.
func (w *walk) stepped(is frame) {
	now := w.frame()
	w.viewed(is, now)
	if !w.signpost.watching {
		return
	}
	w.taken = lineID{}
	if now.high.key == w.signposted {
		w.taken = w.watchedLine()
	} else {
		w.tally["steps off a watch"]++
	}
}

// opened is what an Enter or a tap led to, run on a copy that is then let go.
func (w *walk) opened(m Model, cmd tea.Cmd) lineID {
	if m.Selected() != "" {
		return w.lineCalled(m.Selected())
	}
	if m.opening.gen == w.opening.gen {
		return lineID{} // It asked for no open, whatever else it did.
	}
	switch msg := opened(cmd).(type) {
	case broughtBackMsg:
		return w.lineCalled(msg.back.session.Name)
	default:
		w.failf("an open ran %T", msg)
	}
	return lineID{}
}

// aimed is what the acting keys may act on: the highlight, if it is one they act
// on and they aren't resting.
func (w *walk) aimed(is frame) lineID {
	if w.resting() || !is.high.kind.session() {
		return lineID{}
	}
	return is.high
}

// probe presses the acting keys and taps a place, each on a copy.
func (w *walk) probe() {
	is := w.frame()
	if w.IntN(4) == 0 {
		w.probeOrder(is)
	}
	switch {
	case !w.heard():
		w.probeDeaf(is)
		return
	case w.modal == modalThemes:
		return
	case w.cardUp():
		w.probeCard()
		return
	case w.modal == modalSignpost:
		w.probeSignpost()
		return
	case w.covered():
		return
	case w.multiSelectMode:
		if !is.typing {
			w.probePick()
		}
		if w.whole() {
			w.probeTap(is)
		}
		return
	}
	w.probeKeys(is)
	w.probeTap(is)
	w.probeRenamed()
}

// probePick holds Enter in a pick to opening those marked, wherever the highlight is.
func (w *walk) probePick() {
	w.opensMarked(pressKeys(w.Model, keyEnter))
}

// probeRenamed holds esc, every match renamed so that none is left, to going back to the
// one the user left the highlight on.
func (w *walk) probeRenamed() {
	if !w.filtered() || w.whole() {
		return
	}
	m := asModel(w.T, dropCmd(w.Update(SessionsMsg{Sessions: w.unlabelled(), Stop: w.stop})))
	if !m.sessionListNoMatches() {
		return
	}
	m, _ = pressKeys(m, keyEsc)
	if m.finding() {
		return // Something said over the list had it.
	}
	l := m.sessionList
	want := cmp.Or(l.lineOf(w.chosen), l.lineOf(w.boxOn))
	if got := idOf(l.SelectedItem()); want != (lineID{}) && got != want {
		w.failf("every match renamed, esc went back to %v, want %v", got, want)
	}
	if want == w.chosen && want != w.boxOn {
		w.tally["back to a match renamed"]++
	}
}

// unlabelled is the sessions, those a filter has found by their label alone found no more.
func (w *walk) unlabelled() []Session {
	sessions := slices.Clone(w.sessions)
	for i, s := range sessions {
		if indexOf(lineID{lineSession, s.Name}, w.sessionList.matches) >= 0 {
			sessions[i].Label = ""
		}
	}
	return sessions
}

// opensMarked holds Enter in a pick, or a tap on it, to have led to the opening of
// those marked, or with none, to the pick being over.
func (w *walk) opensMarked(m Model, cmd tea.Cmd) {
	w.Helper()
	marked := m.orderedMarkedSessions()
	if i := slices.IndexFunc(marked, func(name string) bool { return w.goingAtAll(name) != "" }); i >= 0 {
		w.requireLeft(m, w.goingAtAll(marked[i]))
		w.tally["asked for among those marked, on its way out"]++
		return
	}
	switch len(w.selectedSessions) {
	case 0:
		if m.multiSelectMode || m.Selected() != "" || quits(cmd) {
			w.failf("with none marked Enter opened %q, still picking %v", m.Selected(), m.multiSelectMode)
		}
	case 1:
		if got := w.opened(m, cmd); !w.IsSessionSelected(got.key) {
			w.failf("Enter opened %v, want the one marked of %v", got, w.selectedSessions)
		}
	default:
		if m.Selected() != "" || !m.pendingBurstEnter && !m.burstPending || len(marked) != len(w.selectedSessions) {
			w.failf("Enter picked %q, opening %v; want all of %v opened", m.Selected(), marked, w.selectedSessions)
		}
	}
	w.tally["opened those marked"]++
	if w.whole() {
		w.tally["opened those marked, over the whole screen"]++
	}
}

// probeSignpost holds Enter on the signpost to opening its session, and that alone, and to
// only saying so of one being snoozed.
func (w *walk) probeSignpost() {
	m, cmd := pressKeys(w.Model, keyEnter)
	switch w.where {
	case Ended:
		if m.modal != modalNone || m.Selected() != "" {
			w.failf("Enter on a session ended left modal %v up, %q opened", m.modal, m.Selected())
		}
	case Snoozing:
		says := w.goingAtAll(w.signposted)
		if got := m.signpostNote(); m.modal != modalSignpost || m.Selected() != "" || m.opening.gen != w.opening.gen || got != (cardNote{text: says}) {
			w.failf("Enter on a session being snoozed left modal %v up, %q opened, saying %q; want %q said", m.modal, m.Selected(), got.text, says)
		}
		w.tally["asked for from the snoozing screen"]++
	default:
		if got := w.opened(m, cmd); got.key != w.signposted {
			w.failf("Enter on the signpost of %q opened %v", w.signposted, got)
		}
	}
}

// escHeard is whether Esc is, whatever else isn't: on a signpost of the user's own.
func (w *walk) escHeard() bool { return w.own && w.modal == modalSignpost }

// leavesDeaf presses Esc on a signpost that hears nothing else yet.
func (w *walk) leavesDeaf() {
	w.say("esc on %q, at once", w.signposted)
	w.escsSignpost()
	w.tally["esc heard at once"]++
}

// escsSignpost presses Esc on the signpost, which closes it.
func (w *walk) escsSignpost() {
	is := w.frame()
	if w.where == Ended {
		w.send(keyEsc)
	} else {
		is = w.leavesSignpost(is)
	}
	if w.covered() {
		w.failf("esc left the signpost up")
	}
	w.uncovers(is)
	w.deaf = time.Time{}
}

// probeDeaf holds every key to doing nothing as a screen has come up by itself, but for the
// Esc of one the user put up.
func (w *walk) probeDeaf(is frame) {
	for _, key := range []tea.KeyPressMsg{keyEnter, keyEsc, keySpace, keyDown, press('q'), press('k'), press('z'), press('n')} {
		if key == keyEsc && w.escHeard() {
			continue
		}
		m, cmd := pressKeys(w.Model, key)
		if m.Selected() != "" || quits(cmd) || m.modal != w.modal || m.activePage != w.activePage || m.previewForm() != is.form || idOf(m.sessionList.SelectedItem()) != is.cursor {
			w.failf("%s did something, pressed as the screen came up by itself", key)
		}
	}
	w.tally["deaf"]++
}

func (w *walk) probeKeys(is frame) {
	want := w.aimed(is)
	m, cmd := pressKeys(w.Model, keyEnter)
	if says := w.goingAtAll(want.key); says != "" {
		w.requireLeft(m, says)
		return
	}
	if got := w.opened(m, cmd); got != want {
		w.failf("Enter opened %v, want %v", got, want)
	}
	w.probeFold(m, is)
	w.probeHide(is)
	if !is.typing {
		w.probeKill(is, want)
		w.probeZ(is, want)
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
		case w.spent():
			w.tally["awake once a rest had lasted all it may"]++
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

// probeFold holds Enter, which made m of the list is, to having folded the heading
// highlighted or opened it, and to have done neither anywhere else.
func (w *walk) probeFold(m Model, is frame) {
	w.Helper()
	heading := lineID{}
	if !w.resting() && !is.high.kind.session() {
		heading = is.high
	}
	w.requireFolded(m, heading, w.pictured(is))
}

// turnsAt is whether a key or a tap for folding heading, seen in f, does: neither where another
// has done as much since.
func (w *walk) turnsAt(heading lineID, f frame) bool {
	now := w.stand(heading)
	return f.seen(heading, now).folded == now.folded
}

// requireFolded holds m to having heading, seen in f, folded where that was open, or open
// where it was folded, the highlight on it, and no other fold changed.
func (w *walk) requireFolded(m Model, heading lineID, f frame) {
	w.Helper()
	want, open := w.folds, w.killedOpen
	if heading != (lineID{}) {
		turns := w.turnsAt(heading, f)
		switch {
		case !turns:
			w.tally["folds of a heading changed elsewhere"]++
		case heading == killedLine:
			open = !open
			w.tally["those killed folded"]++
		case !w.isHidden(heading):
			want = want.with(heading, !w.isFolded(heading))
		}
		if turns {
			w.requireHeadings(m, heading)
		} else {
			w.requireHeadings(m, lineID{})
		}
		if at := idOf(m.highlighted()); at != heading {
			w.failf("%v folded or opened, the highlight is on %v", heading, at)
		}
		w.tally["headings folded"]++
	}
	if got := m.folds; !maps.Equal(got, want) || m.killedOpen != open {
		w.failf("the folds went from %v to %v, want %v, those killed open %v, want %v", w.folds, got, want, m.killedOpen, open)
	}
}

func (w *walk) probeKill(is frame, want lineID) {
	if is.form == previewWhole {
		want = lineID{} // It has no such key.
	}
	if w.quieted(killKey) || w.going(want.key, noKill...) != "" {
		want = lineID{}
	}
	copied := w.Model
	copied.sessionKiller = &killerStub{}
	ends, _ := pressKeys(copied, press('k'))
	got := lineID{}
	if len(ends.acts) > len(w.acts) {
		got = ends.acts[len(ends.acts)-1].session.line()
	} else if ends.modal != modalNone {
		got = ends.endPrompt.session.line()
	}
	if got != want {
		w.failf("the kill key is for %v, want %v", got, want)
	}
	if asks := want.kind == lineKilledSession || want.kind == lineSession && w.atWork(want.key) && !w.sawAsleep(w.rowOf(want.key)); (ends.modal != modalNone) != asks {
		w.failf("the kill key on %v asks %v, want %v", want, (ends.modal != modalNone), asks)
	}
}

// probeZ holds z to asking to snooze what the user saw running, to waking what they saw
// asleep, and to doing nothing where that is so by now.
func (w *walk) probeZ(is frame, want lineID) {
	name, verb := want.key, "snooze"
	if w.pictured(is).asleepIn(w.rowOf(name)) {
		verb = "wake"
	}
	if want.kind != lineSession || w.quieted(snoozeKey) || w.signpost.watching || w.going(name, noZ...) != "" || w.asleep(name) != (verb == "wake") {
		name, verb = "", ""
	}
	copied := w.Model
	copied.sessionSnoozer, copied.sessionRestorer = &snoozerStub{working: w.snoozer.working, untold: w.snoozer.untold}, &restorerStub{}
	m, _ := pressKeys(copied, press('z'))
	got, does := "", ""
	if len(m.acts) > len(w.acts) {
		a := m.acts[len(m.acts)-1]
		got, does = a.session.Name, map[fate]string{sleeps: "snooze", wakes: "wake"}[a.fate]
	} else if m.modal != modalNone {
		got, does = m.endPrompt.session.Name, m.endPrompt.way.verb()
	}
	if got != name || does != verb {
		w.failf("z is to %s %q, want to %s %q", does, got, verb, name)
	}
	if now := idOf(m.highlighted()); now != is.high {
		w.failf("z on %v took the highlight to %v", is.high, now)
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
	case meant.key == "open" && w.multiSelectMode:
		w.opensMarked(w.tap(x, y))
		return
	case meant.key == "" && is.has(meant.id), meant.key == "open" && is.form == previewWhole && meant.id == is.high:
		want = meant.id
	case meant.key != "" && meant.key != "open":
		return // finger taps those.
	}
	updated, cmd := w.tap(x, y)
	if says := w.goingAtAll(want.key); says != "" {
		w.requireLeft(updated, says)
		return
	}
	heading := lineID{}
	if !want.kind.session() {
		want, heading = lineID{}, want
	}
	w.requireFolded(updated, heading, w.underFinger(is))
	if w.multiSelectMode && want != (lineID{}) { // A row of the list, seen before a preview came to cover it.
		if marks := want.kind == lineSession; w.opened(updated, cmd) != (lineID{}) || updated.IsSessionSelected(want.key) == w.IsSessionSelected(want.key) == marks {
			w.failf("a tap at %d, %d, meant for %v in a pick, left it as it was, or opened it", x, y, meant)
		}
		return
	}
	if got := w.opened(updated, cmd); got != want {
		w.failf("a tap at %d, %d, meant for %v, opened %v, want %v", x, y, meant, got, want)
	}
	if want != (lineID{}) {
		w.tally["taps"]++
	} else if there := is.on(x, y).id; agreed && heading == (lineID{}) && there != (lineID{}) {
		w.failf("the tap at %d, %d did nothing, though every screen has %v there", x, y, is.on(x, y))
	}
}

func (w *walk) tap(x, y int) (Model, tea.Cmd) {
	m, _ := pointerUpdate(w.T, w.Model, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return pointerUpdate(w.T, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// alongHeader is a place on the header, or a row either side of it.
func (w *walk) alongHeader() (x, y int) {
	return w.IntN(60), max(w.headerRowAt()+[]int{-1, 0, 0, 0, 0, 1}[w.IntN(6)], 0)
}

// probeOrder taps along the header on a copy, whatever is up, and holds it to what s
// would have done.
func (w *walk) probeOrder(is frame) {
	x, y := w.alongHeader()
	meant := spot{}
	if !w.covered() {
		meant, _ = w.tapped(is, x, y)
	}
	m, cmd := w.tap(x, y)
	w.requireOrdered(w.Model, m, cmd, w.ordered(is, meant))
}

// ordered is the order a tap meant for at puts the list in as the finger lifts from is,
// none for none.
func (w *walk) ordered(is frame, at spot) string {
	names := func(o footKey) bool { return o.name == at.order }
	if at.order == "" || w.covered() || walkOrders[at.order] == w.sessionListMode || !slices.ContainsFunc(is.orders, names) {
		return ""
	}
	return at.order
}

// requireOrdered holds a tap along the header, which made was into is, to have put the
// list in want, or left its order as it was for none.
func (w *walk) requireOrdered(was, is Model, cmd tea.Cmd, want string) {
	w.Helper()
	if want == "" {
		if is.sessionListMode != was.sessionListMode {
			w.failf("a tap put the list in %s from %s, want it left", is.sessionListMode, was.sessionListMode)
		}
		return
	}
	stepped := was
	for range walkOrders {
		if stepped.sessionListMode != walkOrders[want] {
			stepped, _ = pressKeys(stepped, press('s'))
		}
	}
	on, as := idOf(is.highlighted()), idOf(stepped.highlighted())
	if is.sessionListMode != walkOrders[want] || on != as || is.keysRest() != stepped.keysRest() || is.Selected() != "" || quits(cmd) {
		w.failf("a tap on %q put the list in %s, on %v, resting %v; want it on %v, resting %v, as after s", want, is.sessionListMode, on, is.keysRest(), as, stepped.keysRest())
	}
	w.tally["orders tapped"]++
}

// steps presses a key that steps the order, which with a filter applied does nothing.
func (w *walk) steps() {
	key := []tea.KeyPressMsg{press('s'), keyTab, keyShiftTab}[w.IntN(3)]
	was, by := w.sessionListMode, 1
	if key == keyShiftTab {
		by = len(walkRound) - 1
	}
	want := walkRound[(slices.Index(walkRound, was)+by)%len(walkRound)]
	if w.filtered() {
		want = was
		w.tally["order keys behind a filter"]++
	}
	on, before := cmp.Or(w.foldedIn, w.frame().high), w.Model
	folded := w.foldedIn
	w.chooses(key.String(), key)
	w.noteFolds(before, folded)
	if w.sessionListMode != want {
		w.failf("%s went from %s to %s, want %s", key, was, w.sessionListMode, want)
	}
	w.leavesHidden(on, before)
	w.tally["order "+key.String()]++
}

// noteFolds is noteFold for each order stepped through from the list before, where folded is
// what had folded into the line highlighted (20).
func (w *walk) noteFolds(before Model, folded lineID) {
	now := w.Model
	if before.sessionListMode == now.sessionListMode {
		return
	}
	for w.Model, w.foldedIn = before, folded; w.sessionListMode != now.sessionListMode; {
		was := w.frame()
		w.Model, _ = pressKeys(w.Model, keyS)
		w.noteFold(was, w.frame())
	}
	w.Model = now
}

// order taps an order the header names, the list free to change while the finger is
// down.
func (w *walk) order() {
	x, y := w.alongHeader()
	meant, _ := w.tapped(w.frame(), x, y)
	w.say("a finger down at %d, %d, for %q", x, y, meant.order)
	w.presses(x, y)
	if w.IntN(2) == 0 {
		w.pass([]time.Duration{0, 100, 1000}[w.IntN(3)] * time.Millisecond)
		*w.watchedPicker.now = w.hand.now
		if w.IntN(3) == 0 {
			w.say("resized under it")
			w.lands(tea.WindowSizeMsg{Width: w.width(), Height: 14 + w.IntN(26)})
		} else {
			w.change()
		}
	}
	was, before := w.frame(), w.Model
	on, want := cmp.Or(w.foldedIn, was.high), w.ordered(was, meant)
	cmd := w.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	w.requireOrdered(before, w.Model, cmd, want)
	w.leavesHidden(on, before)
	is := w.frame()
	if is.high != was.high {
		w.chosenAnother()
	}
	w.say("and up, in %s, on %v", w.sessionListMode, is.high)
	w.chose(was, is, is.high)
	w.noteFolds(before, w.foldedIn)
	if want != "" {
		w.tally["orders chosen"]++
	}
}

// presses is the finger down at x, y, which may answer a failure, and that then goes
// from over the list.
func (w *walk) presses(x, y int) {
	was := w.frame()
	w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	w.viewed(was, w.frame())
}

// finger taps a key of the whole-screen preview's footer, the list free to change
// while the finger is down, for however long.
func (w *walk) finger() {
	is := w.frame()
	x, y := w.somewhere(is)
	meant, _ := w.tapped(is, x, y)
	seen := w.underFinger(is)
	w.say("a finger down at %d, %d, for %v", x, y, meant)
	w.presses(x, y)
	if w.IntN(2) == 0 {
		w.pass([]time.Duration{0, 100, 1000}[w.IntN(3)] * time.Millisecond)
		*w.watchedPicker.now = w.hand.now
		w.change()
		is = w.frame()
	}
	w.say("and up, on %v", is.high)
	up := tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	says := w.goingAtAll(is.high.key)
	if meant.key == "z" {
		says = w.going(is.high.key, noZ...)
	}
	going := says != "" && meant.key != "next"
	switch {
	case w.whole() && meant.key == "z" && meant.id == is.high && w.quieted(snoozeKey):
		w.pressesOn(up)
		return
	case w.whole() && meant.key == "back":
		w.shuts(up)
		return
	case w.whole() && meant.key == "open" && w.multiSelectMode:
		w.opensMarked(pointerUpdate(w.T, w.Model, up))
		w.tapPress = nil
		return
	case !w.whole() || meant.key == "" || meant.id != is.high || going:
		w.send(up)
		if got := w.frame(); got.high != is.high || got.form != is.form || w.Selected() != "" || len(w.acts) != len(w.doing) {
			w.failf("the tap meant for %v acted, over %v", meant, is.high)
		}
		if w.whole() && going && meant.key != "" && meant.id == is.high {
			w.requireLeft(w.Model, says)
			w.leftIt()
			w.put(meant.id) // Chosen, though one on its way out is neither opened nor snoozed.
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
		if want != is.high {
			w.chosenAnother()
		}
		w.stepped(is)
		w.leftIt()
	case "z":
		w.put(meant.id)
		w.leftIt()
		w.zs(func() { w.asksZ(is, meant.id, seen.asleepIn(w.rowOf(meant.id.key)), up) })
	}
}

// shuts is a key or a tap that closes the preview over the whole screen: to the
// list, or to the prompt its watch was opened from.
func (w *walk) shuts(by tea.Msg) {
	was, watched := w.frame(), w.signpost.watching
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

// toggles is Space on the list, which opens or shuts the preview, or on a heading folds.
func (w *walk) toggles() {
	was := w.frame()
	if was.high != (lineID{}) && !was.high.kind.session() && !w.resting() {
		w.pressFold(keySpace)
		return
	}
	w.say("␣ on %v", was.high)
	w.send(keySpace)
	is := w.frame()
	if is.high != was.high {
		w.failf("␣ on %v went to %v", was.high, is.high)
	}
	if w.resting() && is.form != was.form {
		w.failf("␣ in a rest took the preview from form %d to %d", was.form, is.form)
	}
	w.chose(was, is, lineID{})
	if is.form != was.form {
		w.tally["previews"]++
	}
}

// mark taps a row while several are being picked, the list free to change while
// the finger is down.
func (w *walk) mark() {
	y, seen := w.IntN(w.termHeight), w.underFinger(w.frame())
	meant, _ := w.tapped(w.frame(), pointerX, y)
	id := meant.id
	w.say("a finger down on row %d, for %v", y, id)
	w.presses(pointerX, y)
	if w.IntN(3) == 0 {
		w.pass(time.Duration(w.IntN(400)) * time.Millisecond)
		*w.watchedPicker.now = w.hand.now
		w.change()
	}
	is := w.frame()
	if !is.has(id) || meant.key != "" { // A key of a preview that has just gone marks nothing.
		id = lineID{}
	}
	was := w.IsSessionSelected(id.key)
	before := len(w.selectedSessions)
	if id != (lineID{}) && !id.kind.session() {
		w.taps(id, seen, tea.MouseReleaseMsg{X: pointerX, Y: y, Button: tea.MouseLeft})
		return
	}
	w.send(tea.MouseReleaseMsg{X: pointerX, Y: y, Button: tea.MouseLeft})
	if id == (lineID{}) {
		if len(w.selectedSessions) != before || w.frame().high != is.high {
			w.failf("the tap marked something, want nothing")
		}
		return
	}
	if marks := id.kind == lineSession; w.IsSessionSelected(id.key) == was == marks || w.frame().high != id {
		w.failf("the tap left %v as it was, the highlight on %v", id, w.frame().high)
	}
	w.viewed(is, w.frame())
	if id != is.high {
		w.chosenAnother()
	}
	w.put(id)
	w.leftIt()
	w.foldedIn = lineID{}
	w.tally["marks"]++
}

// taps is a tap on heading, which came down on it in seen, lifted by up, which folds it or
// opens it.
func (w *walk) taps(heading lineID, seen frame, up tea.Msg) {
	was, before := w.frame(), len(w.selectedSessions)
	tapped, _ := pointerUpdate(w.T, w.Model, up)
	w.requireFolded(tapped, heading, seen)
	turns := w.turnsAt(heading, seen)
	if heading != was.high {
		w.chosenAnother()
	}
	w.put(heading)
	was.high = heading
	w.send(up)
	if turns {
		w.looksIn(heading)
	}
	w.forget()
	is := w.frame()
	w.chose(was, is, is.high)
	w.foldedIn = lineID{}
	if len(w.selectedSessions) != before {
		w.failf("a tap on %v marked something", heading)
	}
	w.tally["headings tapped"]++
}

// foldsHere presses Enter on a heading, where the highlight is on one.
func (w *walk) foldsHere() {
	is := w.frame()
	if is.high.kind.session() || is.high == (lineID{}) || w.resting() {
		w.arrow()
		return
	}
	w.pressFold(keyEnter)
}

// pressFold presses key on the heading highlighted.
func (w *walk) pressFold(key tea.KeyPressMsg) {
	on, form := w.frame().high, w.previewForm()
	folded, _ := pressKeys(w.Model, key)
	seen := w.pictured(w.frame())
	w.requireFolded(folded, on, seen)
	turns := w.turnsAt(on, seen)
	w.chooses(fmt.Sprintf("%s on %s", key, on.key), key)
	if turns {
		w.looksIn(on)
	}
	w.forget()
	if w.previewForm() != form {
		w.failf("%s on %v took the preview from form %d to %d", key, on, form, w.previewForm())
	}
	w.foldedIn = lineID{}
}

// clears is Esc with a failure to tell that has had none, whatever else Esc is for
// there, reporting whether there is one.
func (w *walk) clears() bool {
	if !w.failing() || w.escaped != "" {
		return false
	}
	is, picking := w.frame(), w.multiSelectMode
	w.say("esc, on %q", w.failures.said())
	w.escs()
	if w.escaped != "" && w.only == nil && !w.finding() && !picking && is.form != previewBeside {
		if _, cmd := pressKeys(w.Model, keyEsc); !quits(cmd) {
			w.failf("a second esc on a failure doesn't quit")
		}
	}
	if now := w.frame(); now.high != is.high || now.filter != is.filter || now.typing != is.typing || w.multiSelectMode != picking || !slices.Equal(now.lines, is.lines) {
		w.failf("esc on a failure did more, from %v to %v", is.high, now.high)
	}
	w.viewed(is, w.frame())
	w.tally["failures answered"]++
	return true
}

// chooses is a key of the user's that may give them another list.
func (w *walk) chooses(name string, key tea.KeyPressMsg) {
	if key == keyEsc && (w.clears() || w.closesBeside()) {
		return
	}
	was := w.frame()
	w.say("%s", name)
	switch {
	case name != "/":
	case w.sessionList.FilterState() == list.Unfiltered:
		w.boxOn, w.chosen = cmp.Or(w.foldedIn, was.high), lineID{}
	default:
		w.chosen = cmp.Or(was.high, w.chosen)
	}
	w.send(key)
	is := w.frame()
	if was.typing && !is.typing {
		w.forget()
		w.leftIt()
	}
	if !takenAway(was, is) {
		w.chose(was, is, is.high)
		w.noteFold(was, is)
		return
	}
	left := w.chosen
	if !was.typing {
		left = cmp.Or(was.high, w.chosen)
		w.tally["filters cleared"]++
	}
	from := left
	if w.lineOf(is, left) == (lineID{}) {
		from = w.boxOn
	}
	to := w.lineOf(is, from)
	if to != (lineID{}) && is.high != to {
		w.failf("the filter taken away, the highlight went to %v, want %v", is.high, to)
	}
	awake := cmp.Or(left, w.lineOf(is, w.boxOn), w.boxOn)
	if left != (lineID{}) && is.high != left {
		w.tally["left the match"]++
	}
	w.chose(was, is, awake)
	was.cursor = from
	w.noteFold(was, is)
}

// lineOf is the line of is that id is on or has folded into, none where it has gone
// or is in a hidden group.
func (w *walk) lineOf(is frame, id lineID) lineID {
	if is.has(id) {
		return id
	}
	if into := w.headingOf(id); is.has(into) {
		return into
	}
	return lineID{}
}

// snooze presses z, which asks first of a session at work, or that nothing can tell of, and
// wakes one asleep.
func (w *walk) snooze() {
	key := press('z')
	if w.quieted(key.Text) {
		w.pressesOn(key)
		return
	}
	if on := w.frame().high; on.kind == lineSession && w.IntN(4) == 0 { // It turns with the key on its way.
		w.napsElsewhere(on.key)
	}
	if w.frame().high.kind != lineKilledSession && w.refused(key, noZ...) {
		return
	}
	is := w.frame()
	want := w.aimed(is)
	w.say("z on %v, for %v", is.high, want)
	w.zs(func() { w.asksZ(is, want, w.pictured(is).asleepIn(w.rowOf(want.key)), key) })
}

// zs is press, a z, held down maybe where it does something unasked.
func (w *walk) zs(press func()) {
	before := len(w.acts)
	if press(); len(w.acts) > before {
		w.keepsPressing(keyZ)
	}
}

// napsElsewhere puts the session name to sleep elsewhere, or wakes it.
func (w *walk) napsElsewhere(name string) {
	if !w.wakesElsewhere([]string{name}) {
		w.sleepElsewhere([]string{name})
	}
}

// sleepElsewhere puts each of names to sleep elsewhere.
func (w *walk) sleepElsewhere(names []string) {
	w.sessions = slices.Clone(w.sessions)
	for i := range w.sessions {
		if s := &w.sessions[i]; slices.Contains(names, s.Name) {
			s.Asleep, s.Snoozed = true, true
		}
	}
	w.say("%q sleep", names)
	w.lands(w.listing())
}

// kill presses k, which asks first as z does, or of one killed already to delete it.
func (w *walk) kill() {
	key := press('k')
	if w.quieted(key.Text) {
		w.pressesOn(key)
		return
	}
	if on := w.frame().high; w.asleep(on.key) && w.IntN(3) == 0 { // It wakes with the key on its way.
		w.wakesElsewhere([]string{on.key})
	}
	if w.refused(key, noKill...) {
		return
	}
	before, is := len(w.acts), w.frame()
	want := w.aimed(is)
	w.say("k on %v, for %v", is.high, want)
	if w.asksEnd(killing, is, want, key); len(w.acts) > before {
		w.keepsPressing(key)
	}
}

// lineCalled is the line of the session called name, one gone being none that was killed.
func (w *walk) lineCalled(name string) lineID {
	return cmp.Or(w.rowOf(name), Session{Name: name}).line()
}

func (w *walk) asleep(name string) bool {
	return slices.ContainsFunc(w.sessions, func(s Session) bool { return s.Name == name && s.Asleep })
}

// hides presses h on the list, which shows at once, or with any group hidden asks on the
// groups card for every one back.
func (w *walk) hides() {
	if len(w.hiddenGroups()) > 0 {
		w.showsHidden()
		return
	}
	if group := w.groupHere(); group != "" {
		w.hidesHere(group)
		return
	}
	is := w.frame()
	w.say("h, on nothing to hide")
	w.asks("", func() { w.send(keyH) })
	w.viewed(is, w.frame())
}

// opens puts a card, a prompt, help or the themes over the list.
func (w *walk) opens() {
	switch w.IntN(8) {
	case 0, 1:
		w.startsCard()
		return
	case 2:
		w.editsCard()
		return
	case 3, 4, 5:
		w.opensGroups()
		return
	}
	key := []tea.KeyPressMsg{press('?'), press('t'), press('k'), press('k'), press('r'), press('r')}[w.IntN(6)]
	switch {
	case key == press('k'):
		w.kill()
	case key == press('r') && w.frame().high.kind != lineKilledSession && w.refused(key, anyKill...):
	default:
		w.puts(key)
	}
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
	w.goesUnder(is)
	w.tally["covers"]++
}

// inThemes is a key, or a tap, on the themes, which only esc closes, and which changes
// nothing of the list under them.
func (w *walk) inThemes() {
	was := w.frame()
	key := []tea.KeyPressMsg{keyDown, keyDown, keyUp, pagesDown, keyEnter, press('d'), press('l'), press('k'), press('q'), keySlash, keySpace, keyEsc}[w.IntN(12)]
	if key == keyEsc {
		w.closes()
		w.tally["themes closed"]++
		return
	}
	w.say("%s on the themes", key)
	if w.IntN(3) == 0 {
		w.Model, _ = w.tap(w.IntN(w.termWidth), w.IntN(w.termHeight))
	}
	cmd := w.send(key)
	is := w.frame()
	if w.modal != modalThemes || cmd != nil || w.Selected() != "" || is.high != was.high || !slices.Equal(is.lines, was.lines) {
		w.failf("%s on the themes has modal %v up, %q opened, the highlight on %v, want it still on %v", key, w.modal, w.Selected(), is.high, was.high)
	}
	if row, on := w.themes.highlighted(); !on || row.Selectable() && row.Theme != w.themeState.active {
		w.failf("%s left the highlight on %q, the screen in another theme", key, row.Slug)
	}
	w.viewed(was, is)
	w.tally["keys on the themes"]++
}

// closes answers what is over the list, or leaves it, for a taken session's watch
// maybe. The esc of a prompt the picker opened on leaves for the session, so another key does.
func (w *walk) closes() {
	woken := w.modal == modalSignpost && w.where == Killed && w.IntN(2) == 0 && w.wakesElsewhere([]string{w.signposted})
	is, yes := w.frame(), w.IntN(2) == 0
	switch {
	case w.modal == modalSignpost && w.where != Ended && !woken && (yes || w.tally["watched"] < 2):
		w.taken = w.watchedLine()
		w.send(keySpace)
		w.say("the taken session watched")
		w.tally["watched"]++
		if now := w.frame(); now.high != w.taken || !w.whole() {
			w.failf("the watch of %v shows %v", w.taken, now.high)
		}
		w.last = nil
		w.forget()
		w.goesTo(w.taken)
		return
	case w.modal == modalSignpost:
		w.escsSignpost()
		w.say("and closed, on %v", w.frame().high)
		return
	case slices.Contains([]modalState{modalSnooze, modalKillConfirm, modalDelete}, w.modal) && (yes || w.endPrompt.by.Session != ""):
		w.confirmEnd(is)
		return
	case w.modal == modalRename && yes:
		w.confirmRename(is)
		return
	case (w.modal == modalKillSeveral || w.modal == modalSnoozeSeveral) && yes:
		w.confirmSeveral(is)
		return
	default:
		w.send(keyEsc)
	}
	w.uncovers(is)
	w.say("and closed, on %v", w.frame().high)
}

// leavesSignpost is Esc on the signpost, which has the list's cursor go to the session it is
// for, and is the list behind it then. was is that before.
func (w *walk) leavesSignpost(was frame) frame {
	taken := w.takenLine()
	w.send(keyEsc)
	is, line := w.frame(), w.sessionList.lineOf(taken)
	w.requireOnTaken(is.cursor)
	if stays := taken.kind.killed() || line == (lineID{}); stays && is.cursor != was.cursor {
		w.failf("esc on the signpost of %v took the cursor from %v to %v", taken, was.cursor, is.cursor)
	}
	if is.cursor != was.cursor {
		w.tally["cursors put back by a signpost"]++
	}
	w.foldsTaken(taken, line)
	w.choseBehind(was, is)
	return is
}

// waits is d going by.
func (w *walk) waits(d time.Duration) {
	w.pass(d)
	*w.watchedPicker.now = w.hand.now
}

func (w *walk) act() {
	w.waits([]time.Duration{0, 10, 40, 90, 140, 250, 400}[w.IntN(7)] * time.Millisecond)
	w.turns()
	w.terminalTurns()
	switch n := w.IntN(100); {
	case n < 22:
		w.change()
	case n < 26:
		w.say("resized")
		w.lands(tea.WindowSizeMsg{Width: w.width(), Height: 14 + w.IntN(26)})
	case len(w.doing) > 0 && n < 33:
		w.landsEnd()
	case len(w.landing) > 0 && n < 40:
		land := w.landing[0]
		w.landing = w.landing[1:]
		land()
	case !w.heard():
		if w.escHeard() && w.IntN(4) == 0 {
			w.leavesDeaf()
		}
	case w.modal == modalThemes:
		w.inThemes()
	case w.cardUp():
		w.inCard()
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
		case n < 86 && w.signpost.watching:
			w.takenEnds()
		case n < 86 && !w.multiSelectMode:
			w.snooze()
		case n < 90:
			w.helps()
		default:
			w.shuts([]tea.Msg{keySpace, keyEsc}[w.IntN(2)])
		}
	case w.typing():
		w.types()
	case w.failing() && n < 60 && w.clears():
	case w.only != nil && !w.multiSelectMode && !w.filtered() && n < 46:
		w.showsEvery()
	case w.only == nil && w.escaped == "" && w.tellsOfStop() && n < 45:
		w.answers()
	case n < 62:
		w.arrow()
	case n < 66:
		w.chooses("/", keySlash)
	case w.filtered() && n < 68:
		w.steps()
	case w.filtered() && n < 72:
		w.chooses("esc, the filter cleared", keyEsc)
	case w.multiSelectMode && n < 82:
		w.mark()
	case w.multiSelectMode && n < 90:
		w.pickActs()
	case w.multiSelectMode && n < 96:
		w.toggles()
	case w.multiSelectMode:
		w.chooses("esc, picking no more", keyEsc)
	case n < 67:
		w.steps()
	case n < 69:
		w.order()
	case n < 70 && w.IntN(2) == 0:
		w.killsKilled()
	case n < 70:
		w.foldsHere()
	case n < 73:
		w.toggles()
	case n < 75:
		w.hides()
	case n < 80:
		w.snooze()
	case n < 95:
		w.opens()
	default:
		want := w.aimed(w.frame())
		w.chooses("m", press('m'))
		if want.kind == lineKilledSession {
			want = lineID{}
		}
		if len(w.selectedSessions) > 1 || len(w.selectedSessions) == 1 && !w.IsSessionSelected(want.key) || len(w.selectedSessions) == 0 && want != (lineID{}) {
			w.failf("m marked %v, want %v", w.selectedSessions, want)
		}
	}
}

func (w *walk) filtered() bool {
	return !w.multiSelectMode && w.sessionList.FilterState() == list.FilterApplied
}

func (w *walk) types() {
	switch key := []tea.KeyPressMsg{press('0'), press('1'), press('2'), press('r'), press('r'), press(' '), press('?'), keyBackspace, keyTab, keyEnter, keyEsc, keyDown, keyUp}[w.IntN(13)]; key {
	case keyDown, keyUp:
		w.arrow()
	case keyTab, keyEnter:
		w.browses(key)
	default:
		text := w.sessionList.FilterValue()
		w.chooses("typed "+key.String(), key)
		if key.Text != "" && w.sessionList.FilterValue() != text+key.Text {
			w.failf("%s made %q of %q", key, w.sessionList.FilterValue(), text)
		}
	}
}

// mustCover is what the walks must have done, or the rules went untried.
var mustCover = []string{
	"arrows", "acted", "taps", "orders tapped", "orders chosen", "order s", "order tab", "order shift+tab", "order keys behind a filter", "covers", "marks", "snoozes", "snoozes asked of", "snoozes unasked", "renames",
	"kills", "kills asked of", "kills unasked", "ks held or doubled", "wakes", "several woken", "zs held or doubled", "zs on one seen asleep as it woke", "zs on one seen running as it slept", "kills of one seen asleep as it woke", "deletes of one brought back", "kills of one that woke", "deletes", "deletes asked of", "those killed folded", "asked for on its way out", "acts failed", "quit with sessions acted on", leftWithActs, "came back to sessions acted on",
	"previews", "previews closed by esc", "acted over the whole screen", "opened those marked", "opened those marked, over the whole screen", "fingers", "watched", "steps off a watch", "watches closed by the list", "deaf",
	"opened on the kill prompt", "opened killing a session", "opened on the snooze prompt", "opened on the taken screen", "opened on the killed screen", "opened on the session left", "signposts turned", "signposts turned to killed",
	"opened snoozing a session", "opened to snooze one that had ended", "snoozing screens asked of", "asked for from the snoozing screen", "esc heard at once",
	"snoozing screens", "snoozing screens that failed", "snoozing screens watched", "snoozing screens left", "cursors put back by a signpost",
	"opened on a filter", "opened on a filter nothing matches",
	"opened on the themes", "keys on the themes", "themes closed",
	"opened on the card", "opened on the card typed in", "commands cancelled", "typing cleared",
	"matches browsed", "headings folded", "headings tapped", "bands",
	"filters cleared", "left the match", "last matches gone", "back to a match renamed",
	"cards", "cards over cards", "folders started in", "folders tapped", "folders rested", "folders typed for", "arrows over the folders",
	"agents started", "agents asked of", "agents picked", "agents tapped", "agents left", "arrows over the agents",
	"groups shown alone", "alone, every line the same", "every group shown", "failures answered", "alone, gone elsewhere", "alone, hidden",
	"hidden groups looked in", "hidden groups folded", "groups hidden by h", "hidden groups shown by h", "groups looked in shown by h", "hidden groups shown by h, alone",
	"h on a group changed elsewhere", "folds of a heading changed elsewhere", "orders left from a hidden group by tap or shift+tab",
	"groups hidden elsewhere", "groups hidden elsewhere, highlighted", "groups shown elsewhere", "orders left from a hidden group",
	"groups tapped", "groups rested", "groups deleted", "prompts of a group gone",
	"marks turned", "the terminal turned",
	"one picked acted on", "several asked of", "several to kill", "several killed unasked", "several to snooze",
	"projects edited", "groups chosen", "projects renamed", "projects removed", "projects changed elsewhere",
}

// Changes, keys and taps at random, held to a model of the rules. No key or tap
// ever acts on what the user can't have meant, and none does nothing where the
// lists they may have been looking at agree on what it means.
func TestAListThatMovesUnderTheUser(t *testing.T) {
	const enough = 400
	if *seenSeed != 0 {
		newWalk(t, *seenSeed).walk()
		return
	}
	tally := map[string]int{}
	covered := func() bool {
		return !slices.ContainsFunc(mustCover, func(what string) bool { return tally[what] == 0 })
	}
	for i := 0; i < *seenWalks || !covered() && i < enough; i++ {
		w := newWalk(t, rand.Uint64N(1<<60)*landings+uint64(i%landings))
		w.walk()
		for what, n := range w.tally {
			tally[what] += n
		}
	}
	t.Logf("%v", tally)
	if !covered() {
		t.Errorf("%d walks left out some of %q", enough, mustCover)
	}
}

func (w *walk) walk() {
	w.goes(200)
	for tries := 30; tries > 0 && !w.comesBack(); tries-- {
		w.goes(1)
	}
	w.goes(100)
	w.leaves()
}

// turns is a frame's time being up, of the marks spinning now or of some that did, which
// changes nothing but the marks, whatever is up.
func (w *walk) turns() {
	if w.IntN(2) == 0 {
		return
	}
	was, before := w.Model, w.look()
	cmd := w.send(spinMsg{gen: was.spinner.gen - uint64(w.IntN(2))})
	w.requireStill("a mark turning", was, before)
	if w.asOf != was.asOf || w.watchGen != was.watchGen {
		w.failf("a mark turning began a watch or told the ages again")
	}
	if turned := w.spinner.frame != was.spinner.frame; turned != (cmd != nil) || turned && !was.spinner.spinning {
		w.failf("a tick turned the marks %v, another on its way %v, spinning %v", turned, cmd != nil, was.spinner.spinning)
	} else if turned {
		w.tally["marks turned"]++
	}
}

// requireStill holds what, none of the user's doing, to having changed nothing of what a
// key or a tap means, from was, whose list was before.
func (w *walk) requireStill(what string, was Model, before look) {
	w.Helper()
	if !reflect.DeepEqual(w.look(), before) {
		w.failf("%s made the list %+v, want it still %+v", what, w.look(), before)
	}
	if !reflect.DeepEqual(w.pictures, was.pictures) || w.lastDrawn != was.lastDrawn || w.Model.resting != was.resting || w.restBegan != was.restBegan || w.unheard != was.unheard {
		w.failf("%s left pictures, or a rest", what)
	}
	if w.begun != was.begun || w.modal != was.modal || w.opening.gen != was.opening.gen {
		w.failf("%s was taken for the user's own", what)
	}
}

// terminalTurns is the terminal telling of light or dark, or answering with its
// background, whatever is up: it changes the colours and nothing else, and those not
// while a theme is tried on.
func (w *walk) terminalTurns() {
	if w.IntN(8) != 0 {
		return
	}
	was, before := w.Model, w.look()
	member := was.themeState.inForceMode()
	if w.IntN(3) == 0 {
		w.send([]tea.Msg{saysDark, saysLight}[w.IntN(2)])
		w.requireStill("a report of the terminal's", was, before)
	} else {
		member = []theme.Member{theme.MemberDark, theme.MemberLight}[w.IntN(2)]
		if cmd := w.send(map[theme.Member]tea.Msg{theme.MemberDark: nowDark, theme.MemberLight: nowLight}[member]); cmd != nil {
			w.failf("the terminal turning asked for something")
		}
		w.requireStill("the terminal turning", was, before)
		if was.themeState.question.at.IsZero() {
			member = was.themeState.inForceMode()
		}
	}
	turned := member != was.themeState.inForceMode()
	want := was.themeState.active
	tried, on := was.themes.highlighted()
	if tryingOn := was.modal == modalThemes && on && tried.Selectable(); turned && !tryingOn {
		want = was.themeState.nomination.Select(member)
	}
	if w.themeState.active != want || w.themeState.inForceMode() != member {
		w.failf("the terminal turned %v, the themes up %v, leaving a canvas of %s in %v", member, was.modal == modalThemes, w.themeState.active.Canvas.Value, w.themeState.inForceMode())
	}
	if turned {
		w.tally["the terminal turned"]++
	}
}

// requireSpun holds the marks to spinning just while the screen draws one.
func (w *walk) requireSpun() {
	w.Helper()
	if drawn := drawsSpinner(w.Model); drawn != w.spinner.spinning {
		w.failf("the screen draws a mark that spins %v, but it ticks %v\n%s", drawn, w.spinner.spinning, ansi.Strip(w.View().Content))
	}
}

// goes takes steps of them, and besides, every so often, has a group hidden elsewhere, and
// visits a hidden one, which chance alone seldom comes to.
func (w *walk) goes(steps int) {
	const visits = 40
	for i := range steps {
		switch i % visits {
		case visits / 2:
			w.hidesElsewhere()
			w.probe()
		case visits - 1:
			if w.goesToHidden() {
				w.onHidden()
				w.probe()
			}
		}
		w.act()
		w.requireOnly()
		w.requireHeadings(w.Model, lineID{})
		if i%4 == 0 {
			w.requireSpun()
		}
		if i%25 == 0 && !w.covered() {
			w.requireDrawn(w.frame())
		}
		w.probe()
	}
}
