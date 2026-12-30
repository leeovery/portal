package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/config"
)

// newSession is the card that starts a session: what is typed in it, and the
// session it is starting.
type newSession struct {
	input textinput.Model
	// aliases are the folders the aliases name, each by the alias.
	aliases map[string]string
	// asOf is when the ages it shows are told as of.
	asOf time.Time

	// offered are the folders it offers, worked out once for each message, and list
	// which of them is highlighted, each told by its path.
	offered offeredFolders
	list    cardList

	// starts numbers the sessions asked for, the last being start.
	starts uint64
	start  startAsked
	note   cardNote
}

// startAsked is a session asked for: the folder, and gen, which tells it from
// any the user has since turned their back on. agent is what it starts, the zero one
// for none. One staged waits for the bootstrap.
type startAsked struct {
	dir    string
	agent  config.Agent
	gen    uint64
	staged bool
}

const (
	newSessionTitle       = "Start a new session"
	newSessionPlaceholder = "type a project, an alias or a path"
	newSessionWidth       = 80
	// mostStarts is how many folders the card shows at once.
	mostStarts = 14

	startStagedNote = "Finishing startup. Your session starts when it's done."
	startingNote    = "Starting %s in %s"
)

// newSessionKeys are the keys the card names. Esc first clears what is typed, and then on
// the card of a command cancels the command, and otherwise goes back.
func (m Model) newSessionKeys(pen cardPen) []keymapEntry {
	leave := "back"
	switch {
	case m.newSession.clears():
		leave = "clear"
	case len(m.command) > 0:
		leave = "cancel"
	}
	start, out := keymapEntry{Key: "⏎", Action: "start"}, keymapEntry{Key: "esc", Action: leave}
	keys := []keymapEntry{start}
	if hint, ok := m.agentHint(pen, start, out); ok {
		keys = append(keys, hint)
	}
	return append(keys, keymapEntry{Key: "↑↓", Action: "move"}, keymapEntry{Key: "⇥", Action: "edit project"}, out)
}

// clears is whether Esc clears what is typed. With a session starting it is that the user
// turns their back on.
func (s newSession) clears() bool { return s.input.Value() != "" && s.start.dir == "" }

func (m Model) handleNewSessionKey() (tea.Model, tea.Cmd) {
	if m.sessionCreator == nil {
		return m, nil
	}
	m.openNewSession("")
	return m, nil
}

// openNewSession opens the card with text typed in it. A read of the disk still
// to answer is not asked again.
func (m *Model) openNewSession(text string) {
	input := stillInput()
	input.Focus()
	input.SetValue(text)
	m.newSession, m.reads = m.newSession.cleared(), m.reads.cleared()
	m.newSession.input, m.newSession.asOf = input, m.agesTime()
	m.newSession.list.ask()
	m.readAliases()
	m.openCard(modalNewSession)
}

// uncoverNewSession is the card shown again as one open over it closes.
func (m *Model) uncoverNewSession() {
	m.newSession.list.uncovered = true
	m.readAliases()
}

func (m *Model) readAliases() {
	if m.aliasEditor == nil {
		return
	}
	aliases, err := m.aliasEditor.Load()
	if err != nil {
		m.newSession.note = cardNote{text: fmt.Sprintf("couldn't read the aliases: %v", err), amiss: true}
	}
	m.newSession.aliases = make(map[string]string, len(aliases))
	for name, path := range aliases {
		if dir, ok := m.fullPath(path); ok {
			m.newSession.aliases[name] = dir
		}
	}
}

// cleared is the card with nothing on it but how many sessions it has asked for.
func (s newSession) cleared() newSession { return newSession{starts: s.starts} }

func (m Model) updateNewSession(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if keyIsCode(pressed, tea.KeyEscape) {
			if m.newSession.clears() {
				m.clearNewSession()
				return m, nil
			}
			return m.leaveNewSession()
		}
		if m.newSession.start.dir != "" {
			return m, nil
		}
		m.newSession.note = cardNote{}
		switch {
		case keyIsCode(pressed, tea.KeyEnter):
			return m.startChosen()
		case startsAgent(pressed):
			return m.startWithAgent()
		case keyIsCode(pressed, tea.KeyTab):
			return m.editChosenStart()
		}
		if by, ok := moveOf(pressed); ok {
			m.newSession.list.step(m.offers().dirs, by, m.clock())
			return m, nil
		}
	}
	if m.newSession.start.dir != "" {
		return m, nil
	}
	return m.typeInNewSession(msg)
}

func (m *Model) clearNewSession() {
	was := m.newSession.input.Value()
	m.newSession.input.SetValue("")
	m.newSession.note = cardNote{}
	m.newSession.askSince(was)
}

// askSince has the folders offered anew where what is typed is no longer was.
func (s *newSession) askSince(was string) {
	if strings.TrimSpace(s.input.Value()) != strings.TrimSpace(was) {
		s.list.ask()
	}
}

// leaveNewSession is Esc on the card with nothing typed, which goes back to what it was opened over. A
// command's card was opened over nothing, so leaving that leaves Portal, a session
// already starting seen through as at any quit.
func (m Model) leaveNewSession() (tea.Model, tea.Cmd) {
	if len(m.command) > 0 {
		return m.quit()
	}
	cmd := m.closeCard()
	return m, cmd
}

func (m Model) typeInNewSession(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := &m.newSession
	was := s.input.Value()
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	s.askSince(was)
	return m, cmd
}

// startChosen starts a session in the folder highlighted.
func (m Model) startChosen() (tea.Model, tea.Cmd) {
	f, ok := m.chosenStart()
	if !ok {
		return m, nil
	}
	return m.startIn(f.dir, config.Agent{})
}

// startIn starts a session in dir, running agent, or for the zero one the command the
// picker was given, or a shell.
func (m Model) startIn(dir string, agent config.Agent) (tea.Model, tea.Cmd) {
	m.newSession.starts++
	s := &m.newSession
	s.start = startAsked{dir: dir, agent: agent, gen: m.newSession.starts, staged: m.bootstrapInFlight()}
	if s.start.staged {
		s.note = cardNote{text: startStagedNote}
		return m, nil
	}
	cmd := m.startAsked()
	return m, cmd
}

// startAsked makes the session the card asked for.
func (m *Model) startAsked() tea.Cmd {
	s := &m.newSession
	s.start.staged = false
	what, command, folder := "a session", m.command, oneLine(m.shortDir(s.start.dir))
	if agent := s.start.agent; agent != (config.Agent{}) {
		room := m.cardPen(newSessionWidth).room() - ansi.StringWidth(fmt.Sprintf(startingNote, "", folder))
		what, command = cutCells(agent.Name, max(room, leastStartName), "…"), []string{agent.Run}
	}
	s.note = cardNote{text: fmt.Sprintf(startingNote, what, folder)}
	return m.mintSession(s.start, command)
}

// startStaged makes the session a pick asked for while the bootstrap ran, nil
// for none.
func (m *Model) startStaged() tea.Cmd {
	if !m.newSession.start.staged {
		return nil
	}
	return m.startAsked()
}

// startWanted reports whether the session asked for as gen is what the user
// still waits on.
func (m Model) startWanted(gen uint64) bool {
	return m.newSession.start.dir != "" && m.newSession.start.gen == gen
}

func (m Model) editChosenStart() (tea.Model, tea.Cmd) {
	f, ok := m.chosenStart()
	if !ok || m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}
	p, stored := m.projectAt(f.placed)
	if !stored {
		m.newSession.note = cardNote{text: m.nothingToEdit(oneLine(f.name)), amiss: true}
		return m, nil
	}
	return m.editProjectOf(p)
}

// chosenStart is the folder a key acts on: the one highlighted, unless something
// other than the user has only now put it there. The very path typed is always
// what they meant.
func (m Model) chosenStart() (startFolder, bool) {
	offered := m.offers()
	i := m.newSession.list.row(offered.dirs)
	if i < 0 {
		return startFolder{}, false
	}
	f := m.told(offered.folders[i])
	return f, f.typed || !m.newSession.list.rests(m.clock())
}

// settleNewSession settles the card under what msg brought, returning what it has
// to ask of the disk. A path typed that has yet to answer highlights nothing, and
// nor does anything typed before the projects it may be meant for are read.
func (m *Model) settleNewSession(msg tea.Msg) tea.Cmd {
	m.newSession.offered = m.workOutOffered()
	l, offered := &m.newSession.list, m.newSession.offered
	if i := m.startAt(offered.folders, l.at); i >= 0 {
		l.at = offered.dirs[i]
	}
	m.settleList(l, offered.dirs, !m.typedPathUntold(m.newSession.input.Value()) && !m.projectsToCome(), m.newSessionView, msg)
	return m.askFolders()
}

func (m Model) viewNewSession() string { return m.viewCard(m.newSessionView()) }

// newSessionView is the card as the screen has room for it.
func (m Model) newSessionView() cardView {
	pen := m.cardPen(newSessionWidth)
	return pen.view(m.newSessionCard(pen), modalRoom(m.contentHeight()))
}

func (m Model) newSessionCard(pen cardPen) card {
	s, offered := m.newSession, m.offers()
	c := card{
		title: []inkedText{{bold(textPrimary), newSessionTitle}}, head: []string{pen.promptBox(s.input, newSessionPlaceholder)},
		most: mostStarts, keys: m.newSessionKeys(pen),
	}
	if len(m.command) > 0 {
		c.title = append(c.title, inkedText{bold(textPrimary), " to run "}, inkedText{plain(accentAttention), oneLine(strings.Join(m.command, " "))})
	}
	c.note = m.cardSaysOfProjects(s.note)
	if len(offered.folders) == 0 {
		c.rows = 1
		c.row = func(int) string { return pen.says(inkedText{plain(textMuted), " " + m.nothingToStart()}) }
		return c
	}
	columns := offered.columns(pen)
	c.lists(s.list, offered.dirs, func(i int) string {
		f := m.told(offered.folders[i])
		return pen.listed(f.dir == s.list.at, func(row *rowCells) { m.drawStart(row, f, columns) })
	})
	return c
}

// oneLine is text with nothing in it that would move what is drawn around it.
func oneLine(text string) string {
	printed := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))
	return strings.Join(strings.Fields(printed), " ")
}

// nothingToStart says why the card offers no folder.
func (m Model) nothingToStart() string {
	text := m.newSession.input.Value()
	if why, isPath := m.nothingAtPath(text); isPath || text == "" {
		return why
	}
	return "Nothing matches"
}

// tapInNewSession starts a session in the folder tapped, unless one is being
// started.
func (m Model) tapInNewSession() (tea.Model, tea.Cmd) {
	if m.newSession.start.dir != "" {
		return m, nil
	}
	m.newSession.note = cardNote{}
	return m.startChosen()
}
