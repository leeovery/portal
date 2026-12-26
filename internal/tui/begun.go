package tui

import (
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// The picker takes keys before it has settled on its opening page, since the
// projects, or the listing taken after a restore, may still be on their way.
// Once the user has done anything in it, the page and the cursor are theirs.

// posture is everything a first act in the picker can change without a command
// to run: any later one follows an act that changed one of these.
type posture struct {
	page        page
	modal       modalState
	themePanel  bool
	mode        prefs.SessionListMode
	rows        int
	preview     previewPosture
	multiSelect bool
	warnings    int
	flash       string
	sessions    listPosture
	projects    listPosture
}

type previewPosture struct {
	form previewForm
	top  int
}

type listPosture struct {
	row    int
	state  list.FilterState
	filter string
}

func (m Model) posture() posture {
	return posture{
		page:        m.activePage,
		modal:       m.modal,
		themePanel:  m.themePanel.open,
		mode:        m.sessionListMode,
		rows:        len(m.sessionList.VisibleItems()),
		preview:     previewPosture{m.previewForm(), m.preview.top},
		multiSelect: m.multiSelectMode,
		warnings:    len(m.bufferedWarnings),
		flash:       m.flashText,
		sessions:    postureOf(m.sessionList),
		projects:    postureOf(m.projectList),
	}
}

// filterable is what either page's list says of itself.
type filterable interface {
	Index() int
	FilterState() list.FilterState
	FilterValue() string
}

func postureOf(l filterable) listPosture {
	return listPosture{row: l.Index(), state: l.FilterState(), filter: l.FilterValue()}
}

// begunBy marks the picker begun where msg is the user's and was acted on: it
// ran a command or changed the picker's posture. A key bound to nothing, or
// dropped, is no act.
func begunBy(msg tea.Msg, before posture, model tea.Model, cmd tea.Cmd) tea.Model {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
	default:
		return model
	}
	m := model.(Model)
	m.begun = m.begun || cmd != nil || m.posture() != before
	return m
}

// noteRowSeen notes, ahead of each message, the row the page on screen has under
// its cursor. Taken before the message that settles the picker, it leaves out a
// row that message itself brings, which no one has seen.
func (m *Model) noteRowSeen() {
	if m.defaultPageEvaluated || m.modal != modalNone {
		return
	}
	switch m.activePage {
	case PageSessions:
		m.sessionsSeen = m.sessionsSeen || m.sessionList.SelectedItem() != nil
	case PageProjects:
		m.projectsSeen = m.projectsSeen || m.projectList.SelectedItem() != nil
	}
}
