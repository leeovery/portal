package tui

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// newSession is the card that starts a session: what is typed in it, what the
// disk has said of the folders it offers, and the session it is starting.
type newSession struct {
	input   textinput.Model
	aliases map[string]string
	// asOf is when the ages it shows are told as of.
	asOf time.Time

	// list is the folders offered, each by its path.
	list cardList

	// looks is what is at each path asked after, and inside the folders in each
	// folder read. asking and askingTyped are the reads that have yet to answer, of
	// what is stored and of what is typed.
	looks               map[string]FolderLook
	inside              map[string][]string
	asking, askingTyped map[string]bool

	start startAsked
	note  cardNote
}

// startAsked is a session asked for: the folder, and gen, which tells it from
// any the user has since turned their back on. One staged waits for the
// bootstrap.
type startAsked struct {
	dir    string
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
	startingNote    = "Starting a session in %s"
)

var newSessionKeys = []keymapEntry{
	{Key: "⏎", Action: "start"}, {Key: "↑↓", Action: "move"},
	{Key: "⇥", Action: "edit project"}, {Key: "esc", Action: "back"},
}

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
	m.newSession = m.newSession.cleared()
	m.newSession.input, m.newSession.asOf = input, m.agesTime()
	m.newSession.list.ask()
	m.readAliases()
	m.openCard(modalNewSession)
}

func (m *Model) readAliases() {
	if m.aliasEditor == nil {
		return
	}
	aliases, err := m.aliasEditor.Load()
	if err != nil {
		m.newSession.note = cardNote{text: fmt.Sprintf("couldn't read the aliases: %v", err), amiss: true}
	}
	m.newSession.aliases = maps.Clone(aliases)
}

// cleared is the card with nothing on it but the reads still to answer.
func (s newSession) cleared() newSession {
	return newSession{asking: s.asking, askingTyped: s.askingTyped}
}

func (m Model) updateNewSession(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if keyIsCode(pressed, tea.KeyEscape) {
			m.newSession = m.newSession.cleared()
			return m, m.closeCard()
		}
		if m.newSession.start.dir != "" {
			return m, nil
		}
		m.newSession.note = cardNote{}
		switch {
		case keyIsCode(pressed, tea.KeyEnter):
			return m.startChosen()
		case keyIsCode(pressed, tea.KeyTab):
			return m.editChosenStart()
		}
		if by, ok := moveOf(pressed); ok {
			m.newSession.list.step(dirsOf(m.startFolders()), by, m.clock())
			return m, nil
		}
	}
	if m.newSession.start.dir != "" {
		return m, nil
	}
	return m.typeInNewSession(msg)
}

func (m Model) typeInNewSession(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := &m.newSession
	was := s.input.Value()
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	if s.input.Value() != was {
		s.list.ask()
	}
	return m, cmd
}

// startChosen starts a session in the folder highlighted.
func (m Model) startChosen() (tea.Model, tea.Cmd) {
	f, ok := m.chosenStart()
	if !ok {
		return m, nil
	}
	m.openGen++
	s := &m.newSession
	s.start = startAsked{dir: f.dir, gen: m.openGen, staged: m.bootstrapInFlight()}
	if s.start.staged {
		s.note = cardNote{text: startStagedNote}
		return m, nil
	}
	return m, m.startAsked()
}

// startAsked makes the session the card asked for.
func (m *Model) startAsked() tea.Cmd {
	s := &m.newSession
	s.start.staged = false
	s.note = cardNote{text: fmt.Sprintf(startingNote, m.shortDir(s.start.dir))}
	return m.mintSession(s.start.dir, s.start.gen)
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

// startFailed says in the card why it started nothing, its keys taken again.
func (m *Model) startFailed(err error) {
	m.newSession.start = startAsked{}
	m.newSession.note = cardNote{text: fmt.Sprintf(MintFailedFlash, err), amiss: true}
}

func (m Model) editChosenStart() (tea.Model, tea.Cmd) {
	f, ok := m.chosenStart()
	if !ok || m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}
	if !f.stored {
		m.newSession.note = cardNote{text: fmt.Sprintf(notAProject, f.name), amiss: true}
		return m, nil
	}
	return m.editProjectOf(f.project)
}

// chosenStart is the folder a key acts on: the one highlighted, unless something
// other than the user has only now put it there. The very path typed is always
// what they meant.
func (m Model) chosenStart() (startFolder, bool) {
	folders := m.startFolders()
	i := m.newSession.list.row(dirsOf(folders))
	if i < 0 {
		return startFolder{}, false
	}
	f := folders[i]
	return f, f.typed || !m.newSession.list.rests(m.clock())
}

// settleNewSession settles the card under what msg brought, returning what it has
// to ask of the disk. A path typed that has yet to answer highlights nothing.
func (m *Model) settleNewSession(msg tea.Msg) tea.Cmd {
	l, folders := &m.newSession.list, m.startFolders()
	if i := m.startAt(folders, l.at); i >= 0 {
		l.at = folders[i].dir
	}
	m.settleList(l, dirsOf(folders), !m.typedPathUntold(), func() cardView { return m.newSessionView(folders) }, msg)
	return m.askFolders()
}

func (m Model) viewNewSession() string { return m.viewCard(m.newSessionView(m.startFolders())) }

// newSessionView is the card as the screen has room for it.
func (m Model) newSessionView(folders []startFolder) cardView {
	pen := m.cardPen(newSessionWidth)
	return pen.view(m.newSessionCard(pen, folders), modalRoom(m.contentHeight()))
}

func (m Model) newSessionCard(pen cardPen, folders []startFolder) card {
	s := m.newSession
	c := card{
		title: []inkedText{{bold(textPrimary), newSessionTitle}}, head: []string{m.newSessionBox(pen)},
		most: mostStarts, note: s.note, keys: newSessionKeys,
	}
	if len(m.command) > 0 {
		c.title = append(c.title, inkedText{plain(textMuted), " to run "}, inkedText{plain(accentAttention), oneLine(m.command)})
	}
	if c.note.text == "" && m.projectsErr != nil {
		message, hint := projectsFault(m.projectsErr)
		c.note = cardNote{text: message + ": " + hint, amiss: true}
	}
	if len(folders) == 0 {
		c.rows = 1
		c.row = func(int) string { return pen.says(inkedText{plain(textMuted), " " + m.nothingToStart()}) }
		return c
	}
	columns := m.startColumns(pen)
	c.lists(s.list, dirsOf(folders), func(i int) string {
		f := folders[i]
		return pen.listed(f.dir == s.list.at, func(row *rowCells) { m.drawStart(row, f, columns) })
	})
	return c
}

func oneLine(command []string) string {
	return strings.Join(strings.Fields(ansi.Strip(strings.Join(command, " "))), " ")
}

func (m Model) newSessionBox(pen cardPen) string {
	input := m.newSession.input
	row := pen.row(pen.room(), false)
	row.put(bold(accentKey), filterPromptPrefix)
	row.cells.WriteString(pen.typed(input.Value(), input.Position(), pen.room()-row.at, bold(accentPrimary)))
	if input.Value() == "" {
		row.put(plain(textSubtle), " "+newSessionPlaceholder)
	}
	return pen.holds(ansi.Truncate(row.cells.String(), pen.room(), ""))
}

// nothingToStart says why the card offers no folder.
func (m Model) nothingToStart() string {
	path, isPath := m.typedPath()
	switch look := m.newSession.looks[path]; {
	case isPath && look == "":
		return "Looking for that folder"
	case isPath && look == FolderUntold:
		return "Portal can't read that folder"
	case isPath:
		return "No folder there"
	case m.newSession.input.Value() == "":
		return ""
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
