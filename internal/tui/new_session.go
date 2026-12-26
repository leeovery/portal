package tui

import (
	"fmt"
	"maps"
	"slices"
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

	// at is the folder highlighted, empty for none, and offset the first one in
	// view.
	at     string
	offset int
	// typed is that the user has just typed, or opened the card, so the first folder
	// found is what they asked for.
	typed bool
	// shown is the folders in view, changed when something other than the user last
	// changed them, and resting until when Enter waits, since it may have been
	// meant for the folder highlighted before.
	shown            []string
	changed, resting time.Time
	// pressed is the folder a press landed on, awaiting its release.
	pressed string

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
	m.newSession.input, m.newSession.asOf, m.newSession.typed = input, m.agesTime(), true
	m.readAliases()
	m.modal = modalNewSession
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

// closeNewSession goes back to the list. A listing that failed under the card,
// with none before it, leaves no list to go back to.
func (m Model) closeNewSession() (tea.Model, tea.Cmd) {
	m.modal = modalNone
	m.newSession = m.newSession.cleared()
	if m.listErr != nil {
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updateNewSession(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if keyIsCode(pressed, tea.KeyEscape) {
			return m.closeNewSession()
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
			m.moveStart(by)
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
		s.at, s.offset, s.typed = "", 0, true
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
	i := m.startAt(folders, m.newSession.at)
	if i < 0 {
		return startFolder{}, false
	}
	f := folders[i]
	return f, f.typed || !m.clock().Before(m.newSession.resting)
}

// moveStart moves the highlight, past either end to the other. One soon after
// the folders changed may be on its way to another than it finds, so Enter waits.
func (m *Model) moveStart(by move) {
	folders := m.startFolders()
	if len(folders) == 0 {
		return
	}
	s := &m.newSession
	at, last := m.startAt(folders, s.at), len(folders)-1
	switch by {
	case lineUp:
		at--
		if at < 0 {
			at = last
		}
	case lineDown:
		at = (at + 1) % len(folders)
	case pageUp:
		at = max(at-max(len(s.shown), 1), 0)
	case pageDown:
		at = min(at+max(len(s.shown), 1), last)
	}
	s.at, s.typed, s.resting = folders[at].dir, false, time.Time{}
	if now := m.clock(); now.Before(s.changed.Add(moveSettle)) {
		s.resting = now.Add(moveSettle)
	}
}

// settleNewSession settles the card under what msg brought, returning what it has
// to ask of the disk. What is highlighted stays so for as long as it is offered.
// Where it no longer is, or nothing was, the first folder is; Enter then waits
// unless the user has typed, since they haven't seen it there.
func (m *Model) settleNewSession(msg tea.Msg) tea.Cmd {
	if m.modal != modalNewSession {
		return nil
	}
	s := &m.newSession
	folders := m.startFolders()
	i := m.startAt(folders, s.at)
	if i < 0 && len(folders) > 0 && !m.typedPathUntold() {
		i = 0
		if !s.typed {
			s.resting = m.clock().Add(moveSettle)
		}
	}
	s.at, s.typed = "", false
	if i >= 0 {
		s.at = folders[i].dir
	}
	v := m.newSessionView(folders)
	s.offset = v.from
	var shown []string
	for _, f := range folders[min(v.from, len(folders)):min(v.to, len(folders))] {
		shown = append(shown, f.dir)
	}
	if !usersOwn(msg) && !slices.Equal(shown, s.shown) {
		s.changed = m.clock()
	}
	s.shown = shown
	return m.askFolders()
}

// newSessionView is the card as the screen has room for it.
func (m Model) newSessionView(folders []startFolder) cardView {
	pen := m.cardPen(newSessionWidth)
	return pen.view(m.newSessionCard(pen, folders), modalRoom(m.contentHeight()))
}

func (m Model) newSessionCard(pen cardPen, folders []startFolder) card {
	s := m.newSession
	at := max(m.startAt(folders, s.at), 0)
	c := card{
		title: []inkedText{{bold(textPrimary), newSessionTitle}}, head: []string{m.newSessionBox(pen)},
		most: mostStarts, offset: s.offset, from: at, to: at + 1, note: s.note, keys: newSessionKeys,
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
	c.rows = len(folders)
	c.row = func(i int) string {
		f := folders[i]
		return pen.listed(f.dir == s.at, func(row *rowCells) { m.drawStart(row, f, columns) })
	}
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

// newSessionPointer does with the card what a wheel and a tap do with a list.
func (m Model) newSessionPointer(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	s := &m.newSession
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		s.pressed = ""
		if msg.Button == tea.MouseLeft {
			s.pressed = m.startOn(msg.Y)
		}
	case tea.MouseReleaseMsg:
		pressed := s.pressed
		s.pressed = ""
		if pressed == "" || s.start.dir != "" || m.startOn(msg.Y) != pressed {
			return m, nil
		}
		s.at, s.note, s.resting = pressed, cardNote{}, time.Time{}
		return m.startChosen()
	}
	return m, nil
}

// startOn is the folder on the row y of the screen, empty for none, and while the
// folders have only now changed, since the finger may have been on its way to
// another.
func (m Model) startOn(y int) string {
	folders := m.startFolders()
	i := m.cardRowAt(m.newSessionView(folders), y)
	if i < 0 || i >= len(folders) || m.clock().Before(m.newSession.changed.Add(moveSettle)) {
		return ""
	}
	return folders[i].dir
}
