package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// The loading page is padded to this duration when bootstrap is faster, so it
// does not flash as a UI glitch; a slower bootstrap holds the page longer.
const LoadingMinDuration = 1200 * time.Millisecond

type LoadingMinElapsedMsg struct{}

// The loading page dismisses once both this and LoadingMinElapsedMsg arrive.
// Warnings are buffered through the loading window and surfaced after dismissal;
// may be nil/empty.
type BootstrapCompleteMsg struct {
	Warnings []BootstrapWarning
}

// Index is the 1-based canonical bootstrap step number. No friendly label rides
// here — that would be a second, drift-prone encoding of loading_progress.go's
// mapping. RestoreN/RestoreM are the restore counter, both zero meaning none.
// Waiting marks the one message, before any step, saying the bootstrap waits
// for another Portal's to finish.
type BootstrapProgressMsg struct {
	Index    int
	RestoreN int
	RestoreM int
	Waiting  bool
}

// Drives the in-TUI error state instead of dismissing the loading page.
// FailedStep is 1-based; Err is carried as an error so internal/tui stays
// decoupled from cmd/bootstrap.
type BootstrapFatalMsg struct {
	FailedStep int
	Message    string
	Err        error
}

// restoreUnlisted reports whether the picker opened on a loading page and the
// listing taken after its restore is still to come.
func (m Model) restoreUnlisted() bool {
	return m.progressReceiver != nil && !m.commandPending && !m.sessionsLoaded
}

func (m Model) listBeforeRestore() tea.Cmd {
	if m.sessionLister == nil {
		return nil
	}
	return func() tea.Msg {
		msg := m.readListing()
		msg.beforeRestore = true
		return msg
	}
}

// The loading page's listing is stale: the bootstrap runs in a goroutine, so
// Init's frame-one enumeration happened before restore created the sessions.
func (m Model) refetchSessionsAfterRestore() tea.Cmd {
	return func() tea.Msg {
		msg := m.readListing()
		msg.afterRestore = true
		return msg
	}
}

// It deliberately leaves sessionsLoaded false: the loading page runs only
// behind a bootstrap's receiver, so its listing predates the restore, and
// deciding the landing page here would latch defaultPageEvaluated against it,
// where the post-restore refetch could never re-decide. That refetch's
// landing opens a pending kill prompt.
func (m *Model) transitionFromLoading() {
	m.activePage = PageSessions
}

// Both loading gates dismiss through here, so the sequence holds whichever of
// them lands second. An outstanding search decision is a third condition on the
// gate rather than a step within it: the page stays on PageLoading until the
// dispatched command answers, so an attach leaves the TUI with no page shown and
// the warnings still owed to the caller.
func (m Model) dismissLoadingGate() (Model, tea.Cmd) {
	if m.searchDecideInFlight {
		// A repeat of either gate message while the decision is out: hold the
		// page, since the decision's own message is what dismisses it.
		return m, nil
	}
	if m.searchDecide != nil {
		m.searchDecideInFlight = true
		return m, m.searchDecisionCmd()
	}
	return m.completeLoadingDismissal()
}

func (m Model) completeLoadingDismissal() (Model, tea.Cmd) {
	m.transitionFromLoading()
	// The start-up warnings now show in the page's band, which its budget counts.
	(&m).resyncPageLayouts()
	cmd := tea.Batch(m.refetchSessionsAfterRestore(), m.maybeDispatchDetectionCmd())
	return m, cmd
}

// A picker whose bootstrap runs concurrently with it and has not yet completed.
// A fatal leaves bootstrapComplete false, so a fatal'd picker reads as in flight
// too: a caller that must exclude one checks fatalActive itself. A picker that
// owed no bootstrap has no receiver.
func (m Model) bootstrapInFlight() bool {
	return m.progressReceiver != nil && !m.bootstrapComplete
}

// enterFatal parks the model in the error state, which ends the run non-zero
// with message on the loading page's error frame. A command-pending picker
// has no loading page to render the frame on, and nothing it can do, so it
// ends the run at once: the teardown reports the fatal.
func (m Model) enterFatal(step int, message string, err error) (Model, tea.Cmd) {
	m.fatalActive = true
	m.fatalStep = step
	m.fatalMessage = message
	m.fatalErr = err
	if m.commandPending {
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) viewLoading() string {
	view := m.loadingProgress.View()
	switch {
	case m.fatalActive && !m.loadingProgress.ranStep() && LabelForStepIndex(m.fatalStep) == "":
		// No step ran on this process's loading page, and the fatal names
		// none, so it shows alone.
		view = LoadingProgressView{Message: m.fatalMessage}
	case m.fatalActive:
		// No page transition — the model stays on PageLoading awaiting q/Esc.
		view = m.loadingProgress.FailedView(m.fatalStep, m.fatalMessage)
	}
	return renderLoadingScreen(
		view,
		m.contentWidth(),
		m.contentHeight(),
		m.themeState.active,
		m.colourless,
	)
}
