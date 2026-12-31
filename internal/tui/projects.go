package tui

import (
	"errors"
	"io/fs"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

type ProjectsLoadedMsg struct {
	Projects []project.Project
	Groups   []project.Group
	Err      error

	// read is when the load began, among every read the picker has made, and
	// stamp what the files behind the list stood at then.
	read  uint64
	stamp Stamp
}

// setCatalog takes in the projects as they are stored.
func (m *Model) setCatalog(stored project.Catalog) {
	hidden := slices.Concat(hiddenLines(m.storedCatalog), hiddenLines(m.catalog))
	m.storedCatalog = stored
	m.showCatalog()
	m.shutNewlyHidden(hidden)
}

// showCatalog has everything read the projects with what is being saved of them
// made, but for a group's name, and what is worked out from them follow.
func (m *Model) showCatalog() {
	// The index keeps its key, and m.keyOf would keep with it the whole Model it is taken
	// from, whose own index keeps the one before that.
	key := keyedBy(m.dirKeys)
	m.catalog = m.storedCatalog
	for _, save := range m.saves {
		if save.naming == (naming{}) {
			m.catalog = save.show(m.catalog, key)
		}
	}
	m.places.index, m.alone = project.NewIndexBy(m.catalog, key), m.alone.within(m.catalog)
	m.tellCards()
}

// showProjects is showCatalog, the list's rows following.
func (m *Model) showProjects() {
	m.showCatalog()
	m.rebuildSessionList()
}

func (m Model) loadProjects() tea.Cmd {
	if m.projectStore == nil {
		return nil
	}
	return func() tea.Msg { return m.readProjects() }
}

// pruneProjects drops the projects whose folder has gone, and reads them again
// if any had. It looks at each on the disk, which a dead mount can hold for
// good, so nothing waits for it.
func (m Model) pruneProjects() tea.Cmd {
	if m.projectStore == nil {
		return nil
	}
	return func() tea.Msg {
		if gone, err := m.projectStore.CleanStale(); err != nil || len(gone) == 0 {
			return nil
		}
		return m.readProjects()
	}
}

// readProjects is the projects as stored now.
func (m Model) readProjects() ProjectsLoadedMsg {
	read, stamp := m.readings.begin(), m.stamp()
	c, err := m.projectStore.Load()
	return ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups, Err: err, read: read, stamp: stamp}
}

// applyProjectsLoaded takes in a load of the projects. A failed one keeps those
// there are, saying so where there are any, since with none the new-session card
// does in their place, and where no save's failure is to be said, which is the more
// useful of the two. One that began before the last good one to land changes
// nothing, nor does one while a group is being named (group_naming.go).
func (m Model) applyProjectsLoaded(msg ProjectsLoadedMsg) (Model, tea.Cmd) {
	late := m.beingNamed() != nil || outrun(m.projectsRead, msg.read)
	if !late {
		m.projectsLoaded = true
		m.projectsErr, m.projectsStamp = msg.Err, msg.stamp.Projects
	}
	var cmd tea.Cmd
	switch {
	case late:
	case msg.Err == nil:
		alone := m.alone
		m.projectsRead = max(m.projectsRead, msg.read)
		m.setCatalog(project.Catalog{Projects: msg.Projects, Groups: msg.Groups})
		m.forgetFoldsGone()
		m.tellAloneGone(alone)
	case m.failures.said() == "" && len(m.catalog.Projects) > 0:
		message, _ := projectsFault(msg.Err)
		cmd = m.sayFailed(errors.New(message))
	}
	if !late {
		// The sessions are placed by their projects, and wait for the first read.
		m.rebuildSessionList()
	}
	m.settleOpening()
	landingCmd := m.applyLanding()
	return m, tea.Batch(cmd, landingCmd, m.findKeys(), m.watchSessions())
}

const projectsUnreadMessage = "Portal can't read projects.json"

const projectsMalformedMessage = "Portal can't make sense of projects.json"

const projectsMalformedHint = "Run portal doctor to see why · it's left alone until it's mended"

// projectsUnread is projectsFault in one line.
func projectsUnread(err error) string {
	message, hint := projectsFault(err)
	return message + ": " + hint
}

// projectsFault words why the projects could not be read. Neither a decoder's
// reason nor a path error's own text, which leads with the path, is sure to fit
// the card: doctor gives the first, and only the second's cause is said.
func projectsFault(err error) (message, hint string) {
	if errors.Is(err, project.ErrMalformed) {
		return projectsMalformedMessage, projectsMalformedHint
	}
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return projectsUnreadMessage, pathErr.Err.Error()
	}
	return projectsUnreadMessage, err.Error()
}
