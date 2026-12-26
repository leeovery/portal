package tui

import (
	"errors"
	"slices"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

func newProjectList() list.Model {
	l := list.New(nil, ProjectDelegate{}, 0, 0)
	l.Title = "Projects"
	l.DisableQuitKeybindings()
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.SetStatusBarItemName("project", "saved projects")
	l.SetShowHelp(false)
	l.KeyMap.ShowFullHelp.Unbind()
	l.KeyMap.CloseFullHelp.Unbind()
	pinArrowOnlyNav(&l.KeyMap)
	l.InfiniteScrolling = true
	return l
}

func (m *Model) applyProjectCanvasMode() {
	delegate := ProjectDelegate{Theme: m.themeState.active, Colourless: m.colourless}
	applyPageListCanvasMode(&m.projectList, delegate, m.themeState.active, m.colourless)
}

// Owns the Projects height budget: header, footer and band are reserved here,
// each against the same width as this size-apply.
func (m *Model) applyProjectListSize(width, height int) {
	reserved := m.headerHeight(width) + m.projectFooterHeight(width) + m.projectBandHeight()
	m.applyListSize(&m.projectList, width, height, reserved)
}

// Measured against the same entries, width and mode the render uses, so budget
// and render agree exactly — blocked state included.
func (m Model) projectFooterHeight(width int) int {
	return lipgloss.Height(renderProjectsFooter(m.projectsHelpKeymap(), width, m.themeState.active, m.colourless))
}

// Measured off renderProjectBandSlot — the same block viewProjectList composes —
// so the reserved rows are by construction what is inserted.
func (m Model) projectBandHeight() int {
	slot := m.renderProjectBandSlot()
	if slot == "" {
		return 0
	}
	return lipgloss.Height(slot)
}

// setCatalog takes in the projects as they are stored.
func (m *Model) setCatalog(stored project.Catalog) {
	m.storedCatalog = stored
	m.showCatalog()
}

// showCatalog has everything read the projects with what is being saved of them
// made, and what is worked out from them follow.
func (m *Model) showCatalog() { m.showNamed(renames{}) }

// showNamed is showCatalog as the saves that landed gave and took back renames.
func (m *Model) showNamed(renames renames) {
	m.catalog = m.withSaves(&renames)
	m.projectIndex = project.NewIndexBy(m.catalog, m.keyOf)
	for _, n := range slices.Concat(renames.back, renames.given) {
		m.follow(n)
	}
	m.tellCards()
}

// showProjects is showCatalog, both pages' rows following.
func (m *Model) showProjects() {
	m.showCatalog()
	relist(&m.projectList, ProjectsToListItems(m.catalog.Projects), true)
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

// applyProjectsLoaded takes in a load of the projects. A failed one keeps the
// rows it gave, and flashes only over rows, since a page with none says it in
// their place, and where no save's failure is to be said, which is the more useful
// of the two. One that began before the last to land changes nothing, nor does one
// while a group is being named, since it can't tell that from another of the name.
func (m Model) applyProjectsLoaded(msg ProjectsLoadedMsg) (Model, tea.Cmd) {
	var failure error
	m.projectsLoaded = true
	outrun := m.naming() || m.readings.outrun(&m.projectsRead, msg.read)
	if !outrun {
		m.projectsErr, m.projectsStamp = msg.Err, msg.stamp.Projects
	}
	switch {
	case outrun:
	case msg.Err == nil:
		m.setCatalog(project.Catalog{Projects: msg.Projects, Groups: msg.Groups})
		m.forgetFoldsGone()
		relist(&m.projectList, ProjectsToListItems(m.catalog.Projects), true)
		if m.termWidth > 0 || m.termHeight > 0 {
			m.applyProjectListSize(m.contentWidth(), m.contentHeight())
		}
	case m.failures.said() == "" && len(m.projectList.Items()) > 0:
		message, _ := projectsFault(msg.Err)
		failure = errors.New(message)
	}
	var cmd tea.Cmd
	if failure != nil {
		cmd = m.sayFailed(failure)
	}
	if !outrun {
		// The sessions are placed by their projects, and wait for the first read.
		m.rebuildSessionList()
	}
	m.evaluateDefaultPage()
	landingCmd := m.applyLanding()
	return m, tea.Batch(cmd, landingCmd, m.findKeys(), m.watchSessions())
}

func (m Model) chosenProject() (ProjectItem, bool) {
	pi, ok := m.chosenItem().(ProjectItem)
	return pi, ok
}

func (m Model) updateProjectsPage(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.modal != modalNone {
		return m.updateModal(msg)
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// One key, one intent: an actionable key clears the flash as a side effect
		// and deliberately falls through to its normal handler, but for the Esc that
		// answers the start-up warnings. Keep this in the same position as
		// updateSessionList's clear or the rule forks per page.
		if m.clearNotice(msg) {
			return m, nil
		}
		if keyIsCtrlC(msg) {
			return m, tea.Quit
		}
		if m.projectList.SettingFilter() {
			break
		}
		// Opening our modal also consumes the key, so bubbles/list never toggles
		// its own help.
		if isRuneKey(msg, "?") {
			m.modal, m.helpScroll = modalHelp, 0
			return m, nil
		}
		switch {
		case keyIsCode(msg, tea.KeyEscape):
			if m.projectList.FilterState() == list.FilterApplied {
				break
			}
			return m, tea.Quit
		case isRuneKey(msg, "q"):
			return m, tea.Quit
		case isRuneKey(msg, "x"):
			m.activePage = PageSessions
			// Read again, so what changed meanwhile shows on return.
			return m, m.fetchSessionsCmd()
		case isRuneKey(msg, "n"):
			return m.handleNewSessionKey()
		case isRuneKey(msg, "d"):
			return m.handleDeleteProjectKey()
		case isRuneKey(msg, "e"):
			return m.handleEditProjectKey()
		// Below the SettingFilter guard, so t stays a literal filter character
		// while the / input is focused — as on Sessions.
		case isRuneKey(msg, "t"):
			return m.handleThemePanelKey()
		case keyIsCode(msg, tea.KeyEnter):
			return m.handleProjectEnter()
		}
	}

	if by, ok := moveOf(msg); ok && !m.projectList.SettingFilter() {
		m.step(by)
		return m, nil
	}
	return m, updateList(&m.projectList, msg)
}

func (m Model) handleProjectEnter() (tea.Model, tea.Cmd) {
	pi, ok := m.chosenProject()
	if !ok {
		return m, nil
	}
	if m.sessionCreator == nil {
		return m, nil
	}
	cmd := m.mintSession(pi.Project.Path, 0)
	return m, cmd
}

// With a modal open the page chrome is not composed at all: only the centred
// panel is returned, and the outer fill paints the cleared backdrop.
func (m Model) viewProjectList() string {
	if m.modal == modalHelp {
		return m.viewHelpModal()
	}
	listView := m.projectList.View()
	listView = m.applyProjectsSectionHeader(listView)
	if message, hint, ok := m.emptyProjectsText(); ok {
		listView = m.replaceListBodyWithEmptyState(listView, m.projectList.Height(), emptyProjectsGlyph, message, hint)
	}
	footer := m.renderProjectsFooterForFilterState()
	header := m.renderHeader()
	if slot := m.renderProjectBandSlot(); slot != "" {
		return lipgloss.JoinVertical(lipgloss.Left, header, slot, listView, footer)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, listView, footer)
}

// Both the composition and the height reserve consume this, so the reserved rows
// and the rendered ones cannot drift.
func (m Model) renderProjectBandSlot() string {
	band := m.renderActiveProjectNoticeBand()
	if band == "" {
		return ""
	}
	blank := blankCanvasRow(m.contentWidth(), m.themeState.active, m.colourless)
	return lipgloss.JoinVertical(lipgloss.Left, band, blank)
}

// Replacing the title row's content rather than inserting a row keeps the
// pagination invariant exact. While the filter input is active that line is the
// input itself, so it is left untouched.
func (m Model) applyProjectsSectionHeader(listView string) string {
	if m.projectList.FilterState() == list.Filtering {
		return listView
	}
	if m.projectList.FilterState() == list.FilterApplied {
		return replaceHeaderLine(listView, renderFilterQueryHeader(
			m.projectList.FilterValue(),
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	return replaceHeaderLine(listView, renderProjectsSectionHeader(
		m.visibleProjectRowCount(),
		m.contentWidth(),
		m.themeState.active,
		m.colourless,
	))
}

// Visible rows, so an applied filter is reflected in the section header.
func (m Model) visibleProjectRowCount() int {
	return len(m.projectList.VisibleItems())
}

// Every variant is the same height, so the swap is height-neutral against the
// reserved budget.
func (m Model) renderProjectsFooterForFilterState() string {
	switch m.projectList.FilterState() {
	case list.Filtering:
		return renderFilteringFooter(m.contentWidth(), m.themeState.active, m.colourless)
	case list.FilterApplied:
		return renderProjectsFilterAppliedFooter(m.contentWidth(), m.themeState.active, m.colourless)
	default:
		if m.projectListEmpty() {
			return renderEmptyProjectsFooter(m.contentWidth(), m.themeState.active, m.colourless)
		}
		return renderProjectsFooter(m.projectsHelpKeymap(), m.contentWidth(), m.themeState.active, m.colourless)
	}
}
