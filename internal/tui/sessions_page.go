package tui

import (
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// SessionsMsg is one read of the picker's rows.
type SessionsMsg struct {
	Sessions []Session
	Err      error

	afterRestore bool
	// beforeRestore marks the listing the loading page opened with, which
	// nothing but that page may take.
	beforeRestore bool
	// read is when the listing began, among every read the picker has made, and
	// stamp what the files behind the list stood at then.
	read  uint64
	stamp Stamp
	// Stop is the sessions' last stop, as the listing read it.
	Stop Stop
}

// sessionRows draws the list's rows as the model has it now.
func (m Model) sessionRows() sessionRows {
	return sessionRows{
		theme: m.themeState.active, colourless: m.colourless, now: m.asOf,
		picked: m.selectedSessions, gone: m.goneFlagged, stop: m.stop,
	}
}

// sessionsHeight is the rows the list has, with its header and its footer. That
// sits on the terminal's last row, so there is a gutter at the top alone.
func (m Model) sessionsHeight() int {
	_, h := m.termDims()
	return h - (h-m.contentHeight())/2
}

// blankOverFooter parts the list from the footer's rule, and blankUnderBand the
// notice band from the list.
const blankOverFooter, blankUnderBand = 1, 1

// applySessionListSize gives the list the rows the page's header, notice band
// and footer leave it, and the width its preview does.
func (m *Model) applySessionListSize() {
	m.sessionBandRows = m.sessionBandHeight()
	reserved := headerRows + m.sessionBandRows + blankOverFooter + footerRows
	m.sessionList.setSize(m.listWidth(), max(m.sessionsHeight()-reserved, 0))
}

// sessionBandHeight is measured off the very rows viewSessionList composes, so
// what is reserved is what is drawn.
func (m Model) sessionBandHeight() int {
	slot := m.renderSessionBandSlot()
	if slot == "" {
		return 0
	}
	return lipgloss.Height(slot)
}

// fitSessionList notes the rows of the band over the list, and gives the list its
// room again once that, or the preview beside it, has come or gone.
func (m *Model) fitSessionList() {
	rows := m.sessionBandHeight()
	if rows == m.sessionBandRows && m.listWidth() == m.sessionList.Width() {
		return
	}
	m.sessionBandRows = rows
	if m.sessionList.Width() > 0 {
		m.applySessionListSize()
	}
}

func (m Model) filteredSessions() []Session {
	return PickerSessions(m.sessions, m.currentSession)
}

func (m *Model) applySessions(sessions []Session) tea.Cmd {
	m.sessions, m.asOf = sessions, m.agesTime()
	m.pruneSelectionToLiveSessions()
	m.rebuildSessionList()
	return m.reconcileTaken()
}

// listReady reports whether the sessions and the projects have both been read, or
// one has failed: until then the list is left blank, so nothing drawn moves as
// the other lands.
func (m Model) listReady() bool { return m.listed && !m.projectsPending() }

func (m Model) projectsPending() bool { return m.projectStore != nil && !m.projectsLoaded }

// rebuildSessionList arranges the sessions again, by whatever has changed of
// them, their projects, the order or the folds.
func (m *Model) rebuildSessionList() {
	var sessions []Session
	if !m.projectsPending() {
		sessions = m.filteredSessions()
	}
	rows := make([]SessionItem, len(sessions))
	for i, s := range sessions {
		rows[i] = SessionItem{Session: s, Place: m.places.placeOf(s), Home: m.home}
	}
	m.sessionList.relist(arrange(rows, m.sessionListMode, m.folds.at(m.stop), m.hiddenGroups(), m.alone), m.cursorHeld())
	m.applySessionListSize()
}

// cursorHeld reports whether a re-list keeps the sessions' cursor on its
// session. Until the picker has settled on what it opens with, a cursor was put on
// the first row by no one, so it stays there whatever that comes to show, unless
// the user has begun or a prompt has opened on its session.
func (m Model) cursorHeld() bool {
	return m.openingSettled || m.begun || m.modal != modalNone
}

// moveSessionCursor puts the cursor on the session name, leaving it where it is
// when it isn't listed. One folded away has it on the line it folded into.
func (m *Model) moveSessionCursor(name string) {
	m.sessionList.moveTo(lineID{lineSession, name})
}

// A pure read — it never mutates state. Nil when no SessionLister is wired.
func (m Model) fetchSessionsCmd() tea.Cmd {
	if m.sessionLister == nil {
		return nil
	}
	return func() tea.Msg { return m.readListing() }
}

// applySessionsMsg takes in a listing. One begun before the last one taken in
// was, and landing after it, is of the past, and changes no row. One that fails
// before any answered ends the picker; once one has, a failed one keeps the rows
// it gave and settles the page as a success would, saying why, but not over a failure
// of what the user asked for, the more useful of the two.
func (m Model) applySessionsMsg(msg SessionsMsg) (Model, tea.Cmd) {
	if msg.beforeRestore && m.activePage != PageLoading {
		return m, nil
	}
	if msg.Err != nil && !m.listed {
		m.listErr = msg.Err
		if m.cardUp() {
			// A card needs no list, and closing the last one ends the picker.
			return m, nil
		}
		return m.quit()
	}
	var cmd tea.Cmd
	if msg.Err == nil && !outrun(m.sessionsRead, msg.read) {
		m.sessionsRead = max(m.sessionsRead, msg.read)
		m.listed, m.listErr = true, nil
		m.sessionsStamp = msg.stamp.Sessions
		m.takeInStop(msg.Stop)
		cmd = tea.Batch(m.applySessions(msg.Sessions), m.findPlaces())
	}
	if msg.Err != nil && m.failures.said() == "" {
		cmd = tea.Batch(cmd, m.setFlash(msg.Err.Error()))
	}

	// Behind a loading page only the listing taken after the restore settles the
	// picker; any before it gives rows alone.
	if m.activePage == PageLoading || m.restoreUnlisted() && !msg.afterRestore {
		return m, cmd
	}

	m.sessionsLoaded = true
	m.settleOpening()
	landingCmd := m.applyLanding()
	detectCmd := m.maybeDispatchDetectionCmd()
	return m, tea.Batch(cmd, landingCmd, detectCmd, m.watchSessions())
}

func (m Model) readListing() SessionsMsg {
	m.readings.noteListing(m.clock())
	msg := SessionsMsg{read: m.readings.begin(), stamp: m.stamp()}
	msg.Sessions, msg.Err = m.sessionLister.ListSessions()
	msg.Stop = m.readStop()
	return msg
}

func (m Model) chosenSession() (SessionItem, bool) {
	si, ok := m.chosenItem().(SessionItem)
	return si, ok
}

func (m Model) updateSessionList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.modal != modalNone {
		return m.updateModal(msg)
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// Burst input-lock: the picker is inert to row actions so nothing races the
		// completion handler's selection mutation. Must precede the flash-clear, the
		// SettingFilter guard, and the rune switch.
		if m.burstPending {
			if keyIsCtrlC(msg) || keyIsCode(msg, tea.KeyEscape) {
				return m.cancelBurst()
			}
			return m, nil
		}
		if _, said := m.openingClaim(); said && keyIsCode(msg, tea.KeyEscape) {
			m.dropOpen()
			return m, nil
		}
		if m.previewForm() == previewWhole {
			return m.updateWholePreview(msg)
		}
		// Esc dismisses the banner without falling through to the mode-exit branch,
		// so a second Esc exits the mode; every other actionable key clears the
		// banner and continues to its handler.
		if m.abortBannerText != "" && isActionableKey(msg) {
			dismissEsc := keyIsCode(msg, tea.KeyEscape)
			(&m).clearAbortBanner()
			if dismissEsc {
				return m, nil
			}
		}
		// The preview is the uppermost thing on the page, but for a filter's box, which
		// has the keys, and a failure still to be read, which has the first Esc.
		if keyIsCode(msg, tea.KeyEscape) && m.escClosesPreview() {
			if m.clearNotice(msg) {
				return m, nil
			}
			return m.togglePreview()
		}
		if m.answersAlone(msg) {
			m.showAlone(groupAlone{})
			return m, nil
		}
		if m.answersStop(msg) {
			return m.answerStop(), nil
		}
		// One key, one intent: clear the flash as a side effect and fall through to
		// the keystroke's normal handler, but for the Esc that answers the start-up
		// warnings.
		if m.clearNotice(msg) {
			return m, nil
		}
		if keyIsCtrlC(msg) {
			return m.quit()
		}
		if m.scrollPreview(msg) {
			return m, nil
		}
		// While finding, a letter is text to find by, and the rune cases below all
		// depend on this guard.
		if m.sessionList.SettingFilter() {
			return m.typeInFindBox(msg)
		}
		if isRuneKey(msg, "?") {
			m.modal, m.helpScroll = modalHelp, 0
			return m, nil
		}
		// Bound before the rune handlers so it never collides with them.
		if keyIsCode(msg, tea.KeySpace) {
			return m.togglePreview()
		}
		switch {
		case keyIsCode(msg, tea.KeyEscape):
			// Checked before the progressive-back filter branch: exiting the
			// mode outranks clearing the filter.
			if m.multiSelectMode {
				return m.exitMultiSelect(), nil
			}
			if m.sessionList.FilterState() == list.FilterApplied {
				break
			}
			return m.quit()
		case isRuneKey(msg, "q"):
			return m.quit()
		// Multi-select suppresses the row actions k/z/r/n/e — none compose with a
		// marked set, and n would quit the picker, silently discarding it. The arms
		// stay present so default-mode dispatch is unchanged.
		case isRuneKey(msg, killKey):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleKillKey()
		case isRuneKey(msg, snoozeKey):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleSnoozeKey()
		case isRuneKey(msg, renameKey):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleRenameKey()
		case isRuneKey(msg, "n"):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleNewSessionKey()
		case isRuneKey(msg, "e"):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleEditSessionProjectKey()
		case isRuneKey(msg, "s"), keyIsCode(msg, tea.KeyTab):
			return m.handleOrderKey(nextOrder(m.sessionListMode))
		case keyIsShiftTab(msg):
			return m.handleOrderKey(orderBefore(m.sessionListMode))
		case isRuneKey(msg, hideKey):
			return m.handleHideKey()
		case isRuneKey(msg, groupsKey):
			return m.handleGroupsKey()
		case isRuneKey(msg, "m"):
			return m.handleMultiSelectToggle()
		// Deliberately not suppressed in multi-select: the panel nests over
		// the mode with the marked set unaffected.
		case isRuneKey(msg, "t"):
			return m.handleThemePanelKey()
		case keyIsCode(msg, tea.KeyEnter):
			return m.handleListEnter()
		}
	}

	if by, ok := moveOf(msg); ok {
		m.step(by)
		m.sessionList.noteChosen()
		return m, nil
	}
	var cmd tea.Cmd
	m.sessionList, cmd = m.sessionList.Update(msg)
	return m, cmd
}

// handleListEnter opens the sessions marked in a pick, wherever the highlight is, and
// otherwise folds or opens a heading, and opens a session.
func (m Model) handleListEnter() (tea.Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.handleMultiSelectEnter()
	}
	if heading, ok := m.chosenItem().(HeadingItem); ok {
		return m.foldHeading(heading), nil
	}
	return m.handleSessionListEnter()
}

// handleOrderKey puts the list in order to. Behind a filter no order shows, so it does
// nothing.
func (m Model) handleOrderKey(to prefs.SessionListMode) (tea.Model, tea.Cmd) {
	if m.sessionList.searching() {
		return m, nil
	}
	return m.putInOrder(to), nil
}

// putInOrder steps the list to order, by every one between: what the cursor goes to
// where its line is in only some of them turns on the way there. Keeping the order is
// best-effort: a write that fails must not stop the change.
func (m Model) putInOrder(order prefs.SessionListMode) Model {
	for m.sessionListMode != order {
		m.sessionListMode = nextOrder(m.sessionListMode)
		m.rebuildSessionList()
		m.begun = true // As a press of s would leave it for the next.
	}
	if m.modePersister != nil {
		_ = m.modePersister.Save(order)
	}
	return m
}

func (m Model) handleSessionListEnter() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.openSession(si.Session.Name)
}

// With a modal open the page chrome is not composed at all: only the centred
// panel is returned, so no list rows or bands leak into the cleared view.
func (m Model) viewSessionList() string {
	width, height, th := m.contentWidth(), m.contentHeight(), m.themeState.active
	switch m.modal {
	case modalKillConfirm:
		return renderKillModalOnClearedCanvas(m.pendingKill, m.killFromInside, width, height, th, m.colourless)
	case modalTaken:
		return renderTakenModalOnClearedCanvas(m.takenSession.DisplayName(), m.takenBy, m.takenEnded, width, height, th, m.colourless)
	case modalSnooze:
		return renderSnoozeModalOnClearedCanvas(m.pendingSnooze, m.pendingWork, width, height, th, m.colourless)
	case modalRename:
		return renderRenameModalOnClearedCanvas(m.renameInput, m.renameTarget.DisplayName(), width, height, th, m.colourless)
	case modalHelp:
		return m.viewHelpModal()
	}
	if m.previewForm() == previewWhole {
		return m.viewWholePreview()
	}
	rows := []string{headerBlockUnder(m.sessionsHeader(), width, th, m.colourless)}
	if slot := m.renderSessionBandSlot(); slot != "" {
		rows = append(rows, slot)
	}
	if list := m.sessionListBody(); len(list) > 0 {
		if m.namesColumns() {
			last := len(rows) - 1
			rows[last] = overLastRow(rows[last], m.columnNamesRow())
		}
		if m.previewForm() == previewBeside {
			list = m.besideList(list)
		}
		rows = append(rows, strings.Join(list, "\n"))
	}
	for range blankOverFooter {
		rows = append(rows, blankCanvasRow(width, th, m.colourless))
	}
	rows = append(rows, m.sessionsFooter())
	return strings.Join(rows, "\n")
}

// namesColumns is whether the list's columns are named over its rows: where it has some,
// and no heading stands over them.
func (m Model) namesColumns() bool {
	return m.listReady() && !m.sessionList.headed() && len(m.sessionList.VisibleItems()) > 0
}

func (m Model) columnNamesRow() string {
	row := m.sessionRows().row(m.listWidth(), false)
	row.columnNames(m.sessionList.places())
	beside := m.contentWidth() - row.width
	return row.String() + blankCanvasRow(max(beside, 0), m.themeState.active, m.colourless)
}

// overLastRow is block with row in place of its last, a blank.
func overLastRow(block, row string) string {
	return block[:strings.LastIndex(block, "\n")+1] + row
}

// saysInList is text in place of the list's rows, height of them.
func (m Model) saysInList(text string, height int) []string {
	row := m.sessionRows().row(m.listWidth(), false)
	row.to(markColumn)
	row.putWithin(row.width, plain(textMuted), text)
	return append([]string{row.String()}, make([]string, height-1)...)
}

// sessionListBody is the list's rows, or what stands in their place when there
// are none.
func (m Model) sessionListBody() []string {
	height, th := m.sessionList.Height(), m.themeState.active
	switch {
	case height <= 0:
		return nil
	case m.sessionListNoMatches():
		body := renderNoMatchesBody(m.sessionList.FilterValue(), m.listWidth(), height, th, m.colourless)
		return strings.Split(body, "\n")
	case m.sessionListEmpty() && m.listReady():
		message := emptySessionsMessage
		if m.currentSession != "" {
			message = noOtherSessionsMessage
		}
		body := renderEmptyStateBody(emptySessionsGlyph, message, "", m.listWidth(), height, th, m.colourless)
		return strings.Split(body, "\n")
	case m.emptyAlone() != "":
		return m.saysInList(m.emptyAlone(), height)
	}
	return m.sessionRows().draw(m.sessionList)
}
