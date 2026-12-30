package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// cardKind is what a card or its prompt is to the rest of the picker: all of it
// but view and update may be nil, for one that has no such thing.
type cardKind struct {
	view   func(Model) string
	update func(Model, tea.Msg) (tea.Model, tea.Cmd)
	// settle is for after every message while the card is on top, returning what it
	// has to ask.
	settle func(*Model, tea.Msg) tea.Cmd
	// loaded is for each time the projects are read, or are shown otherwise, whatever
	// is open over the card.
	loaded func(*Model)
	// naming is what a group is named in, and named for as a name given to one here
	// is stored, before loaded.
	naming func(*Model) *typing
	named  func(*Model, naming)
	// back is for as the card is shown again, what was open over it having closed,
	// and clear leaves nothing of it as it closes itself.
	back, clear func(*Model)
	// note is where the card says why what was asked of it didn't happen, and typing
	// whether a key now goes into a field of it.
	note   func(*Model) *cardNote
	typing func(Model) bool
	// list is what a wheel and a tap go to, and tapped what a tap on its row does,
	// nil where it only highlights it.
	list   func(*Model) *cardList
	tapped func(Model) (tea.Model, tea.Cmd)
	// over is where the card stands over the page, which goes on showing round it: nil
	// for one that clears it.
	over func(Model) placedPanel
}

// cardOf is what open is as a card, false where it is no card. Every card, and
// every prompt over one, is here and named nowhere else.
func cardOf(open modalState) (cardKind, bool) {
	switch open {
	case modalNewSession:
		return cardKind{
			view: Model.viewNewSession, update: Model.updateNewSession, settle: (*Model).settleNewSession,
			back:   (*Model).uncoverNewSession,
			clear:  func(m *Model) { m.newSession, m.reads = m.newSession.cleared(), m.reads.cleared() },
			note:   func(m *Model) *cardNote { return &m.newSession.note },
			typing: func(m Model) bool { return m.newSession.start.dir == "" },
			list:   func(m *Model) *cardList { return &m.newSession.list },
			tapped: Model.tapInNewSession,
		}, true
	case modalAgents:
		return cardKind{
			view: Model.viewAgentPick, update: Model.updateAgentPick, settle: (*Model).settleAgentPick,
			clear:  func(m *Model) { m.agentPick = agentPick{} },
			note:   func(m *Model) *cardNote { return &m.agentPick.note },
			list:   func(m *Model) *cardList { return &m.agentPick.list },
			tapped: Model.startPicked,
		}, true
	case modalEditProject:
		return cardKind{
			view: Model.viewProjectCard, update: Model.updateProjectCard, loaded: (*Model).refreshProjectCard,
			naming: func(m *Model) *typing { return &m.edit.typing },
			named:  (*Model).leaveNewGroupMade,
			clear:  func(m *Model) { m.edit = projectEdit{} },
			note:   func(m *Model) *cardNote { return &m.edit.note },
			typing: func(m Model) bool { return m.edit.typing.on },
		}, true
	case modalGroups:
		return cardKind{
			view: Model.viewGroups, update: Model.updateGroups, settle: (*Model).settleGroups,
			named: (*Model).renameGroupRow,
			clear: func(m *Model) { m.groups = groupsCard{} },
			note:  func(m *Model) *cardNote { return &m.groups.note },
			list:  func(m *Model) *cardList { return &m.groups.list },
		}, true
	case modalEditGroup:
		return cardKind{
			view: Model.viewGroupCard, update: Model.updateGroupCard, loaded: (*Model).refreshGroupCard,
			naming: func(m *Model) *typing { return &m.group.typing },
			named:  (*Model).nameCardsGroup,
			clear:  func(m *Model) { m.group = groupEdit{} },
			note:   func(m *Model) *cardNote { return &m.group.note },
			typing: func(m Model) bool { return m.group.typing.on },
		}, true
	case modalLinkFolder:
		return cardKind{
			view: Model.viewLinkCard, update: Model.updateLinkCard, settle: (*Model).settleLinkCard,
			clear:  func(m *Model) { m.link, m.reads = folderLink{}, m.reads.cleared() },
			note:   func(m *Model) *cardNote { return &m.link.note },
			typing: func(Model) bool { return true },
			list:   func(m *Model) *cardList { return &m.link.list },
			tapped: Model.linkTapped,
		}, true
	case modalRemove:
		return cardKind{
			view: Model.viewRemoval, update: Model.updateRemoval, loaded: (*Model).followRemoval,
			clear: func(m *Model) { m.removing = removal{} },
		}, true
	case modalThemes:
		// It has no note: the page's band goes on saying what fails elsewhere.
		return cardKind{
			view: Model.viewThemes, update: Model.updateThemes, settle: (*Model).settleThemes,
			clear:  (*Model).clearThemes,
			list:   func(m *Model) *cardList { return &m.themes.list },
			tapped: Model.tapTheme,
			over:   Model.placedThemes,
		}, true
	}
	return cardKind{}, false
}

// openCard opens a card, or a prompt, over whatever is open, which closing it goes
// back to.
func (m *Model) openCard(open modalState) {
	if m.modal != modalNone {
		m.under = append(slices.Clone(m.under), m.modal)
	}
	m.modal = open
}

// closeCard goes back to what the card on top was opened over. A listing that
// failed with a card up, and none before it, leaves no list to go back to.
func (m *Model) closeCard() tea.Cmd {
	m.clearCard(m.modal)
	m.modal = modalNone
	if last := len(m.under) - 1; last >= 0 {
		m.modal, m.under = m.under[last], m.under[:last]
	}
	kind, _ := cardOf(m.modal)
	if kind.back != nil {
		kind.back(m)
	}
	if kind.list != nil {
		kind.list(m).uncovered = true
	}
	var cmd tea.Cmd
	if m.modal == modalNone && m.listErr != nil {
		*m, cmd = m.quit()
	}
	return cmd
}

// closeEveryCard leaves nothing open.
func (m *Model) closeEveryCard() {
	for _, open := range m.opened() {
		m.clearCard(open)
	}
	m.modal, m.under = modalNone, nil
}

func (m *Model) clearCard(open modalState) {
	if kind, _ := cardOf(open); kind.clear != nil {
		kind.clear(m)
	}
}

// tellCards has each card open follow the projects.
func (m *Model) tellCards() {
	for _, open := range m.opened() {
		if kind, _ := cardOf(open); kind.loaded != nil {
			kind.loaded(m)
		}
	}
}

// cardUp reports whether a card is open.
func (m Model) cardUp() bool {
	return slices.ContainsFunc(m.opened(), func(open modalState) bool {
		_, card := cardOf(open)
		return card
	})
}

// opened is every modal open, the one on top first.
func (m Model) opened() []modalState {
	opened := append(slices.Clone(m.under), m.modal)
	slices.Reverse(opened)
	return opened
}

// noteCard is where the topmost card that says things says them, nil where none
// is open.
func (m *Model) noteCard() *cardNote {
	for _, open := range m.opened() {
		if kind, _ := cardOf(open); kind.note != nil {
			return kind.note(m)
		}
	}
	return nil
}

// cardSays is what a card with own to say says: that, being about the last key
// pressed in it, or else why one was refused, why something before that failed, or
// what is still being saved.
func (m Model) cardSays(own cardNote) cardNote {
	switch refused, failed := m.saysForName(), m.failures.said(); {
	case own.text != "":
		return own
	case refused != "":
		return cardNote{text: refused}
	case failed != "":
		return cardNote{text: failed, amiss: true}
	}
	return cardNote{text: m.stillSaving()}
}

// cardSaysOfProjects is cardSays, or with nothing to say, why the projects a card
// lists couldn't be read.
func (m Model) cardSaysOfProjects(own cardNote) cardNote {
	note := m.cardSays(own)
	if note.text == "" && m.projectsErr != nil {
		note = cardNote{text: projectsUnread(m.projectsErr), amiss: true}
	}
	return note
}

// pageShows reports whether the page is drawn, with nothing over it or a card that
// clears none of it.
func (m Model) pageShows() bool {
	kind, _ := cardOf(m.modal)
	return m.modal == modalNone || kind.over != nil
}

func (m *Model) settleCard(msg tea.Msg) tea.Cmd {
	if kind, _ := cardOf(m.modal); kind.settle != nil {
		return kind.settle(m, msg)
	}
	return nil
}

// pointAtCard does with a card's list what a tap does with the page's.
func (m Model) pointAtCard(kind cardKind, msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if kind.list == nil {
		return m, nil
	}
	l := kind.list(&m)
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		l.press(msg, m.clock())
	case tea.MouseReleaseMsg:
		if l.release(msg) && kind.tapped != nil {
			return kind.tapped(m)
		}
	}
	return m, nil
}
