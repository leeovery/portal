package tui

import (
	"slices"

	"charm.land/bubbles/v2/list"
)

// Selected is empty if the user quit without selecting.
func (m Model) Selected() string {
	return m.selected
}

func (m Model) InitialFilter() string {
	return m.initialFilter
}

func (m Model) SessionListItems() []list.Item {
	return m.sessionList.Items()
}

func (m Model) SessionListTitle() string {
	return m.sessionList.Title
}

func (m Model) SessionListSize() (int, int) {
	return m.sessionList.Width(), m.sessionList.Height()
}

func (m Model) SessionListFilterState() list.FilterState {
	return m.sessionList.FilterState()
}

func (m Model) SessionListVisibleItems() []list.Item {
	return m.sessionList.VisibleItems()
}

func (m Model) SessionListFilterValue() string {
	return m.sessionList.FilterValue()
}

func (m Model) MultiSelectActive() bool {
	return m.multiSelectMode
}

func (m Model) IsSessionSelected(name string) bool {
	_, ok := m.selectedSessions[name]
	return ok
}

func (m Model) SelectedSessionCount() int {
	return len(m.selectedSessions)
}

func (m *Model) SetSessionListFilter(text string) {
	filterList(&m.sessionList, text, list.FilterApplied)
}

func (m Model) ProjectListFilterValue() string {
	return m.projectList.FilterValue()
}

func (m Model) ProjectListItems() []list.Item {
	return m.projectList.Items()
}

func (m Model) ProjectListSize() (int, int) {
	return m.projectList.Width(), m.projectList.Height()
}

func (m Model) ProjectListFilterState() list.FilterState {
	return m.projectList.FilterState()
}

func (m Model) ProjectListVisibleItems() []list.Item {
	return m.projectList.VisibleItems()
}

func (m *Model) SetProjectListFilter(text string) {
	filterList(&m.projectList, text, list.FilterApplied)
}

func (m Model) ActivePage() page {
	return m.activePage
}

func (m Model) Bootstrapping() bool {
	return m.progressReceiver != nil
}

func (m Model) MinElapsed() bool {
	return m.minElapsed
}

func (m Model) BootstrapComplete() bool {
	return m.bootstrapComplete
}

// FatalError is nil when no fatal occurred; callers recover the concrete type
// via errors.As.
func (m Model) FatalError() error {
	return m.fatalErr
}

func (m Model) BufferedWarnings() []BootstrapWarning {
	return m.bufferedWarnings
}

// PendingBootstrapWarnings returns the staged warnings no loading gate
// consumed, which the teardown still owes the terminal.
func (m Model) PendingBootstrapWarnings() []BootstrapWarning {
	return m.pendingBootstrapWarnings
}

// WarningsOwedAtTeardown is the set the teardown still owes the terminal:
// everything the user hasn't seen whole and dismissed, whichever exit this was.
// The buffer is emptied by the Esc that dismisses the notice band showing it,
// into the staged set where the band had cut it, and the staged set by a loading
// gate folding it into the buffer.
func (m Model) WarningsOwedAtTeardown() []BootstrapWarning {
	return slices.Concat(m.bufferedWarnings, m.pendingBootstrapWarnings)
}

// A loading page takes them off the model when the bootstrap completes and
// surfaces them when it dismisses; with no loading page they stay staged for
// the teardown to write.
func (m *Model) SetPendingBootstrapWarnings(warnings []BootstrapWarning) {
	m.pendingBootstrapWarnings = warnings
}

func (m Model) CommandPending() bool {
	return m.commandPending
}

func (m Model) Command() []string {
	return m.command
}

func (m Model) CurrentSession() string {
	return m.currentSession
}

func (m Model) CWD() string {
	return m.cwd
}

// OriginalBackground is a hex string like "#1e1e2e", or empty if no OSC 11
// response ever arrived.
func (m Model) OriginalBackground() string {
	return m.originalBg
}

// ListError is the failed session listing that ended the picker before any
// listing answered, nil otherwise. It is not a bootstrap fatal and takes no
// error frame.
func (m Model) ListError() error {
	return m.listErr
}
