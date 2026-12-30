package tui

import (
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/project"
)

// quietCreator starts a session and keeps nothing of it.
type quietCreator struct{}

func (quietCreator) CreateFromDir(string, []string) (string, error) { return "made", nil }

// walkAgents are the agents a walk may have, two of one name.
var walkAgents = []config.Agent{{Name: "scribe", Run: "scribe"}, {Name: "mason", Run: "mason"}, {Name: "scribe", Run: "scribe --plan"}}

// agentHand is what the user may be aiming at on the card that asks which agent, for the
// folder dir.
type agentHand struct {
	cardHand
	dir string
}

// awaitFailure has word on its way that the failure now on screen has been there long
// enough.
func (w *walk) awaitFailure() {
	f := w.failures
	if !f.shown || f.lasted || f.gen == w.failure {
		return
	}
	w.failure = f.gen
	w.landing = append(w.landing, func() {
		w.say("the failure has been read: %q", f.said())
		w.lands(failureLastedMsg{f.gen})
	})
}

// awaitSaves waits for each change a key made to the projects to be stored, and has
// word of it on its way.
func (w *walk) awaitSaves() {
	for _, save := range w.saves {
		if w.saved[save] {
			continue
		}
		w.saved[save] = true
		if <-save.ended; save.err != nil {
			w.failf("%s wasn't %s: %v", save.what, save.done, save.err)
		}
		w.landing = append(w.landing, func() {
			w.say("%s is %s", save.what, save.done)
			w.lands(projectSavedMsg{save, w.readProjects()})
		})
	}
}

// projectsChange is a project's group, its last use, or whether it is stored at all, or
// whether a group is, changed elsewhere.
func (w *walk) projectsChange() {
	dirs := []string{acmeAPI, acmeSite, lumenApp, notes, "/acme/one", "/acme/two", "/acme/three", "/acme/four"}
	dir := dirs[w.IntN(len(dirs))]
	c := &w.stored.catalog
	c.Projects = slices.Clone(c.Projects)
	switch i := w.stored.at(dir); {
	case w.IntN(4) == 0, w.asked != "":
		w.groupsChange()
	case i < 0:
		w.say("%s is now a project", dir)
		c.Projects = append(c.Projects, project.Project{Path: dir, Name: path.Base(dir), LastUsed: w.hand.now})
	// One gone as a group is being named is shown until that lands, and its card opens
	// still, on a project it can keep nothing of.
	case w.IntN(3) == 0 && dir != w.edit.project.Path && w.beingNamed() == nil && len(c.Projects) > 2:
		w.say("%s is no project now", dir)
		c.Projects = slices.Delete(c.Projects, i, i+1)
	case w.IntN(2) == 0:
		group := []string{"", "acme", "Lumen"}[w.IntN(3)]
		w.say("%s is now in %q", dir, group)
		*c = c.Grouped(dir, group, project.SpelledDirKey)
	default:
		w.say("%s is used", dir)
		c.Projects[i].LastUsed = w.hand.now
	}
	slices.SortStableFunc(c.Projects, func(a, b project.Project) int { return b.LastUsed.Compare(a.LastUsed) })
	w.lands(w.readProjects())
	w.tally["projects changed elsewhere"]++
}

// opensCard notes the card open having been put over whatever was up.
func (w *walk) opensCard(open modalState) {
	w.stack = append(w.stack, open)
	w.requireStack()
}

// requireStack holds what is up to the cards opened and not closed since.
func (w *walk) requireStack() {
	w.Helper()
	open := modalNone
	if n := len(w.stack); n > 0 {
		open = w.stack[n-1]
	}
	if w.modal != open {
		w.failf("modal %v is up, want the last of %v", w.modal, w.stack)
	}
}

// startsCard opens the new-session card, whatever is highlighted and resting or not.
func (w *walk) startsCard() {
	is := w.frame()
	w.say("n")
	w.send(press('n'))
	w.goesUnder(is)
	w.opensCard(modalNewSession)
	w.cards.asked(w.foldersShown())
	w.requireFolder()
	w.tally["cards"]++
}

// editsCard opens the card of the highlighted session's project, where it has one.
func (w *walk) editsCard() {
	is := w.frame()
	want := w.projectOf(w.aimed(is))
	w.say("e on %v, for %q", is.high, want)
	w.send(press('e'))
	if want == "" {
		w.requireStack()
		w.chose(is, w.frame(), lineID{})
		return
	}
	w.goesUnder(is)
	w.edits(want)
}

// projectOf is the folder of the project the session id is in, where it is one.
func (w *walk) projectOf(id lineID) string {
	i := slices.IndexFunc(w.sessions, func(s Session) bool { return id == lineID{lineSession, s.Name} })
	if i < 0 || !w.isProject(w.sessions[i].Project) {
		return ""
	}
	return w.sessions[i].Project
}

// isProject is whether dir is a project as everything shows them, one stored again
// since the user's removal of it, still on its way, being none yet.
func (w *walk) isProject(dir string) bool {
	return slices.ContainsFunc(w.catalog.Projects, func(p project.Project) bool { return p.Path == dir })
}

// edits is the card of the project at dir having opened.
func (w *walk) edits(dir string) {
	w.opensCard(modalEditProject)
	if got := w.edit.project.Path; got != dir {
		w.failf("the card of %q opened, want that of %q", got, dir)
	}
	w.tally["projects edited"]++
}

func (w *walk) inCard() {
	switch w.modal {
	case modalNewSession:
		w.inNewSession()
	case modalAgents:
		w.inAgentPick()
	case modalEditProject:
		w.inProjectCard()
	case modalGroups:
		w.inGroups()
	case modalRemove:
		if w.asked != "" {
			w.inGroupRemoval()
			return
		}
		w.inRemoval()
	}
}

// keyed is a key in the card on top, which closes that many of the cards open. It
// reaches nothing under them, but that what it does to the projects changes the list,
// as the user's own doing.
func (w *walk) keyed(key tea.KeyPressMsg, closes int) {
	was, top, before := w.frame(), w.modal, len(w.acts)
	w.say("%q in modal %v", key.String(), top)
	w.send(key)
	is := w.frame()
	if w.Selected() != "" || len(w.acts) != before {
		w.failf("typed in a card, it selected %q and began %d things on sessions", w.Selected(), len(w.acts)-before)
	}
	w.requireKept(was, is)
	w.noteFold(was, is)
	w.viewed(was, is)
	w.choseBehind(was, is)
	if closes == 0 {
		return
	}
	w.stack = w.stack[:len(w.stack)-closes]
	w.requireStack()
	switch {
	case len(w.stack) == 0:
		w.uncovers(is)
		w.say("the cards are closed, on %v", is.high)
	case listsRows(w.modal):
		w.cards.uncovers(w.foldersShown(), w.hand.now)
		w.requireFolder()
	}
}

// listsRows is whether open is a card with a list of its own.
func listsRows(open modalState) bool { return open == modalNewSession || open == modalGroups }

// foldersShown is the list of the card on top, a group's or an agent's told by its row's
// key.
func (w *walk) foldersShown() folders {
	var v cardView
	var dirs []string
	switch w.modal {
	case modalNewSession:
		v, dirs = w.newSessionView(), w.offers().dirs
	case modalGroups:
		v, dirs = w.groupsView(), groupRowKeys(w.groupRows())
	case modalAgents:
		v, dirs = w.agentPickView(), w.agentRows()
	default:
		return folders{}
	}
	return folders{dirs: dirs, from: min(v.from, len(dirs)), to: min(v.to, len(dirs)), top: w.cardTop(v), width: w.termWidth}
}

func (w *walk) requireFolder() {
	w.Helper()
	got := w.newSession.list.at
	if w.modal == modalGroups {
		got = w.groups.list.at
	}
	if got != w.cards.at {
		w.failf("the card has %q highlighted, want %q, of %q", got, w.cards.at, w.foldersShown().dirs)
	}
}

func (w *walk) inNewSession() {
	was := w.foldersShown()
	switch n := w.IntN(20); {
	case n < 3 && w.newSession.input.Value() != "" && w.newSession.start.dir == "":
		w.clearsTyped(was)
		return
	case n < 3 && len(w.command) > 0:
		w.cancelsCommand()
		return
	case n < 3:
		w.keyed(keyEsc, 1)
		return
	case w.newSession.start.dir != "": // It takes no other key.
		w.keyed([]tea.KeyPressMsg{keyEnter, press('a'), keyDown, keyTab}[w.IntN(4)], 0)
	case n < 9:
		w.typesFolder()
		return
	case n < 13:
		by := []move{lineUp, lineDown, lineDown, pageUp, pageDown}[w.IntN(5)]
		w.cards.step(was, by, w.hand.now)
		w.keyed(walkKeys[by], 0)
		w.tally["arrows over the folders"]++
	case n < 17:
		if dir := w.cards.acts(w.hand.now); w.isProject(dir) {
			w.cards.under = &was
			w.keyed(keyTab, 0)
			w.edits(dir)
			w.tally["cards over cards"]++
			return
		}
		w.keyed(keyTab, 0)
	case n < 18:
		dir := w.cards.acts(w.hand.now)
		w.keyed(keyEnter, 0)
		w.startsIn(dir, config.Agent{})
	default:
		if w.asksAgent(was) {
			return
		}
	}
	w.requireStack()
	w.cards.own(was, w.foldersShown())
	w.requireFolder()
}

// clearsTyped is esc on the new-session card with something typed in it, which that alone
// goes from.
func (w *walk) clearsTyped(was folders) {
	text := w.newSession.input.Value()
	w.keyed(keyEsc, 0)
	w.requireStack()
	if got := w.newSession.input.Value(); got != "" || w.leaving {
		w.failf("esc left %q of what was typed, leaving %v", got, w.leaving)
	}
	if is := w.foldersShown(); strings.TrimSpace(text) == "" {
		w.cards.own(was, is)
	} else {
		w.cards.asked(is)
	}
	w.requireFolder()
	w.tally["typing cleared"]++
}

// cancelsCommand is esc on the card a command opened, which ends the picker. The next one
// opens on its list.
func (w *walk) cancelsCommand() {
	left, cmd := pressKeys(w.Model, keyEsc)
	if !quits(cmd) || left.Selected() != "" {
		w.failf("esc on a command's card quits %v, with %q selected", quits(cmd), left.Selected())
	}
	w.say("the command cancelled, and another picker opened")
	w.tally["commands cancelled"]++
	w.sits(func(*Model) {})
}

// asksAgent is Control + Return on the new-session card, or the key for a terminal that
// can't tell it, reporting whether it opened the card that asks which agent.
func (w *walk) asksAgent(was folders) bool {
	dir, agents := w.cards.acts(w.hand.now), w.agents
	if len(w.command) > 0 || len(agents) == 0 {
		dir = ""
	}
	key := []tea.KeyPressMsg{keyCtrlEnter, keyCtrlO}[w.IntN(2)]
	if dir == "" || len(agents) == 1 {
		w.keyed(key, 0)
		if dir == "" {
			agents = []config.Agent{{}}
		} else {
			w.tally["agents started"]++
		}
		w.startsIn(dir, agents[0])
		return false
	}
	w.cards.under = &was
	w.keyed(key, 0)
	w.opensCard(modalAgents)
	w.picks = agentHand{dir: dir}
	w.picks.asked(w.foldersShown())
	w.requireAgent()
	w.tally["agents asked of"]++
	return true
}

func (w *walk) requireAgent() {
	w.Helper()
	if got := w.agentPick; got.list.at != w.picks.at || got.dir != w.picks.dir {
		w.failf("the card has agent %q highlighted for %q, want %q for %q", got.list.at, got.dir, w.picks.at, w.picks.dir)
	}
}

// inAgentPick is a key, or a tap, on the card that asks which agent to start.
func (w *walk) inAgentPick() {
	was := w.foldersShown()
	switch n := w.IntN(10); {
	case n < 5:
		by := []move{lineUp, lineDown, lineDown, pageUp, pageDown}[w.IntN(5)]
		w.picks.step(was, by, w.hand.now)
		w.keyed(walkKeys[by], 0)
		w.tally["arrows over the agents"]++
	case n < 6: // It takes no other key, one held down since it opened the card among them.
		w.keyed([]tea.KeyPressMsg{keyCtrlEnter, keyCtrlO, press('a'), keyTab}[w.IntN(4)], 0)
	case n < 7:
		w.keyed(keyEsc, 1)
		w.tally["agents left"]++
		return
	default:
		if at := w.picks.acts(w.hand.now); at != "" {
			w.keyed(keyEnter, 1)
			w.startsIn(w.picks.dir, w.agents[slices.Index(was.dirs, at)])
			w.tally["agents picked"]++
			return
		}
		w.keyed(keyEnter, 0)
	}
	w.requireStack()
	w.picks.own(was, w.foldersShown())
	w.requireAgent()
}

// probeAgents taps the card that asks which agent, on a copy.
func (w *walk) probeAgents() {
	is := w.foldersShown()
	x, y := w.IntN(w.termWidth), w.IntN(w.termHeight)
	at := w.picks.tapped(is, x, y, w.hand.now)
	tapped, _ := w.tap(x, y)
	if at == "" {
		if tapped.modal != modalAgents || tapped.newSession.start != (startAsked{}) {
			w.failf("the tap at %d, %d on no agent did something, over modal %v", x, y, tapped.modal)
		}
		return
	}
	want := w.agents[slices.Index(is.dirs, at)]
	if got := tapped.newSession.start; tapped.modal != modalNewSession || got.dir != w.picks.dir || got.agent != want {
		w.failf("a tap at %d, %d started %q in %q, want %q in %q", x, y, got.agent.Name, got.dir, want.Name, w.picks.dir)
	}
	w.tally["agents tapped"]++
}

// startsIn is Enter having asked for a session in dir, none for nowhere, running agent.
// It starts, and is on the list once it has, though the user turns back.
func (w *walk) startsIn(dir string, agent config.Agent) {
	if got := w.newSession.start; got.dir != dir || got.agent != agent {
		w.failf("%q starts in %q, want %q in %q", got.agent.Name, got.dir, agent.Name, dir)
	}
	if dir == "" {
		return
	}
	w.landing = append(w.landing, func() {
		s := w.makes()
		s.Project, s.Asleep = dir, false
		w.say("%s has started in %s", s.Name, dir)
		w.sessions = append(slices.Clone(w.sessions), s)
		w.lands(w.listing())
	})
}

// typesFolder types in the new-session card, or takes back what was typed.
func (w *walk) typesFolder() {
	keys := []tea.KeyPressMsg{press('a'), press('o'), press('e'), press('z'), press('k'), press(' '), keyBackspace, keyBackspace, keyBackspace}
	was, text := w.foldersShown(), w.newSession.input.Value()
	w.keyed(keys[w.IntN(len(keys))], 0)
	w.requireStack()
	is := w.foldersShown()
	if strings.TrimSpace(w.newSession.input.Value()) == strings.TrimSpace(text) {
		w.cards.own(was, is)
	} else {
		w.cards.asked(is)
		w.tally["folders typed for"]++
	}
	w.requireFolder()
}

// inProjectCard is a key in a project's card. One typed in a field is text, but for
// Enter and Esc, which go no further than the field.
func (w *walk) inProjectCard() {
	typing, changes := w.edit.typing.on, len(w.stored.changes())
	keys := []tea.KeyPressMsg{keyTab, keyTab, keyTab, keyDown, keyUp, keyLeft, keyRight, keyRight, press('f'), press('x'), press('e'), keyEnter, press('d'), keyEsc}
	if typing {
		keys = []tea.KeyPressMsg{press('z'), press('k'), press('d'), press('y'), press(' '), keyBackspace, keyEnter, keyEnter, keyEsc}
	}
	key, closes := keys[w.IntN(len(keys))], 0
	if key == keyEsc && !typing {
		closes = 1
	}
	w.keyed(key, closes)
	if key == press('d') && !typing && w.edit.focus == editFieldName {
		w.opensCard(modalRemove)
	}
	w.requireStack()
	for _, change := range w.stored.changes()[changes:] {
		switch asked, _, _ := strings.Cut(change, " "); asked {
		case "set", "clear":
			w.tally["groups chosen"]++
		case "rename":
			w.tally["projects renamed"]++
		}
	}
}

// inRemoval answers the prompt that asks before a project goes, over its card.
func (w *walk) inRemoval() {
	dir := w.edit.project.Path
	switch w.IntN(4) {
	case 0:
		w.keyed([]tea.KeyPressMsg{press('k'), press('d'), keyEnter, keyTab}[w.IntN(4)], 0)
	case 1:
		w.keyed(keyEsc, 1)
	default:
		w.keyed(press('y'), 2)
		if w.stored.at(dir) >= 0 {
			w.failf("%s is still a project", dir)
		}
		w.tally["projects removed"]++
	}
	w.requireStack()
}

// probeCard presses Enter in the new-session card and taps a row, each on a copy, and
// holds a tap on any other card to doing nothing.
func (w *walk) probeCard() {
	if w.modal == modalAgents {
		w.probeAgents()
		return
	}
	x, y := w.IntN(w.termWidth), w.IntN(w.termHeight)
	tapped, cmd := w.tap(x, y)
	if w.modal == modalGroups && w.cards.resting(w.hand.now) {
		w.tally["groups rested"]++
	}
	if w.modal != modalNewSession || w.newSession.start.dir != "" {
		if tapped.modal != w.modal || tapped.Selected() != "" || cmd != nil || tapped.newSession.start != w.newSession.start {
			w.failf("the tap at %d, %d did something, over modal %v", x, y, w.modal)
		}
		return
	}
	is, now := w.foldersShown(), w.hand.now
	if got, want := tapped.newSession.start.dir, w.cards.tapped(is, x, y, now); got != want {
		w.failf("a tap at %d, %d started a session in %q, want %q, over %q from row %d", x, y, got, want, is.shown(), is.top)
	} else if want != "" {
		w.tally["folders tapped"]++
	}
	want := w.cards.acts(now)
	entered, _ := pressKeys(w.Model, keyEnter)
	if got := entered.newSession.start.dir; got != want {
		w.failf("Enter started a session in %q, want %q", got, want)
	}
	switch {
	case want != "":
		w.tally["folders started in"]++
	case w.cards.resting(now):
		w.tally["folders rested"]++
	}
}
