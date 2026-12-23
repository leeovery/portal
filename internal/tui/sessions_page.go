package tui

import (
	"cmp"
	"slices"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// Pending is the pending-resume set read with Sessions. Err never carries the
// pending read's failure, so a failed pending read never quits the picker.
type SessionsMsg struct {
	Sessions []Session
	Pending  map[string]struct{}
	Err      error

	afterRestore bool
	// beforeRestore marks the listing the loading page opened with, which
	// nothing but that page may take.
	beforeRestore bool
	// actionErr is the failure of the row action this listing follows.
	actionErr error
}

const (
	currentSessionOpen  = " (current: "
	currentSessionClose = ")"
)

// sessionListTitleForMode names the mode and the session the picker runs
// inside. A label is any text, so it is cut as the rows cut theirs to keep the
// title within width cells, and left out when not one cell of it fits; a
// width of zero or less bounds nothing.
func sessionListTitleForMode(mode prefs.SessionListMode, currentSession string, width int) string {
	var base string
	switch mode {
	case prefs.ModeByProject:
		base = "Sessions — by project"
	case prefs.ModeByTag:
		base = "Sessions — by tag"
	default:
		base = "Sessions"
	}
	if currentSession == "" {
		return base
	}
	shown := currentSession
	if width > 0 {
		shown = truncateToCells(currentSession, width-lipgloss.Width(base+currentSessionOpen+currentSessionClose))
	}
	if shown == "" {
		return base
	}
	return base + currentSessionOpen + shown + currentSessionClose
}

func (m *Model) setSessionListTitle() {
	m.sessionList.Title = sessionListTitleForMode(m.sessionListMode, m.currentSessionShown(), m.sessionList.Width())
}

// The built-in help renderer is disabled — Portal renders its own footer.
func newSessionList(items []list.Item) list.Model {
	l := list.New(items, SessionDelegate{}, 0, 0)
	l.Title = "Sessions"
	l.DisableQuitKeybindings()
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.SetStatusBarItemName("session", "sessions running")
	l.SetShowHelp(false)
	l.KeyMap.ShowFullHelp.Unbind()
	l.KeyMap.CloseFullHelp.Unbind()
	pinArrowOnlyNav(&l.KeyMap)
	l.InfiniteScrolling = true
	return l
}

func (m *Model) sessionDelegate() SessionDelegate {
	return SessionDelegate{
		Theme:       m.themeState.active,
		Colourless:  m.colourless,
		MultiSelect: m.multiSelectMode,
		ShowDir:     m.searchForm,
		Selected:    m.selectedSessions,
		GoneFlagged: m.goneFlagged,
		Pending:     m.pendingSessions,
		Home:        m.home,
	}
}

// A marked-set mutation is invisible until the delegate is re-pointed at the
// live set — call this after mutating it.
func (m *Model) refreshSessionDelegate() {
	m.sessionList.SetDelegate(m.sessionDelegate())
}

// Owns the Sessions height budget: header, footer and any active notice band are
// reserved here as counted rows, so the composed view never overflows termH.
// Each reserve resolves against the same width as this size-apply.
func (m *Model) applySessionListSize(width, height int) {
	reserved := m.sessionBandHeight() + m.headerHeight(width) + m.sessionFooterHeight(width)
	m.applyListSize(&m.sessionList, width, height, reserved)
	m.setSessionListTitle()
}

// Measured against the same entries, width and mode the render uses, so budget
// and render agree exactly — including in a blocked state.
func (m Model) sessionFooterHeight(width int) int {
	return lipgloss.Height(renderSessionsFooter(m.sessionsHelpKeymap(), width, m.themeState.active, m.colourless))
}

// Measured off renderSessionBandSlot — the same block viewSessionList composes —
// so the reserved rows are by construction what is inserted.
func (m *Model) sessionBandHeight() int {
	slot := m.renderSessionBandSlot()
	if slot == "" {
		return 0
	}
	return lipgloss.Height(slot)
}

// currentSessionShown is what the title names the session the picker runs
// inside by: its row's text, though the list leaves the row out, or its name
// until the listing holds it.
func (m Model) currentSessionShown() string {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == m.currentSession })
	if i < 0 {
		return m.currentSession
	}
	return m.sessions[i].DisplayName()
}

func (m Model) filteredSessions() []Session {
	return PickerSessions(m.sessions, m.currentSession)
}

func (m *Model) applySessions(sessions []Session, pending map[string]struct{}) tea.Cmd {
	m.sessions = sessions
	// A guess derived for the previous list must not outlive it.
	m.derivedDirs = nil
	m.applyPendingSessions(pending)
	// Prune before the rebuild so the refreshed set feeds the delegate's ●.
	m.pruneSelectionToLiveSessions()
	m.rebuildSessionList()
	return m.reconcileTaken()
}

// Leaves the items alone, so rows, order, cursor and filter stay put.
func (m *Model) applyPendingSessions(pending map[string]struct{}) {
	m.pendingSessions = pending
	m.refreshSessionDelegate()
}

func (m *Model) rebuildSessionList() {
	filtered := m.filteredSessions()

	// By Tag with no tags degrades to flat plus a signpost, not a silent flatten.
	m.byTagSignpost = m.sessionListMode == prefs.ModeByTag && !anyTagsExist(m.projects)

	var items []list.Item
	switch {
	case m.sessionListMode == prefs.ModeByProject:
		items = buildByProject(filtered, m.projectIndex, m.resolveDerivedDirs(filtered))
	case m.sessionListMode == prefs.ModeByTag && !m.byTagSignpost:
		items = buildByTag(filtered, m.projectIndex, m.resolveDerivedDirs(filtered))
	default:
		items = buildFlat(filtered)
	}
	items = withHome(items, m.home)

	// Recorded before the items are handed over, so the filter pass over them can
	// resolve the targets it is given.
	if m.searchItems != nil {
		m.searchItems.set(items)
	}
	relist(&m.sessionList, items, m.cursorHeld())

	m.setSessionListTitle()

	// Without this re-apply the list keeps sizing against pre-load defaults
	// and overflows under the footer once items populate.
	if m.termWidth > 0 || m.termHeight > 0 {
		m.applySessionListSize(m.contentWidth(), m.contentHeight())
	}

	m.ensureSessionRowSelected()
}

// A single step suffices: no two headers are ever adjacent.
func (m *Model) ensureSessionRowSelected() {
	if _, isHeader := m.sessionList.SelectedItem().(HeaderItem); isHeader {
		m.sessionList.CursorDown()
	}
}

// Steps once more in the direction the user was moving. At the top row an upward
// intent flips downward so the selection never falls off the list.
func (m *Model) skipHeaderRow(msg tea.KeyPressMsg) {
	if _, isHeader := m.sessionList.SelectedItem().(HeaderItem); !isHeader {
		return
	}
	km := m.sessionList.KeyMap
	if key.Matches(msg, km.CursorUp, km.PrevPage, km.GoToStart) && m.sessionList.Index() > 0 {
		m.sessionList.CursorUp()
		return
	}
	m.sessionList.CursorDown()
}

// A pure read — it never mutates state. Nil when no SessionLister is wired.
func (m Model) fetchSessionsCmd() tea.Cmd {
	if m.sessionLister == nil {
		return nil
	}
	return func() tea.Msg { return m.readListing() }
}

// applySessionsMsg takes in a listing. One that fails before any answered ends
// the picker; once one has, a failed one keeps the rows it gave and settles the
// page as a success would. A row action's failure flashes over the listing's,
// being the more useful of the two.
func (m Model) applySessionsMsg(msg SessionsMsg) (tea.Model, tea.Cmd) {
	if msg.beforeRestore && m.activePage != PageLoading {
		return m, nil
	}
	if msg.Err != nil && !m.listed {
		m.listErr = msg.Err
		return m, tea.Quit
	}
	var cmd tea.Cmd
	if msg.Err == nil {
		m.listed = true
		cmd = m.applySessions(msg.Sessions, msg.Pending)
	}
	if failure := cmp.Or(msg.actionErr, msg.Err); failure != nil {
		cmd = tea.Batch(cmd, m.setFlash(failure.Error()))
	}

	// Behind a loading page only the listing taken after the restore settles the
	// picker; any before it gives rows alone.
	if m.activePage == PageLoading || m.restoreUnlisted() && !msg.afterRestore {
		return m, cmd
	}

	m.sessionsLoaded = true
	m.evaluateDefaultPage()
	landingCmd := m.applyLanding()
	detectCmd := m.maybeDispatchDetectionCmd()
	var settleCmd tea.Cmd
	if msg.afterRestore {
		settleCmd = m.startPendingSettle()
	}
	return m, tea.Batch(cmd, landingCmd, detectCmd, settleCmd)
}

func (m Model) readListing() SessionsMsg {
	sessions, pending, err := m.readSessionList()
	return SessionsMsg{Sessions: sessions, Pending: pending, Err: err}
}

func (m Model) selectedSessionItem() (SessionItem, bool) {
	item := m.sessionList.SelectedItem()
	if item == nil {
		return SessionItem{}, false
	}
	si, ok := item.(SessionItem)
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
		// One key, one intent: clear the flash as a side effect and fall through to
		// the keystroke's normal handler, but for the Esc that answers the start-up
		// warnings.
		if m.clearNotice(msg) {
			return m, nil
		}
		if keyIsCtrlC(msg) {
			return m, tea.Quit
		}
		// While filtering, every key is a literal filter character — the rune
		// cases below all depend on this guard.
		if m.sessionList.SettingFilter() {
			break
		}
		// Opening our modal also consumes the key, so bubbles/list never toggles
		// its own help.
		if isRuneKey(msg, "?") {
			m.modal, m.helpScroll = modalHelp, 0
			return m, nil
		}
		// Bound before the rune handlers so it never collides with them.
		if keyIsCode(msg, tea.KeySpace) {
			if len(m.sessionList.Items()) == 0 {
				return m, nil
			}
			si, ok := m.selectedSessionItem()
			if !ok {
				return m, nil
			}
			cmd, ok := m.openSessionPreview(si.Session)
			if !ok {
				return m, nil
			}
			m.activePage = pagePreview
			return m, cmd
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
			return m, tea.Quit
		case isRuneKey(msg, "q"):
			return m, tea.Quit
		// Multi-select suppresses the row actions k/r/n/x — none compose with a
		// marked set, and n would quit the picker, silently discarding it. The arms
		// stay present so default-mode dispatch is unchanged.
		case isRuneKey(msg, "k"):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleKillKey()
		case isRuneKey(msg, "r"):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleRenameKey()
		case isRuneKey(msg, "n"):
			if m.multiSelectMode {
				return m, nil
			}
			return m.handleNewInCWD()
		case isRuneKey(msg, "s"):
			return m.handleSwitchViewKey()
		case isRuneKey(msg, "m"):
			return m.handleMultiSelectToggle()
		// Deliberately not suppressed in multi-select: the panel nests over
		// the mode with the marked set unaffected.
		case isRuneKey(msg, "t"):
			return m.handleThemePanelKey()
		case isRuneKey(msg, "x"):
			if m.multiSelectMode {
				return m, nil
			}
			m.activePage = PageProjects
			return m, nil
		case keyIsCode(msg, tea.KeyEnter):
			if m.multiSelectMode {
				return m.handleMultiSelectEnter()
			}
			return m.handleSessionListEnter()
		}
	}

	cmd := updateList(&m.sessionList, msg)
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		m.skipHeaderRow(keyMsg)
	}
	return m, cmd
}

// The cycle is unconditional — it fires regardless of session or tag count.
// Persistence is best-effort: a write failure must not abort the toggle.
func (m Model) handleSwitchViewKey() (tea.Model, tea.Cmd) {
	m.sessionListMode = nextSessionListMode(m.sessionListMode)
	(&m).rebuildSessionList()
	// The previous page offset and cursor are meaningless under the new grouping.
	m.sessionList.ResetSelected()
	(&m).ensureSessionRowSelected()
	if m.modePersister != nil {
		_ = m.modePersister.Save(m.sessionListMode)
	}
	return m, nil
}

// actAndRefresh runs a row action, then re-reads the rows whatever its
// outcome: a failed kill may still have ended the session, or found it gone.
func (m Model) actAndRefresh(action func() error) tea.Cmd {
	return func() tea.Msg {
		actionErr := action()
		sessions, pending, err := m.readSessionList()
		return SessionsMsg{Sessions: sessions, Pending: pending, Err: err, actionErr: actionErr}
	}
}

func (m Model) handleSessionListEnter() (tea.Model, tea.Cmd) {
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	return m.openSession(si.Session.Name)
}

// With a modal open the page chrome is not composed at all: only the centred
// panel is returned, so no list rows or bands leak into the cleared view.
func (m Model) viewSessionList() string {
	switch m.modal {
	case modalKillConfirm:
		return renderKillModalOnClearedCanvas(m.pendingKill.DisplayName(), m.killFromInside, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
	case modalTaken:
		return renderTakenModalOnClearedCanvas(m.takenSession.DisplayName(), m.takenBy, m.takenEnded, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
	case modalRename:
		return renderRenameModalOnClearedCanvas(m.renameInput, m.renameTarget.DisplayName(), m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
	case modalHelp:
		return m.viewHelpModal()
	}
	listView := m.sessionList.View()
	listView = m.applySectionHeader(listView)
	// The no-matches and empty states are mutually exclusive — one requires
	// an active query, the other the Unfiltered state — and both replace the
	// body at its existing height, so the pagination invariant is unaffected.
	if m.sessionListNoMatches() {
		listView = m.replaceListBodyWithNoMatches(listView)
	}
	if m.sessionListEmpty() {
		listView = m.replaceListBodyWithEmptyState(listView, m.sessionList.Height(), emptySessionsGlyph, emptySessionsMessage, emptySessionsHint)
	}
	footer := m.renderSessionsFooterForFilterState()
	header := m.renderHeader()
	// The band composes between the header and the list — not inside it — which
	// lands it above the section header, flush under the title separator.
	if slot := m.renderSessionBandSlot(); slot != "" {
		return lipgloss.JoinVertical(lipgloss.Left, header, slot, listView, footer)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, listView, footer)
}

// Every variant is the same height, so each swap is height-neutral against the
// reserved budget. The if-order is the precedence — multi-select deliberately
// yields to the focused filter input as an inner sub-state.
func (m Model) renderSessionsFooterForFilterState() string {
	if m.sessionListNoMatches() {
		return renderNoMatchesFooter(m.contentWidth(), m.themeState.active, m.colourless)
	}
	if m.sessionListEmpty() {
		return renderEmptySessionsFooter(m.contentWidth(), m.themeState.active, m.colourless)
	}
	if m.sessionList.FilterState() == list.Filtering {
		return renderFilteringFooter(m.contentWidth(), m.themeState.active, m.colourless)
	}
	if m.multiSelectMode {
		return renderMultiSelectFooter(m.contentWidth(), m.themeState.active, m.colourless)
	}
	switch m.sessionList.FilterState() {
	case list.FilterApplied:
		return renderFilterAppliedFooter(m.contentWidth(), m.themeState.active, m.colourless)
	default:
		return renderSessionsFooter(m.sessionsHelpKeymap(), m.contentWidth(), m.themeState.active, m.colourless)
	}
}

// Named-only: the !IsNull() leg keeps a NULL/remote client from claiming the row,
// since its banner would carry nothing actionable. Both the header swap and the
// signpost suppression read this predicate, so they cannot drift.
func (m Model) unsupportedBannerActive() bool {
	return m.DetectUnsupported() && !m.multiSelectMode && !m.detectIdentity.IsNull()
}

// Replacing the title row's content rather than inserting a row keeps the
// pagination invariant exact. While the filter input is active that line is the
// input itself, so it is left untouched. The branches below are in precedence order.
func (m Model) applySectionHeader(listView string) string {
	if m.sessionList.FilterState() == list.Filtering {
		return listView
	}
	if m.burstPending && m.burstTotal > 0 {
		return replaceHeaderLine(listView, renderOpeningBand(
			m.burstDone,
			m.burstTotal,
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	// The abort banner owns this row, unlike its spawn-failure siblings, which
	// route through the notice band and co-render with the multi-select banner.
	if m.abortBannerText != "" {
		return replaceHeaderLine(listView, renderPreflightAbortHeader(
			m.abortBannerText,
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	// Precedes the FilterApplied branch, so a committed filter while in the
	// mode shows the mode banner rather than the locked query header.
	if m.multiSelectMode {
		return replaceHeaderLine(listView, renderMultiSelectHeader(
			len(m.selectedSessions),
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	if m.unsupportedBannerActive() {
		return replaceHeaderLine(listView, renderUnsupportedHeader(
			m.detectIdentity.Name,
			m.detectIdentity.BundleID,
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	if m.sessionList.FilterState() == list.FilterApplied {
		return replaceHeaderLine(listView, renderFilterQueryHeader(
			m.sessionList.FilterValue(),
			m.contentWidth(),
			m.themeState.active,
			m.colourless,
		))
	}
	return replaceHeaderLine(listView, renderSectionHeader(
		m.sessionListMode,
		m.currentSessionShown(),
		m.visibleSessionRowCount(),
		m.contentWidth(),
		m.themeState.active,
		m.colourless,
	))
}

// Excludes group headers, so the count tracks the current-session exclusion, an
// applied filter, and By-Tag's per-tag row repeats alike.
func (m Model) visibleSessionRowCount() int {
	count := 0
	for _, it := range m.sessionList.VisibleItems() {
		if _, ok := it.(SessionItem); ok {
			count++
		}
	}
	return count
}
