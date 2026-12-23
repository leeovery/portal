package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/color"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
)

type page int

const (
	PageLoading page = iota
	PageSessions
	PageProjects
	pagePreview
)

// The bubbles/list built-in dot glyph; the restyle recolours it, nothing else.
const paginationDotGlyph = "•"

type SessionLister interface {
	ListSessions() ([]Session, error)
}

type ProjectStore interface {
	List() ([]project.Project, error)
	CleanStale() ([]project.Project, error)
	Remove(path, via string) error
}

// SessionKiller kills the session named name. Its error is the user's to read.
type SessionKiller interface {
	KillSession(name string) error
}

type SessionCreator interface {
	CreateFromDir(dir string, command []string) (string, error)
}

// SessionLabeller sets the label of the session named name. Empty text, or the
// name itself, resets the label to the name. Its error is the user's to read.
type SessionLabeller interface {
	SetLabel(name, label string) error
}

type ModePersister interface {
	Save(prefs.SessionListMode) error
}

// The production implementation is cmd-owned, not *prefs.Store — cmd logs the
// failure; the model logs nothing. The method names deliberately differ from the
// store's savers so *prefs.Store cannot accidentally satisfy this seam. Errors
// are returned as well as logged: the panel renders its failure state from them.
type ThemePersister interface {
	CommitTheme(slug string) error
	CommitThemeSlot(slug string, member theme.Member) error
}

// The tag methods take raw values and delegate canonicalisation and dedup to the
// store; the modal never re-normalises.
type ProjectEditor interface {
	Rename(path, newName, via string) error
	AddTag(path, rawTag string) error
	RemoveTag(path, rawTag string) error
	ReplaceTag(path, rawOld, rawNew string) error
}

// Mutations go through the audited combined methods, not raw Set/Delete/Save, so
// every TUI alias edit is audited; Load stays for the collision pre-check.
type AliasEditor interface {
	Load() (map[string]string, error)
	SetAndSave(name, path, via string) error
	DeleteAndSave(name, via string) (bool, error)
}

type editField int

const (
	editFieldName editField = iota
	editFieldAliases
	editFieldTags
)

type editMode int

const (
	editModeNavigate editMode = iota
	editModeEdit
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

type SessionCreatedMsg struct {
	SessionName string
}

type sessionCreateErrMsg struct {
	Err error
}

type ProjectsLoadedMsg struct {
	Projects []project.Project
	Err      error

	// actionErr is the failure of the row action this load follows.
	actionErr error
}

type Model struct {
	sessionList list.Model
	sessions    []Session
	projects    []project.Project
	// projectIndex is a derived cache: it must be rebuilt whenever projects
	// changes, so always mutate both via setProjects.
	projectIndex    project.Index
	dirKey          func(string) string
	sessionListMode prefs.SessionListMode
	modePersister   ModePersister
	// colourless is the NO_COLOR carve-out; canvas-dependent surfaces read it
	// rather than re-deriving NO_COLOR. No canvas is painted and detection skips.
	colourless      bool
	selected        string
	sessionLister   SessionLister
	pendingReader   PendingResumeReader
	sessionKiller   SessionKiller
	sessionLabeller SessionLabeller
	projectStore    ProjectStore
	projectEditor   ProjectEditor
	aliasEditor     AliasEditor
	sessionCreator  SessionCreator
	// createFatal is the fatal a mint's failure is, nil for one that is none.
	createFatal   func(error) error
	cwd           string
	home          string
	activePage    page
	projectList   list.Model
	initialFilter string
	// initialCursor is the capture-only cursor anchor, applied and cleared in
	// evaluateDefaultPage after items ingest. Empty is a no-op.
	initialCursor string
	// searchForm and searchTerm describe the invocation rather than a pending
	// action, so the landing never clears them.
	searchForm bool
	searchTerm string
	// searchDecide is the cold-boot classification the loading gate dispatches
	// once; nil for every picker no search form supplied one for.
	searchDecide func() (string, error)
	// The gate's own state, not the closure field, is the single-shot guard: a
	// repeated gate message while the decision is out must neither dispatch it
	// again nor dismiss the page ahead of its answer.
	searchDecideInFlight bool
	searchAttached       bool
	searchErr            error
	// searchItems holds the session fields the containment filter ranks its
	// targets by; nil for every picker a search term did not open.
	searchItems *searchItemSource
	// listed is set once a session listing has answered; until then a failed
	// one ends the picker with listErr, since there are no rows to keep.
	listed  bool
	listErr error
	// currentSession is the session the picker runs inside, empty outside one.
	currentSession string
	modal          modalState
	// helpScroll is how far the help modal's keys are scrolled, from the top.
	helpScroll  int
	pendingKill Session
	// killFromInside is set while the kill prompt is the one the kill key
	// asked for from inside the session, whose Esc attaches it again.
	killFromInside bool
	// killAsk is the session the kill key asked to kill, whose prompt opens
	// as the first listing lands; empty once it has.
	killAsk string
	// takenAsk is the session another terminal took, whose modal opens as the
	// first listing lands; empty once it has.
	takenAsk Taken
	// takenSession is the session the taken modal shows, and takenBy where it
	// went. watchingTaken is set while its preview, opened from the modal, is
	// up: closing it goes back to the modal. takenEnded is set once the
	// session has ended, which the modal then says instead.
	takenSession  Session
	takenBy       string
	watchingTaken bool
	takenEnded    bool
	// takenWatch reads the taken session again while its modal is open.
	takenWatch takenWatch
	// sessionReader reads one session afresh: the taken watch's reads, and
	// an open of a session the listing found not answering. openReadGen
	// numbers those opens, so only the last one asked acts.
	sessionReader SessionReader
	openReadGen   uint64
	// initialTakenEnded lands the taken modal ended: a capture seed.
	initialTakenEnded bool
	// askedKiller kills on y at the prompt the kill key asked for.
	askedKiller       SessionKiller
	renameInput       textinput.Model
	renameTarget      Session
	pendingDeletePath string
	pendingDeleteName string
	command           []string
	commandPending    bool

	minElapsed        bool
	bootstrapComplete bool

	// Once fatalActive is set the model stays on the loading page and stops gating
	// on BootstrapCompleteMsg, which will never arrive. A command-pending model
	// has no loading page: it quits instead, and mints nothing on the way out.
	fatalActive  bool
	fatalStep    int
	fatalMessage string
	fatalErr     error

	// A pick taken while the bootstrap was still in flight, minted from the
	// terminal complete event instead. stagedMint carries the claim so a staged
	// empty directory — a model whose cwd never resolved — stays distinguishable
	// from nothing staged.
	stagedMint    bool
	stagedMintDir string

	// The bootstrap running behind the picker, nil when none runs: one blocking
	// receive re-issued per event, which preserves exact event order even under
	// command batching, ending in the terminal BootstrapCompleteMsg or a fatal.
	progressReceiver tea.Cmd

	// Zero value renders the all-pending loading screen.
	loadingProgress LoadingProgress

	// pending is staged before Init and, with no loading page, added to by the
	// terminal bootstrap event; a loading page moves it into bufferedWarnings
	// instead. What is still pending at the end is written at teardown.
	pendingBootstrapWarnings []BootstrapWarning
	bufferedWarnings         []BootstrapWarning

	termWidth, termHeight int

	// originalBg is what the terminal looked like before Portal painted, per the
	// OSC 11 query — distinct from Portal's canvas, captured only so exit can set
	// it back. Async and non-gating; empty if no response arrived.
	originalBg string

	history previewHistory
	// transcripts reads what was saved for a waiting session, which its preview
	// shows; nil leaves it nothing to preview.
	transcripts TranscriptReader
	preview     previewModel
	// previewGen counts preview opens, so a read that lands after its preview
	// has stepped on or closed is told apart from the one now showing.
	previewGen uint64
	// previewOpen lasts as long as the current open, whose reads it bounds,
	// and endPreviewRead ends it, so a superseded read neither dials nor
	// draws; nil when no read is under way.
	previewOpen    context.Context
	endPreviewRead context.CancelFunc
	// previewRefresh is how long an open preview shows a body before it reads
	// its session again; zero reads it once, as it opens.
	previewRefresh time.Duration

	// dirRunner resolves the git root grouping falls back to. The derived
	// directory is never written anywhere — a session's cwd can drift from the
	// origin dir, and freezing that drift would permanently mis-group the
	// session. Nil skips the pass.
	dirRunner resolver.CommandRunner

	// derivedDirs is the grouping-only companion to the recorded Session.Dir,
	// keyed on session name: a guess derived from the session's cwd, canonicalised,
	// and read by the grouped arms alone. It must never land in Session.Dir —
	// a regroup would then make a session findable by a path it was not findable
	// by a moment earlier. Cleared on every session-list refresh.
	derivedDirs map[string]string

	// pendingSessions is replaced whole on every read, never merged into.
	pendingSessions map[string]struct{}
	pendingSettle   pendingSettle

	// flashText empty means no flash. flashGen is bumped on every setFlash so a
	// stale tick from a replaced flash cannot early-clear the current message.
	flashText string
	flashGen  uint64
	flashKind flashKind
	// flashOrigin is the precedence tier: reset by setFlash — which
	// setSuccessFlash delegates to — and stamped only by setThemeFlash, so an
	// unrelated message cannot inherit it.
	flashOrigin flashOrigin
	// openingFlashTicks arms the opening flash's clear in Init, where its tick
	// can first be scheduled.
	openingFlashTicks bool
	// byTagSignpost is the "No tags yet" flag: By Tag active with zero tags
	// anywhere. Derived — recomputed on every rebuild, never set directly.
	byTagSignpost bool

	// selectedSessions is keyed on Session.Name, so a multi-tag session spanning
	// several By-Tag rows is marked exactly once. Lazily initialised;
	// exitMultiSelect nils it back out.
	multiSelectMode  bool
	selectedSessions map[string]struct{}

	// abortBannerText is a section-header claimant, not a ▌-barred band;
	// goneFlagged is the transient gone-row set the delegate badges. Both clear on
	// dismiss or refresh; survivors stay marked.
	abortBannerText string
	goneFlagged     map[string]struct{}

	// Detection is dispatched once on reaching PageSessions and cached. Caching the
	// Resolution — not just IsNull() — is load-bearing: a recognised-but-undriven
	// terminal is non-NULL yet resolves unsupported.
	detector         TerminalDetector
	resolve          spawn.AdapterResolver
	detectIdentity   spawn.Identity
	detectResolution spawn.Resolution
	// detectAdapter is the adapter half of the same resolve that produced
	// detectResolution, cached in lockstep so the gate and the dispatch adapter
	// cannot disagree. dispatchBurst must read it rather than re-resolve.
	detectAdapter    spawn.Adapter
	detectResolved   bool
	detectDispatched bool

	// The resolve seam is reused from the detection block above, never re-injected.
	presence   func(string) spawn.Presence
	ackChannel spawn.AckChannelFull
	spawnExe   spawn.ExecutableResolver
	spawnEnv   spawn.WindowEnv
	// Wrapped in log.OrDiscard at emit time, so nil never panics.
	spawnLogger *slog.Logger

	// burstTrigger/burstExternal are the net-N split (trigger = self-attach target)
	// and burstTotal includes the trigger. The outcome travels on spawnCompleteMsg.
	// burstTotal stays zero while a burst no window can open for is pre-flighted.
	burstPending  bool
	burstPipe     *burstProgressPipe
	burstCancel   context.CancelFunc
	burstTrigger  string
	burstExternal []string
	burstTotal    int
	burstDone     int
	// burstCancelled records a user Ctrl-C/Esc cancel; the terminal
	// spawnCompleteMsg arm reads it to suppress the self-exec quit and the failure
	// flash. resetBurstState clears it on every terminal path.
	burstCancelled bool

	// pendingBurstEnter flags an Enter pressed while detection is in flight. No
	// snapshot is stashed — the marked set is re-derived at resolution.
	pendingBurstEnter bool

	sessionsLoaded       bool
	projectsLoaded       bool
	projectsErr          error // why the last load of the projects failed, nil once one succeeds
	defaultPageEvaluated bool
	// begun is that the user has done something in the picker, so the page and
	// the cursor are theirs, and settling moves neither (begun.go).
	begun bool
	// Which page's cursor has had a row under it on screen, before settling.
	sessionsSeen, projectsSeen bool

	// The two-mode (navigate/edit) immediate-persist state machine: no batch
	// buffer and no dirty state, every element persists on exit-edit.
	editProject project.Project
	editMode    editMode
	editFocus   editField
	editName    string
	editAliases []string
	editTags    []string
	// editAliasCursor / editTagCursor are the focused-element index within a
	// chip field: chips occupy [0, len-1] and the trailing + add slot is at
	// index len. Only the focused field's index is meaningful.
	editAliasCursor int
	editTagCursor   int
	// editChanged records that at least one field persisted, so Esc refreshes the
	// cached records + grouping index. Not a dirty flag — it is already on disk.
	editChanged bool
	// editFault is why the last edit wasn't kept, shown until the next key.
	editFault string

	// Live-edit buffer (only meaningful while editMode == editModeEdit).
	editBuffer    string
	editCursor    int
	editIsNewChip bool // the live chip is brand-new (vanishes on Esc-discard)

	// The row a pointer press landed on, awaiting its release (pointer.go).
	tapPress   tapTarget
	tapPressed bool
	// The wheel gesture under way and the surface it began on (pointer.go).
	wheel wheelGesture

	// A non-blanking overlay, unlike the modals above. While closed, the composed
	// frame is byte-identical to a model with no panel at all.
	themePanel themePanel

	// Outlives themePanel, which is why the two are separate structs.
	themeState themeState
}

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

// The filter is applied to the session list after items load.
func (m Model) WithInitialFilter(filter string) Model {
	m.initialFilter = filter
	return m
}

func (m Model) WithCommand(command []string) Model {
	m.command = command
	if len(command) > 0 {
		m.commandPending = true
		m.activePage = PageProjects
	}
	return m
}

// WithCurrentSession names the session the picker runs inside, which the list
// leaves out and the title names; empty, outside a session, does neither.
func (m Model) WithCurrentSession(currentSession string) Model {
	m.currentSession = currentSession
	// Routed through rebuildSessionList so exclusion composes with grouping.
	(&m).rebuildSessionList()
	return m
}

type Option func(*Model)

// WithClock replaces the wall clock the model reads.
func WithClock(now func() time.Time) Option {
	return func(m *Model) {
		m.wheel.now = now
	}
}

func WithKiller(k SessionKiller) Option {
	return func(m *Model) {
		m.sessionKiller = k
	}
}

// WithAskedKiller kills the session the kill key asked about, on y at its
// prompt.
func WithAskedKiller(k SessionKiller) Option {
	return func(m *Model) {
		m.askedKiller = k
	}
}

func WithLabeller(l SessionLabeller) Option {
	return func(m *Model) {
		m.sessionLabeller = l
	}
}

// WithSearchForm declares that a session search opened the picker with term,
// which lands on the Sessions page as the committed sessions filter — or, for
// an empty term, as that filter opened focused and empty.
func WithSearchForm(term string) Option {
	return func(m *Model) {
		m.searchForm = true
		m.searchTerm = term
	}
}

// Flat is a valid explicit value, so callers always pass the option. The mode is
// re-applied on every session ingestion.
func WithInitialMode(mode prefs.SessionListMode) Option {
	return func(m *Model) {
		m.sessionListMode = mode
	}
}

func WithModePersister(p ModePersister) Option {
	return func(m *Model) {
		m.modePersister = p
	}
}

func WithThemePersister(p ThemePersister) Option {
	return func(m *Model) {
		m.themeState.persister = p
	}
}

// The zero value is meaningful (no keys is the shipped adaptive pair), so the
// option is always applied.
func WithThemeKeys(keys theme.RawKeys) Option {
	return func(m *Model) {
		m.themeState.keys = keys
	}
}

func WithThemeSource(e ThemeSource) Option {
	return func(m *Model) {
		m.themeState.source = e
	}
}

// Omitting the option leaves the zero nomination — the model keeps New's dark
// built-in seed and paints immediately.
func WithThemeNomination(n theme.Nomination) Option {
	return func(m *Model) {
		m.themeState.nomination = n
	}
}

// Pins the gate's answer, not the palette: paired with a constant nomination it
// changes nothing, since a constant ignores the answer by design.
func WithCanvasMode(appearance theme.Member) Option {
	return func(m *Model) {
		// pinned=true so New's gate-init guard preserves this override
		// instead of rebuilding an auto gate over it.
		m.themeState.gate = appearanceGate{appearance: appearance, pinned: true}
		m.themeState.adoptGateAnswer()
	}
}

func WithColourless(colourless bool) Option {
	return func(m *Model) {
		m.colourless = colourless
	}
}

func WithProjectStore(s ProjectStore) Option {
	return func(m *Model) {
		m.projectStore = s
	}
}

func WithSessionCreator(c SessionCreator) Option {
	return func(m *Model) {
		m.sessionCreator = c
	}
}

// WithCreateFatal maps a mint's failure to the fatal it is, nil for one that
// is none; nil maps none, so every failure flashes.
func WithCreateFatal(fatal func(error) error) Option {
	return func(m *Model) {
		m.createFatal = fatal
	}
}

func WithCWD(path string) Option {
	return func(m *Model) {
		m.cwd = path
	}
}

// WithHome sets the home directory session directories are abbreviated against
// in place of the process's; empty abbreviates nothing.
func WithHome(home string) Option {
	return func(m *Model) {
		m.home = home
	}
}

func WithProjectEditor(e ProjectEditor) Option {
	return func(m *Model) {
		m.projectEditor = e
	}
}

func WithAliasEditor(a AliasEditor) Option {
	return func(m *Model) {
		m.aliasEditor = a
	}
}

// WithBootstrapping opens the picker on its loading page while the bootstrap
// whose events receiver delivers runs behind it. A nil receiver is no
// bootstrap, so the loading page never runs without one to dismiss it.
func WithBootstrapping(receiver tea.Cmd) Option {
	return func(m *Model) {
		if receiver == nil {
			return
		}
		m.progressReceiver = receiver
		m.activePage = PageLoading
	}
}

// WithHistory is where the preview reads a session's screen and scrollback.
// Without it, Space opens no preview.
func WithHistory(r HistoryReader) Option {
	return func(m *Model) {
		m.history = newPreviewHistory(r)
	}
}

// WithPreviewRefresh has an open preview read its session again every on,
// so it shows the session live.
func WithPreviewRefresh(every time.Duration) Option {
	return func(m *Model) {
		m.previewRefresh = every
	}
}

// WithDirRunner resolves the git root of a session's cwd, which grouping falls
// back to for a session with no recorded directory.
func WithDirRunner(runner resolver.CommandRunner) Option {
	return func(m *Model) {
		m.dirRunner = runner
	}
}

// WithDirKey reduces directories to the key sessions are matched to projects by,
// in place of project.CanonicalDirKey.
func WithDirKey(key func(string) string) Option {
	return func(m *Model) {
		m.dirKey = key
	}
}

// Sets the state fields directly — no flashGen bump, no layout resync, since
// dimensions are still zero at construction.
func WithInitialFlash(text string) Option {
	return func(m *Model) {
		if text == "" {
			return
		}
		m.flashText = text
		m.flashKind = flashWarning
	}
}

// WithKillAsk opens the picker on the kill prompt for the session the kill
// key asked to kill from inside it, once its row is listed.
func WithKillAsk(name string) Option {
	return func(m *Model) {
		m.killAsk = name
	}
}

// WithTaken opens the picker on the modal for the session another terminal
// took from this one, once its row is listed.
func WithTaken(taken Taken) Option {
	return func(m *Model) {
		m.takenAsk = taken
	}
}

// WithOpeningFlash opens the picker on a warning flash, which clears as a
// raised one does: on its tick, or on the next actionable key.
func WithOpeningFlash(text string) Option {
	return func(m *Model) {
		WithInitialFlash(text)(m)
		m.openingFlashTicks = text != ""
	}
}

// The names need not resolve to a loaded session yet — the delegate matches on
// name as rows ingest.
func WithInitialMultiSelect(names []string) Option {
	return func(m *Model) {
		if len(names) == 0 {
			return
		}
		m.multiSelectMode = true
		m.selectedSessions = make(map[string]struct{}, len(names))
		for _, n := range names {
			m.selectedSessions[n] = struct{}{}
		}
		m.refreshSessionDelegate()
	}
}

// Only stores the name — positioning happens after items ingest, so it survives
// the SetItems that would otherwise reset the cursor to index 0.
func WithInitialCursor(name string) Option {
	return func(m *Model) {
		m.initialCursor = name
	}
}

func WithInitialThemeCursor(slug string) Option {
	return func(m *Model) {
		m.themeState.initialCursor = slug
	}
}

func WithInitialThemeCommitFailed(on bool) Option {
	return func(m *Model) {
		m.themeState.initialCommitFailed = on
	}
}

// The footer content paints its own canvas; this only ensures the bubbles/list
// wrapper around the footer area carries it too.
func canvasHelpStyles(l *list.Model, th theme.Theme) {
	canvas := th.Canvas.Color()
	l.Styles.HelpStyle = l.Styles.HelpStyle.Background(canvas)
}

func colourlessHelpStyles(l *list.Model) {
	l.Styles.HelpStyle = l.Styles.HelpStyle.UnsetBackground()
}

// Re-pointed rather than unset because it reaches a rendered frame: the
// command-pending + zero-projects frame would otherwise paint the library's grey.
func canvasNoItemsStyle(l *list.Model, th theme.Theme) {
	l.Styles.NoItems = lipgloss.NewStyle().
		Foreground(th.TextMuted.Color()).
		Background(th.Canvas.Color())
}

func colourlessNoItemsStyle(l *list.Model) {
	l.Styles.NoItems = lipgloss.NewStyle()
}

// list.New reads the dot styles into Paginator.ActiveDot/InactiveDot once at
// construction, so the restyled dots must be re-fed into the live paginator.
func canvasPaginationDots(l *list.Model, th theme.Theme) {
	canvas := th.Canvas.Color()
	l.Styles.ActivePaginationDot = lipgloss.NewStyle().
		Foreground(th.AccentPrimary.Color()).
		Background(canvas).
		SetString(paginationDotGlyph)
	l.Styles.InactivePaginationDot = lipgloss.NewStyle().
		Foreground(th.TextFaint.Color()).
		Background(canvas).
		SetString(paginationDotGlyph)
	l.Paginator.ActiveDot = l.Styles.ActivePaginationDot.String()
	l.Paginator.InactiveDot = l.Styles.InactivePaginationDot.String()
	centrePaginationRow(l, lipgloss.NewStyle().Background(canvas))
}

func colourlessPaginationDots(l *list.Model) {
	l.Styles.ActivePaginationDot = lipgloss.NewStyle().SetString(paginationDotGlyph)
	l.Styles.InactivePaginationDot = lipgloss.NewStyle().SetString(paginationDotGlyph)
	l.Paginator.ActiveDot = l.Styles.ActivePaginationDot.String()
	l.Paginator.InactiveDot = l.Styles.InactivePaginationDot.String()
	centrePaginationRow(l, lipgloss.NewStyle())
}

// Centred across the list width, not the terminal width. Must be re-run after
// each SetSize so the pinned width stays current.
func centrePaginationRow(l *list.Model, base lipgloss.Style) {
	l.Styles.PaginationStyle = base.Width(l.Width()).Align(lipgloss.Center)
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

// The v2 defaults re-introduce vim aliases and page-jump keys this codebase
// drops, and bind k to CursorUp, which would shadow the Sessions k=kill verb.
// Rebinding here means a banned key never reaches the list's own Update.
func pinArrowOnlyNav(km *list.KeyMap) {
	km.CursorUp.SetKeys("up")
	km.CursorDown.SetKeys("down")
	km.PrevPage.SetKeys("ctrl+up")
	km.NextPage.SetKeys("ctrl+down")
	km.GoToStart.SetKeys()
	km.GoToEnd.SetKeys()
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

func New(lister SessionLister, opts ...Option) Model {
	m := Model{
		sessionLister: lister,
		sessionList:   newSessionList(nil),
		projectList:   newProjectList(),
		activePage:    PageSessions,
		// Seeded before the options apply so a model constructed without Build is
		// still themed — an empty Theme renders silently colourless. An injected
		// nomination overwrites it in syncResolvedMode below.
		themeState: themeState{active: defaultDarkTheme()},
		// Resolved once, here, and overwritten by WithHome: nothing downstream
		// reads the environment's home.
		home:   resolver.ProcessHome(),
		dirKey: project.CanonicalDirKey,
	}
	for _, opt := range opts {
		opt(&m)
	}
	// Sessions grouped before projects load match through the index too, so it
	// is built once the options have given it its key.
	m.setProjects(nil)
	// Recompute now that mode / current session are known (newSessionList set the Flat
	// default), so the first frame paints the correct mode heading.
	m.setSessionListTitle()
	// The NO_COLOR carve-out wins over every nomination shape: no canvas to
	// select, so the gate is colourless and detection is skipped.
	if m.colourless {
		m.themeState.gate = newColourlessGate()
	} else if !m.themeState.gate.pinned {
		// A WithCanvasMode override set its own resolved gate in the options
		// loop; rebuilding from the shape would discard it.
		m.themeState.gate = newNominationGate(m.themeState.nomination)
	}
	m.syncResolvedMode()
	m.installSearchFilter()
	if m.searchForm && m.searchTerm == "" {
		// A term-less form opens on the filter's box, whose every key is typed.
		filterList(&m.sessionList, "", list.Filtering)
	}
	m.wheel.startLost()
	return m
}

func (m *Model) armAppearanceDetection() {
	m.themeState.gate.arm()
	m.syncResolvedMode()
}

func (m Model) modeResolved() bool {
	return m.themeState.gate.resolved()
}

func (m Model) hasNomination() bool {
	return !m.themeState.nomination.IsZero()
}

// With no nomination injected the active palette is left at New's dark seed —
// selecting from an empty nomination would hand back the zero Theme.
func (m *Model) syncResolvedMode() {
	m.themeState.adoptGateAnswer()
	if m.hasNomination() {
		m.themeState.active = m.themeState.nomination.Select(m.themeState.inForceMode())
	}
	m.captureStartupCanvasHex()
	m.applyCanvasMode()
}

// Retains the canvas of the theme the gate selected, for the exit-time
// canvas-echo guard. While the window is open nothing has painted, so it is empty.
func (m *Model) captureStartupCanvasHex() {
	if !m.themeState.gate.resolved() {
		m.themeState.startupCanvasHex = ""
		return
	}
	m.themeState.startupCanvasHex = m.themeState.active.Canvas.Value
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

// The restyle and nothing else: it must not rebuild the session list (too heavy
// for the arrow-preview path), read a file, or write startupCanvasHex, which is
// frozen at gate resolution — moving it would stick the wrong colour in the
// user's terminal on exit.
func (m *Model) ApplyTheme(th theme.Theme) {
	m.themeState.active = th
	m.applyCanvasMode()
}

// Re-points every colour-bearing value assigned once rather than re-derived per
// frame; anything caching a colour needs a line here or it silently keeps the
// previous theme's. Deliberately excluded: startupCanvasHex (see ApplyTheme).
func (m *Model) applyCanvasMode() {
	m.styleFilterInput()
	// The preview caches a whole palette at open; re-point it or its chrome
	// keeps the theme that happened to be live when it was opened.
	m.preview.th = m.themeState.active
	applyPageListCanvasMode(&m.sessionList, m.sessionDelegate(), m.themeState.active, m.colourless)
	m.applyProjectCanvasMode()
	m.applyThemePanelCanvasMode()
}

// The title-bar geometry is deliberately not here — only the two page lists carry
// it (applyPageListCanvasMode).
func applyListCanvasMode(l *list.Model, delegate list.ItemDelegate, th theme.Theme, colourless bool) {
	l.SetDelegate(delegate)
	if colourless {
		colourlessHelpStyles(l)
		colourlessNoItemsStyle(l)
		colourlessPaginationDots(l)
		l.Styles.ArabicPagination = lipgloss.NewStyle()
		l.Styles.TitleBar = l.Styles.TitleBar.UnsetBackground()
		l.Styles.Title = stripListTitleColours(l.Styles.Title)
		return
	}
	canvasHelpStyles(l, th)
	canvasNoItemsStyle(l, th)
	canvasPaginationDots(l, th)
	// bubbles/list escalates to the arabic form when the dot row outgrows the
	// list width; unrepointed it keeps the library's own grey, which belongs to
	// no theme.
	l.Styles.ArabicPagination = lipgloss.NewStyle().
		Foreground(th.TextFaint.Color()).
		Background(th.Canvas.Color())
	// Background the title bar so its left-pad cells are canvas, not terminal bg.
	l.Styles.TitleBar = l.Styles.TitleBar.Background(th.Canvas.Color())
	l.Styles.Title = stripListTitleColours(l.Styles.Title)
}

// Layered over the background the shared sequence just set, so the gap row
// inherits the canvas.
func applyPageListCanvasMode(l *list.Model, delegate list.ItemDelegate, th theme.Theme, colourless bool) {
	applyListCanvasMode(l, delegate, th, colourless)
	l.Styles.TitleBar = listTitleBarStyle(l.Styles.TitleBar)
}

// Unset rather than re-pointed: the section-header surgery replaces the whole
// title line, so nothing paints the box.
func stripListTitleColours(title lipgloss.Style) lipgloss.Style {
	return title.UnsetBackground().UnsetForeground()
}

// One row of the page's vertical rhythm, not just padding; consumers measure it
// through listTitleBarStyle rather than restating the count.
const listTitleBarBottomGap = 1

// PaddingLeft(0) keeps the filter input at the same column as everything else;
// PaddingBottom makes the title bar two lines, which bubbles/list auto-budgets
// from the item area. applySectionHeader's surgery replaces only line 0.
func listTitleBarStyle(base lipgloss.Style) lipgloss.Style {
	return base.PaddingLeft(0).PaddingBottom(listTitleBarBottomGap)
}

// Measured through the real renderer, never restated, so the slide-over lands its
// label on the page's header row by construction.
func sectionHeaderBlockRows() int {
	return lipgloss.Height(listTitleBarStyle(lipgloss.NewStyle()).
		Render(renderSectionHeaderRow("", 0, theme.Theme{}, true)))
}

func (m *Model) applyProjectCanvasMode() {
	delegate := ProjectDelegate{Theme: m.themeState.active, Colourless: m.colourless}
	applyPageListCanvasMode(&m.projectList, delegate, m.themeState.active, m.colourless)
}

func (m *Model) styleFilterInput() {
	m.styleListFilterInput(&m.sessionList)
	m.styleListFilterInput(&m.projectList)
}

// No .Background(canvas) here deliberately — the input renders over the canvas
// the title bar already paints. Blink is off so captured frames are deterministic.
func (m *Model) styleListFilterInput(l *list.Model) {
	l.FilterInput.Prompt = filterPromptPrefix
	styles := l.FilterInput.Styles()
	if m.colourless {
		// Pin hue-free styles so no accent SGR is emitted at all, beyond what
		// the writer layer would strip.
		styles.Focused.Prompt = lipgloss.NewStyle()
		styles.Focused.Text = lipgloss.NewStyle()
		styles.Cursor.Color = lipgloss.NoColor{}
		styles.Cursor.Blink = false
		l.FilterInput.SetStyles(styles)
		return
	}
	attention := m.themeState.active.AccentAttention.Color()
	styles.Focused.Prompt = lipgloss.NewStyle().Foreground(attention)
	styles.Focused.Text = lipgloss.NewStyle().Foreground(attention)
	styles.Cursor.Color = attention
	styles.Cursor.Blink = false
	l.FilterInput.SetStyles(styles)
}

func NewModelWithSessions(sessions []Session) Model {
	items := ToListItems(sessions)
	l := newSessionList(items)
	pl := newProjectList()
	m := Model{
		sessions:    sessions,
		listed:      true,
		sessionList: l,
		projectList: pl,
		activePage:  PageSessions,
		// Seeded as New does: a zero Theme renders silently colourless. The
		// zero-value gate is already resolved, so this model paints immediately.
		themeState: themeState{active: defaultDarkTheme()},
	}
	m.applySessionListSize(m.contentWidth(), m.contentHeight())
	m.applyProjectListSize(m.contentWidth(), m.contentHeight())
	m.wheel.startLost()
	return m
}

// Pairs SetSize with the paginator re-centre — the centred PaginationStyle pins
// an explicit Width, so it must track every resize. Callers use a per-page
// wrapper, which owns the reserved-height computation.
func (m *Model) applyListSize(l *list.Model, width, height, reserved int) {
	sizeList(l, width, height-reserved)
	if m.colourless {
		centrePaginationRow(l, lipgloss.NewStyle())
		return
	}
	centrePaginationRow(l, lipgloss.NewStyle().Background(m.themeState.active.Canvas.Color()))
}

// sizeList sizes l so its page count, and with it whether the pagination row
// shows, follows from its items and size alone, as a fresh draw's does.
// bubbles/list budgets that row by the page count it had before the size: one
// page budgets none, so a resize into paging would keep a row too many and
// push whatever is under the list off the foot. Sized as one page, then again
// by the page count that gives, the budget holds the row exactly when it shows.
func sizeList(l *list.Model, width, height int) {
	l.Paginator.TotalPages = 1
	l.SetSize(width, height)
	l.SetSize(width, height)
}

// syncPagination re-runs l's pagination at the size it has, so it follows
// the items l now shows, as a fresh sizeList's would. bubbles/list counts a
// change of items against the page count it had before, and takes a
// filter's matches without counting them at all.
func syncPagination(l *list.Model) {
	sizeList(l, l.Width(), l.Height())
}

// filterList filters l to text in the state given, its pagination following
// the matches.
func filterList(l *list.Model, text string, state list.FilterState) {
	l.SetFilterText(text)
	l.SetFilterState(state)
	syncPagination(l)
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

// A set-difference on the aliased map, so the delegate drops their ● on the next
// frame without a re-point.
func (m *Model) pruneSelectionToLiveSessions() {
	if len(m.selectedSessions) == 0 {
		return
	}
	live := make(map[string]struct{}, len(m.sessions))
	for i := range m.sessions {
		live[m.sessions[i].Name] = struct{}{}
	}
	for name := range m.selectedSessions {
		if _, ok := live[name]; !ok {
			delete(m.selectedSessions, name)
		}
	}
}

// An out-of-range value collapses to Flat so the cycle cannot get stuck.
func nextSessionListMode(mode prefs.SessionListMode) prefs.SessionListMode {
	switch mode {
	case prefs.ModeFlat:
		return prefs.ModeByProject
	case prefs.ModeByProject:
		return prefs.ModeByTag
	case prefs.ModeByTag:
		return prefs.ModeFlat
	default:
		return prefs.ModeFlat
	}
}

// anyTagsExist is directory-tag presence, independent of which sessions are
// live — so tags existing on no live session still keeps the signpost away.
func anyTagsExist(projects []project.Project) bool {
	for _, p := range projects {
		if len(p.Tags) > 0 {
			return true
		}
	}
	return false
}

// Always mutate projects through this, or the derived index goes stale.
func (m *Model) setProjects(projects []project.Project) {
	m.projects = projects
	m.projectIndex = project.NewIndexBy(projects, m.dirKey)
}

// Best-effort: an unresolvable session is not negative-cached — nothing is
// stored and the next grouped rebuild tries again. Call it only from the grouped
// arms — Flat must pay zero git-root resolutions.
func (m *Model) resolveDerivedDirs(sessions []Session) map[string]string {
	if m.dirRunner == nil {
		return m.derivedDirs
	}

	for _, s := range sessions {
		if s.Dir != "" {
			continue
		}
		if _, cached := m.derivedDirs[s.Name]; cached {
			continue
		}
		dir, ok := session.GroupingDir(s.Cwd, m.dirRunner)
		if !ok {
			continue
		}
		if m.derivedDirs == nil {
			m.derivedDirs = make(map[string]string, len(sessions))
		}
		m.derivedDirs[s.Name] = dir
	}
	return m.derivedDirs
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

func (m *Model) evaluateDefaultPage() {
	if m.defaultPageEvaluated {
		return
	}
	if m.commandPending {
		if !m.projectsLoaded {
			return
		}
	} else if !m.sessionsLoaded || !m.projectsLoaded {
		return
	}
	m.defaultPageEvaluated = true
	opening := m.openingPage()
	if !m.begun {
		m.activePage = opening
	}

	m.applyInitialFilter(opening)
	m.applySearchLanding()
	m.applyInitialCursor()
}

func (m Model) openingPage() page {
	switch {
	case m.commandPending:
		return PageProjects
	// A search is session-domain by declaration: a term matching nothing, and a
	// machine with no live sessions, still land on Sessions.
	case m.searchForm || len(m.sessionList.Items()) > 0:
		return PageSessions
	default:
		return PageProjects
	}
}

// Build wires no initial filter alongside a search form, so exactly one of the
// two applies. A term-less form's box is focused from the start.
func (m *Model) applySearchLanding() {
	if m.searchForm && m.searchTerm != "" {
		m.landFilter(&m.sessionList, m.sessionsSeen, m.searchTerm)
	}
}

func (m *Model) applyInitialFilter(opening page) {
	if m.initialFilter == "" {
		return
	}
	if opening == PageProjects {
		m.landFilter(&m.projectList, m.projectsSeen, m.initialFilter)
	} else {
		m.landFilter(&m.sessionList, m.sessionsSeen, m.initialFilter)
	}
	m.initialFilter = ""
}

// landFilter opens the picker on l filtered to text: applied, the cursor on
// the first match, or still being typed where nothing matches. Once the user
// has begun, it gives way to a filter of theirs, and to a cursor on a row it
// would hide, where seen says the row was on screen before the picker settled.
func (m *Model) landFilter(l *list.Model, seen bool, text string) {
	if m.begun && l.FilterState() != list.Unfiltered {
		return
	}
	held, row := l.SelectedItem(), l.Index()
	filterList(l, text, list.FilterApplied)
	switch at := rowOf(held, l.VisibleItems()); {
	case !m.begun || !seen || held == nil:
		focusUnmatchedFilter(l)
	case at >= 0:
		l.Select(at)
	default:
		l.ResetFilter()
		syncPagination(l)
		l.Select(row)
	}
}

// Runs after applyInitialFilter so the cursor moves on the post-filter
// visible set.
func (m *Model) applyInitialCursor() {
	if m.initialCursor != "" && !m.begun {
		m.moveSessionCursor(m.initialCursor)
	}
	m.initialCursor = ""
}

// applyLanding opens the modal the picker was opened on, as the first listing
// lands: the kill key's prompt, or a taken session's, whose watch it returns.
func (m *Model) applyLanding() tea.Cmd {
	m.applyKillAsk()
	return m.applyTakenAsk()
}

// landingPending reports whether a modal waits for the first listing to open.
func (m Model) landingPending() bool {
	return m.killAsk != "" || m.takenAsk.Session != ""
}

// Runs as the first listing lands, not once the page is decided, so no key
// waits on the projects: the asked session's row takes the cursor and the
// prompt opens at once. A session no longer listed is gone, and nothing is
// asked about it; nor is anything asked with nothing to kill it.
func (m *Model) applyKillAsk() {
	name := m.killAsk
	m.killAsk = ""
	if m.askedKiller == nil {
		return
	}
	if s, ok := m.landingRow(name); ok {
		m.modal = modalKillConfirm
		m.pendingKill = s
		m.killFromInside = true
	}
}

// The taken modal lands as the kill key's prompt does, and a session gone
// meanwhile shows none. One that lands starts the watch of its session.
func (m *Model) applyTakenAsk() tea.Cmd {
	ask := m.takenAsk
	m.takenAsk = Taken{}
	s, ok := m.landingRow(ask.Session)
	if !ok {
		return nil
	}
	m.modal = modalTaken
	m.takenSession, m.takenBy, m.takenEnded = s, ask.By, m.initialTakenEnded
	return m.startTakenWatch()
}

// landingRow is the listed session name, whose row takes the cursor, for a
// modal opening on it as the first listing lands: none for a session no
// longer listed, or off the sessions page.
func (m *Model) landingRow(name string) (Session, bool) {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name })
	if i < 0 || m.activePage != PageSessions {
		return Session{}, false
	}
	m.moveSessionCursor(name)
	return m.sessions[i], true
}

// openSessionPreview opens the preview on s with its body still to come, and
// returns the read that brings it. A session the listing already found not
// answering says so at once, with nothing dialled until the refresh's first
// tick, so the preview comes alive once it answers. ok is false, and nothing
// opens, when no history is wired.
func (m *Model) openSessionPreview(s Session) (cmd tea.Cmd, ok bool) {
	if m.history.reader == nil {
		return nil, false
	}
	m.endRead()
	m.previewGen++
	m.previewOpen, m.endPreviewRead = context.WithCancel(context.Background())
	body := previewLoading
	if s.NotAnswering {
		body = previewNotAnswering
		cmd = previewTick(m.previewGen, m.previewRefresh)
	} else {
		cmd = m.previewRead(m.previewOpen, s.Name, m.previewGen)
	}
	m.preview = NewPreviewModel(s, body, m.contentWidth(), m.contentHeight())
	m.preview.th = m.themeState.active
	m.preview.colourless = m.colourless
	return cmd, true
}

// Steps the preview to the next session in the list's visible order, wrapping as
// the list's arrows do and skipping group headings. The list cursor moves with
// it, so a dismiss lands on the session last previewed and the filter is never
// touched. With no other session to open, the preview stays where it is.
func (m *Model) stepPreviewSession(delta int) tea.Cmd {
	visible := m.sessionList.VisibleItems()
	n := len(visible)
	start := m.sessionList.Index()
	// A late refresh can re-anchor the cursor away from the previewed session.
	if cur, ok := m.selectedSessionItem(); !ok || cur.Session.Name != m.preview.session {
		for i, it := range visible {
			if si, ok := it.(SessionItem); ok && si.Session.Name == m.preview.session {
				start = i
				break
			}
		}
	}
	for step := 1; step < n; step++ {
		i := ((start+delta*step)%n + n) % n
		si, ok := visible[i].(SessionItem)
		if !ok {
			continue
		}
		m.sessionList.Select(i)
		cmd, _ := m.openSessionPreview(si.Session)
		return cmd
	}
	return nil
}

// exitPreviewToSessions closes the preview onto the list, read again so a
// session killed elsewhere meanwhile goes, the cursor on the session previewed.
// A preview watched from the taken modal goes back to it, the cursor on the
// taken session's row; once that session has ended, the cursor stays where the
// watch left it, the ended session's row being on its way out of the list.
func (m *Model) exitPreviewToSessions() tea.Cmd {
	m.endRead()
	m.activePage = PageSessions
	land := m.preview.session
	m.preview = previewModel{}
	if m.watchingTaken {
		m.watchingTaken = false
		m.modal = modalTaken
		land = m.takenSession.Name
	}
	if !m.takenEnded {
		m.moveSessionCursor(land)
	}
	return m.fetchSessionsCmd()
}

// endRead ends the preview's reads, if any are under way.
func (m *Model) endRead() {
	if m.endPreviewRead != nil {
		m.endPreviewRead()
		m.previewOpen, m.endPreviewRead = nil, nil
	}
}

// setFlash raises text as a warning flash and returns the clear that takes it
// down again, which every caller owes the program. The generation is bumped, for
// an empty text too, so a clear of the flash before can't take down this one.
func (m *Model) setFlash(text string) tea.Cmd {
	m.flashGen++
	m.flashText = text
	// Reset both defaults here so a success flash or a theme flash cannot be
	// inherited by an unrelated message raised after it.
	m.flashKind = flashWarning
	m.flashOrigin = flashOriginDefault
	m.resyncPageLayouts()
	return flashTickCmd(m.flashGen)
}

// Raise every theme signal through it: the tier is granted by the setter, not the
// wording, so a copy edit cannot move a signal out of the tier.
func (m *Model) setThemeFlash(text string) tea.Cmd {
	expiry := m.setFlash(text)
	m.flashOrigin = flashOriginTheme
	return expiry
}

// The success kind is glyph-backed (✓), never colour-only.
func (m *Model) setSuccessFlash(text string) tea.Cmd {
	expiry := m.setFlash(text)
	m.flashKind = flashSuccess
	return expiry
}

// Deliberately leaves flashGen untouched so in-flight ticks keep comparing
// against the same monotonic sequence.
func (m *Model) clearFlash() {
	m.flashText = ""
	m.resyncPageLayouts()
}

// Both pages, not just the active one: a page can be entered by a message rather
// than a keypress, and sizing only the set-time page leaves the entered one
// budgeted for no band, cutting its footer off the bottom.
func (m *Model) resyncPageLayouts() {
	if m.termWidth <= 0 || m.termHeight <= 0 {
		return
	}
	m.applySessionListSize(m.contentWidth(), m.contentHeight())
	m.applyProjectListSize(m.contentWidth(), m.contentHeight())
	// The band moves the panel's budget too, and a flash can be raised or
	// cleared by a message arriving while the panel is open — leaving a stale
	// PerPage behind the pages' fresh ones. Guarded: the styles apply sizes a
	// zero list.Model has no delegate to measure.
	if m.themePanel.open {
		m.applyThemePanelListStyles()
	}
}

func (m Model) loadProjects() tea.Cmd {
	if m.projectStore == nil {
		return nil
	}
	return func() tea.Msg { return m.readProjects(nil) }
}

// readProjects is the projects as stored now, with the failure of the row
// action the read follows, nil for none.
func (m Model) readProjects(actionErr error) ProjectsLoadedMsg {
	_, _ = m.projectStore.CleanStale()
	projects, err := m.projectStore.List()
	return ProjectsLoadedMsg{Projects: projects, Err: err, actionErr: actionErr}
}

// applyProjectsLoaded takes in a load of the projects. A failed one keeps the
// rows it gave, and flashes only over rows, since a page with none says it in
// their place. A row action's failure flashes over the load's, being the more
// useful of the two.
func (m Model) applyProjectsLoaded(msg ProjectsLoadedMsg) (tea.Model, tea.Cmd) {
	m.projectsErr = msg.Err
	failure := msg.actionErr
	switch {
	case msg.Err == nil:
		m.setProjects(msg.Projects)
		relist(&m.projectList, ProjectsToListItems(msg.Projects), true)
		if m.termWidth > 0 || m.termHeight > 0 {
			m.applyProjectListSize(m.contentWidth(), m.contentHeight())
		}
		// Sessions and projects load concurrently, so a SessionsMsg that arrived
		// first grouped every session against empty projects and dumped them in
		// the catch-all. Re-group now the records are cached.
		grouped := m.sessionListMode == prefs.ModeByProject || m.sessionListMode == prefs.ModeByTag
		if grouped && len(m.sessions) > 0 {
			(&m).rebuildSessionList()
		}
	case failure == nil && len(m.projectList.Items()) > 0:
		message, _ := projectsFault(msg.Err)
		failure = errors.New(message)
	}
	var cmd tea.Cmd
	if failure != nil {
		cmd = m.setFlash(failure.Error())
	}
	m.projectsLoaded = true
	m.evaluateDefaultPage()
	return m, cmd
}

// A pure read — it never mutates state. Nil when no SessionLister is wired.
func (m Model) fetchSessionsCmd() tea.Cmd {
	if m.sessionLister == nil {
		return nil
	}
	return func() tea.Msg { return m.readListing() }
}

// ListError is the failed session listing that ended the picker before any
// listing answered, nil otherwise. It is not a bootstrap fatal and takes no
// error frame.
func (m Model) ListError() error {
	return m.listErr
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

// restoreUnlisted reports whether the picker opened on a loading page and the
// listing taken after its restore is still to come.
func (m Model) restoreUnlisted() bool {
	return m.progressReceiver != nil && !m.commandPending && !m.sessionsLoaded
}

func (m Model) readListing() SessionsMsg {
	sessions, pending, err := m.readSessionList()
	return SessionsMsg{Sessions: sessions, Pending: pending, Err: err}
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

// deleteAndRefreshProjects deletes the project at path, then reads the projects
// again whatever its outcome.
func (m Model) deleteAndRefreshProjects(path, name string) tea.Cmd {
	return func() tea.Msg {
		err := m.projectStore.Remove(path, "cli")
		if err != nil {
			err = fmt.Errorf("couldn't delete project %s: %w", name, err)
		}
		return m.readProjects(err)
	}
}

func (m Model) Init() tea.Cmd {
	// Issued regardless of the nomination's shape — a constant skips the gate,
	// never the query — because the exit-time background restore and the
	// mid-session constant → adaptive conversion both need the reply in hand.
	requestBg := tea.Cmd(tea.RequestBackgroundColor)

	// Races the OSC 11 query so a non-responding terminal still resolves. Nil for
	// an already-resolved gate, which is harmless in Batch.
	detectTimeout := m.themeState.gate.timeoutCmd()

	cmds := []tea.Cmd{requestBg, detectTimeout}
	if m.openingFlashTicks {
		cmds = append(cmds, flashTickCmd(m.flashGen))
	}

	switch {
	case m.commandPending:
		cmds = append(cmds, m.loadProjects())
	case m.activePage == PageLoading:
		loadingPadTick := tea.Tick(LoadingMinDuration, func(time.Time) tea.Msg {
			return LoadingMinElapsedMsg{}
		})
		cmds = append(cmds, m.listBeforeRestore(), loadingPadTick, m.loadProjects())
	default:
		cmds = append(cmds, m.fetchSessionsCmd(), m.loadProjects())
	}

	// Every branch subscribes from here, so a branch added later cannot silently
	// drop the bootstrap's warnings and its fatal by omitting the rule. A nil
	// receiver — a picker with no bootstrap behind it, so no loading page — is
	// dropped by Batch along with any other nil above it.
	cmds = append(cmds, m.progressReceiver)
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (model tea.Model, cmd tea.Cmd) {
	m.noteRowSeen()
	msg = keypadEnterAsReturn(msg)
	if wsm, ok := msg.(tea.WindowSizeMsg); ok {
		m.termWidth = wsm.Width
		m.termHeight = wsm.Height
		// Lists size to the inset content region, not the full terminal, so
		// the composed view fits inside the global gutter.
		m.applySessionListSize(m.contentWidth(), m.contentHeight())
		m.applyProjectListSize(m.contentWidth(), m.contentHeight())
		// Sequenced after the two page lists: a forced panel close raises a notice
		// band, which re-syncs the layouts they just set. Its command must neither
		// be swallowed nor returned here — the message still has to reach the arms
		// below — so it is deferred onto whichever return fires.
		if closed := (&m).resizeThemePanel(); closed != nil {
			defer func() { cmd = tea.Batch(closed, cmd) }()
		}
	}

	// Cross-view messages, handled regardless of the active page.
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		// Order matters: the reply is retained unconditionally, and only then
		// offered to the gate — a late reply must still reach restore-on-exit
		// without re-theming. The nil guard is required: BackgroundColorMsg.String()
		// panics on a nil Color. COLORFGBG is deliberately not consulted.
		m.themeState.reply = terminalReplyFrom(msg)
		if msg.Color != nil {
			m.originalBg = msg.String()
		}
		if m.themeState.gate.resolve(m.themeState.reply.member) {
			m.syncResolvedMode()
		}
		return m, nil
	case appearanceTimeoutMsg:
		if m.themeState.gate.resolveDark() {
			m.syncResolvedMode()
		}
		return m, nil
	case list.FilterMatchesMsg:
		// updateList has run this pass already. Coming late, its matches could be
		// of rows a re-list has since replaced, or of the other list's.
		return m, nil
	case SessionsMsg:
		return m.applySessionsMsg(msg)
	case openReadMsg:
		return m.landOpenRead(msg)
	case takenWatchTickMsg:
		return m, m.readTaken(msg)
	case takenReadMsg:
		cmd := m.applyTakenRead(msg)
		return m, cmd
	case pendingSettleTickMsg:
		return m, m.pendingSettleTick()
	case pendingSettleReadMsg:
		cmd := m.applyPendingSettleRead(msg)
		return m, cmd
	case LoadingMinElapsedMsg:
		m.minElapsed = true
		// A fatal parks the model in the error state — never dismiss into the
		// picker, even if this gate fires afterwards.
		if m.fatalActive {
			return m, nil
		}
		if m.bootstrapComplete && m.activePage == PageLoading {
			m, cmd = m.dismissLoadingGate()
			return m, cmd
		}
		return m, nil
	case searchDecisionMsg:
		// A fatal parks the model in the error state — a decision answering after
		// it must never dismiss the error frame.
		if m.fatalActive {
			return m, nil
		}
		return m.applySearchDecision(msg)
	case BootstrapProgressMsg:
		// Re-issuing the single blocking receive preserves exact event order even
		// though Bubble Tea batches commands.
		m.loadingProgress = m.loadingProgress.Apply(msg)
		return m, m.progressReceiver
	case BootstrapCompleteMsg:
		// Defensive: a stray complete must never dismiss the error frame.
		if m.fatalActive {
			return m, nil
		}
		m.bootstrapComplete = true
		// Warnings arriving after dismissal are dropped so they cannot
		// accumulate dead state on the model.
		if m.activePage == PageLoading {
			// A disjoint union into a fresh slice, so the buffer never shares a
			// backing array with the staged set it just took.
			m.bufferedWarnings = slices.Concat(m.pendingBootstrapWarnings, msg.Warnings)
			// The gate owns them from here, so what stays pending is exactly what
			// no gate ever consumed.
			m.pendingBootstrapWarnings = nil
		} else if m.commandPending {
			// No loading gate to hand these to, and this page's band is the
			// pending-command banner's, so the teardown write is the route — the
			// same one a warm picker takes. Appended rather than assigned: what was
			// staged before the run is a disjoint set the terminal is owed just as
			// much.
			m.pendingBootstrapWarnings = append(m.pendingBootstrapWarnings, msg.Warnings...)
		}
		// Sequenced after the warnings append so what this event carried is staged
		// for the teardown to write before the mint's connect takes the process.
		// The fatalActive early return above is what denies a complete arriving
		// after a fatal.
		if m.stagedMint {
			dir := m.stagedMintDir
			m.stagedMint = false
			m.stagedMintDir = ""
			// The wait is over, so the band drops back to the pending-command banner.
			(&m).resyncPageLayouts()
			return m, m.mintSession(dir)
		}
		if m.minElapsed && m.activePage == PageLoading {
			m, cmd = m.dismissLoadingGate()
			return m, cmd
		}
		return m, nil
	case BootstrapFatalMsg:
		// The loading page must stay on PageLoading — never a half-restored picker
		// — and this is a terminal event, so the receiver is not re-issued.
		return m.enterFatal(msg.FailedStep, msg.Message, msg.Err)
	case ProjectsLoadedMsg:
		return m.applyProjectsLoaded(msg)
	case SessionCreatedMsg:
		m.selected = msg.SessionName
		return m, tea.Quit
	case sessionCreateErrMsg:
		return m.mintFailed(msg.Err)
	case previewDismissedMsg:
		cmd := m.exitPreviewToSessions()
		return m, cmd
	case previewStepSessionMsg:
		// A dismiss can land between the key and this message.
		if m.activePage != pagePreview {
			return m, nil
		}
		cmd := m.stepPreviewSession(msg.delta)
		return m, cmd
	case previewBodyMsg:
		if m.activePage != pagePreview || msg.gen != m.previewGen {
			return m, nil
		}
		m.preview.land(msg.body, msg.kind)
		return m, previewTick(msg.gen, m.previewRefresh)
	case previewTickMsg:
		if m.activePage != pagePreview || msg.gen != m.previewGen || m.previewOpen == nil {
			return m, nil
		}
		return m, m.previewRead(m.previewOpen, m.preview.session, msg.gen)
	case previewOpenMsg:
		// Opening a session from the watch takes it back, so the taken modal
		// is done with, and a refusal flashes on the list.
		m = m.closeTaken()
		if !m.answering(msg.Session) {
			// The refusal flashes on the list, where it can be read.
			refresh := m.exitPreviewToSessions()
			updated, flash := m.openSession(msg.Session)
			return updated, tea.Batch(refresh, flash)
		}
		return m.openSession(msg.Session)
	case flashTickMsg:
		if msg.Gen == m.flashGen {
			m.clearFlash()
		}
		return m, nil
	case terminalDetectedMsg:
		m.detectIdentity = msg.identity
		m.detectAdapter, m.detectResolution = m.resolve(msg.identity)
		m.detectResolved = true
		if m.pendingBurstEnter {
			return m.decideBurst(m.orderedMarkedSessions())
		}
		return m, nil
	case spawnProgressMsg:
		// burstTotal is deliberately not touched: it is N including the
		// trigger, while msg.Total is the external count N-1 — assigning it
		// would shrink the total mid-burst.
		m.burstDone = msg.Done
		if m.burstPipe == nil {
			return m, nil
		}
		return m, m.burstPipe.receiver()
	case spawnCompleteMsg:
		// Full success self-attaches the trigger through the ordinary selected+Quit
		// path, giving net N windows rather than N+1. A user cancel routes to
		// leave-what-opened even when all-confirmed — Ctrl-C/Esc must never attach.
		if m.burstAllConfirmed(msg) && !m.burstCancelled {
			// Emit before the Quit handoff.
			m.emitBurstSummary(msg.Batch, msg.Identity, msg.Resolution, msg.Results, true)
			m.selected = m.burstTrigger
			(&m).resetBurstState()
			return m, tea.Quit
		}
		return m.handleBurstPartialFailure(msg)
	case spawnAbortMsg:
		return m.handlePreflightAbort(msg), nil
	case spawnUnsupportedMsg:
		return m.handleUnsupportedBurst()
	case burstChannelClosedMsg:
		// Post-terminal sentinel; the terminal event already cleared pending.
		return m, nil
	}

	before := m.posture()
	model, cmd = m.dispatchInput(msg)
	return begunBy(msg, before, model, cmd), cmd
}

// dispatchInput hands a message no one arm of Update takes to whatever owns the
// keyboard and the pointer.
func (m Model) dispatchInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Until the first listing opens the kill key's prompt or a taken session's
	// modal, or finds its session gone, a key would act on rows the user hasn't
	// seen, Enter on the wrong one: typed ahead of the modal, it is dropped.
	if keyMsg, isKey := msg.(tea.KeyPressMsg); isKey && m.landingPending() {
		if keyIsCtrlC(keyMsg) {
			return m, tea.Quit
		}
		return m, nil
	}

	// Ahead of the slide-over and page arms: a wheel step re-enters Update as an
	// arrow press, so it reaches whichever of them owns the keyboard.
	if pointer, ok := msg.(tea.MouseMsg); ok {
		return m.updatePointer(pointer)
	}

	// The open slide-over owns the keyboard, so its arm sits ahead of the page
	// dispatch. Only key input is intercepted — resizes and refreshes must keep
	// reaching the model beneath, which stays live and visible.
	if m.themePanel.open {
		if keyMsg, isKey := msg.(tea.KeyPressMsg); isKey {
			return m.updateThemePanel(keyMsg)
		}
	}

	switch m.activePage {
	case PageLoading:
		keyMsg, isKey := msg.(tea.KeyPressMsg)
		if isKey && keyIsCtrlC(keyMsg) {
			return m, tea.Quit
		}
		// Outside the fatal state the loading page stays inert (animation
		// only) for race containment, so q/Esc quit only once it is active.
		if m.fatalActive && isKey && (isRuneKey(keyMsg, "q") || keyIsCode(keyMsg, tea.KeyEscape)) {
			return m, tea.Quit
		}
		return m, nil
	case PageProjects:
		return m.updateProjectsPage(msg)
	case pagePreview:
		// A WindowSizeMsg is rewritten to the inset content-region dims so the
		// preview's chrome sits inside the global gutter.
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(insetWindowSizeMsg(msg, m.contentWidth(), m.contentHeight()))
		return m, cmd
	default:
		return m.updateSessionList(msg)
	}
}

// A picker whose bootstrap runs concurrently with it and has not yet completed.
// A fatal leaves bootstrapComplete false, so a fatal'd picker reads as in flight
// too: a caller that must exclude one checks fatalActive itself. A picker that
// owed no bootstrap has no receiver.
func (m Model) bootstrapInFlight() bool {
	return m.progressReceiver != nil && !m.bootstrapComplete
}

func (m Model) createSession(dir string) (Model, tea.Cmd) {
	// The quit a fatal issues is asynchronous, so a keypress already queued can
	// still reach this: a session minted against a half-bootstrapped server is
	// exactly what the fatal exists to prevent.
	if m.fatalActive {
		return m, nil
	}
	if m.bootstrapInFlight() {
		// First stage wins: the band has already announced the pick, so a silent
		// re-target is worse than a keypress that visibly changes nothing.
		if m.stagedMint {
			return m, nil
		}
		m.stagedMint = true
		m.stagedMintDir = dir
		// The band is about to swap, and the Projects list budget is measured off
		// the rendered slot.
		m.resyncPageLayouts()
		return m, nil
	}
	return m, m.mintSession(dir)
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

// mintFailed answers a mint that failed. A failure that is a fatal, a session
// the backend made speaking a protocol Portal can't talk to, ends the run on
// the error frame, as one bootstrap's fatal does: any later mint would fail
// alike. The frame keeps the steps a loading page ran, and shows the fatal
// alone where none did. Any other failure is flashed, and the picker stays
// open.
func (m Model) mintFailed(err error) (Model, tea.Cmd) {
	if m.createFatal != nil {
		if fatal := m.createFatal(err); fatal != nil {
			m.activePage = PageLoading
			return m.enterFatal(0, fatal.Error(), fatal)
		}
	}
	cmd := m.setFlash(fmt.Sprintf(MintFailedFlash, err))
	return m, cmd
}

// MintFailedFlash is the flash of a mint that failed for a reason that is no
// fatal, the failure in place of its verb.
const MintFailedFlash = "Portal couldn't start that session: %v"

// The mint itself, with no gate: reached from the keypress on every model that
// is not mid-bootstrap, and from the terminal complete event for a staged pick.
func (m Model) mintSession(dir string) tea.Cmd {
	return func() tea.Msg {
		name, err := m.sessionCreator.CreateFromDir(dir, m.command)
		if err != nil {
			return sessionCreateErrMsg{Err: err}
		}
		return SessionCreatedMsg{SessionName: name}
	}
}

func (m Model) selectedProjectItem() (ProjectItem, bool) {
	item := m.projectList.SelectedItem()
	if item == nil {
		return ProjectItem{}, false
	}
	pi, ok := item.(ProjectItem)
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
			if m.commandPending {
				return m, nil
			}
			m.activePage = PageSessions
			// Read again so tag edits in the projects modal show on return.
			return m, m.fetchSessionsCmd()
		case isRuneKey(msg, "n"):
			return m.handleNewInCWD()
		case isRuneKey(msg, "d"):
			if m.commandPending {
				return m, nil
			}
			return m.handleDeleteProjectKey()
		case isRuneKey(msg, "e"):
			if m.commandPending {
				return m, nil
			}
			return m.handleEditProjectKey()
		// Below the SettingFilter guard, so t stays a literal filter character
		// while the / input is focused — as on Sessions.
		case isRuneKey(msg, "t"):
			return m.handleThemePanelKey()
		case keyIsCode(msg, tea.KeyEnter):
			return m.handleProjectEnter()
		}
	}

	return m, updateList(&m.projectList, msg)
}

func (m Model) handleProjectEnter() (tea.Model, tea.Cmd) {
	pi, ok := m.selectedProjectItem()
	if !ok {
		return m, nil
	}
	if m.sessionCreator == nil {
		return m, nil
	}
	m, cmd := m.createSession(pi.Project.Path)
	return m, cmd
}

func (m Model) handleDeleteProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.selectedProjectItem()
	if !ok {
		return m, nil
	}
	if m.projectStore == nil {
		return m, nil
	}
	m.modal = modalDeleteProject
	m.pendingDeletePath = pi.Project.Path
	m.pendingDeleteName = pi.Project.Name
	return m, nil
}

func (m Model) updateDeleteProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	switch {
	case isRuneKey(keyMsg, "y"):
		path, name := m.pendingDeletePath, m.pendingDeleteName
		m.modal = modalNone
		m.pendingDeletePath = ""
		m.pendingDeleteName = ""
		return m, m.deleteAndRefreshProjects(path, name)
	case keyIsCode(keyMsg, tea.KeyEscape):
		m.modal = modalNone
		m.pendingDeletePath = ""
		m.pendingDeleteName = ""
		return m, nil
	}
	return m, nil
}

func (m Model) handleEditProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.selectedProjectItem()
	if !ok {
		return m, nil
	}
	if m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}

	m.modal = modalEditProject
	m.editProject = pi.Project
	m.editName = pi.Project.Name
	m.editMode = editModeNavigate
	m.editFocus = editFieldName
	m.editChanged = false
	m.editFault = ""
	m.editAliasCursor = 0
	m.editTagCursor = 0
	m.resetEditBuffer()

	// Clone so mutating the buffer never aliases the stored project slice.
	m.editTags = slices.Clone(pi.Project.Tags)

	// Load() returns a map, so sort the matches for a stable chip order.
	allAliases, err := m.aliasEditor.Load()
	if err != nil {
		m.editAliases = nil
		m.faultEdit("couldn't read the aliases", err)
	} else {
		var matching []string
		for name, path := range allAliases {
			if path == pi.Project.Path {
				matching = append(matching, name)
			}
		}
		sort.Strings(matching)
		m.editAliases = matching
	}

	return m, nil
}

func (m *Model) resetEditBuffer() {
	m.editBuffer = ""
	m.editCursor = 0
	m.editIsNewChip = false
}

func (m Model) updateEditProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.editFault = ""
	if m.editMode == editModeEdit {
		return m.updateEditModeKey(keyMsg)
	}
	return m.updateNavigateModeKey(keyMsg)
}

func (m Model) updateNavigateModeKey(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyMsg.Code {
	case tea.KeyEscape:
		return m.closeEditModal()

	case tea.KeyTab:
		if keyMsg.Mod&tea.ModShift != 0 {
			m.focusField(m.prevField())
		} else {
			m.focusField(m.nextField())
		}
		return m, nil

	case tea.KeyDown:
		m.focusField(m.nextField())
		return m, nil

	case tea.KeyUp:
		m.focusField(m.prevField())
		return m, nil

	case tea.KeyLeft:
		m.moveElement(-1)
		return m, nil

	case tea.KeyRight:
		m.moveElement(+1)
		return m, nil

	case tea.KeyEnter:
		return m.enterEditFromNavigate()

	default:
		if keyMsg.Mod != 0 || keyMsg.Text == "" {
			return m, nil
		}
		switch keyMsg.Text {
		case "x":
			return m.deleteFocusedChip()
		case "e":
			// The + add slot uses `+`/Enter, not `e`.
			if m.editFocus == editFieldName || m.focusedOnChip() {
				return m.enterEditFromNavigate()
			}
			return m, nil
		case "+":
			if m.focusedOnAddSlot() {
				return m.enterEditFromNavigate()
			}
			return m, nil
		}
		return m, nil
	}
}

func (m Model) updateEditModeKey(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyMsg.Code {
	case tea.KeyEscape:
		return m.discardEdit()

	case tea.KeyEnter:
		return m.commitEdit()

	case tea.KeyLeft:
		if m.editCursor > 0 {
			m.editCursor--
		}
		return m, nil

	case tea.KeyRight:
		if m.editCursor < len([]rune(m.editBuffer)) {
			m.editCursor++
		}
		return m, nil

	case tea.KeyBackspace:
		m.backspaceEditBuffer()
		return m, nil

	default:
		// In edit mode x is a literal character, not a delete.
		if keyMsg.Mod != 0 || keyMsg.Text == "" {
			return m, nil
		}
		m.insertEditRunes(keyMsg.Text)
		return m, nil
	}
}

func (m Model) nextField() editField {
	switch m.editFocus {
	case editFieldName:
		return editFieldAliases
	case editFieldAliases:
		return editFieldTags
	default:
		return editFieldName
	}
}

func (m Model) prevField() editField {
	switch m.editFocus {
	case editFieldName:
		return editFieldTags
	case editFieldTags:
		return editFieldAliases
	default:
		return editFieldName
	}
}

// focusField lands a chip field on its trailing + add slot — the common
// action; ← then reaches the existing chips.
func (m *Model) focusField(field editField) {
	m.editFocus = field
	switch field {
	case editFieldAliases:
		m.editAliasCursor = len(m.editAliases)
	case editFieldTags:
		m.editTagCursor = len(m.editTags)
	}
}

// Bounded to [0, len] — index len is the + add slot. A no-op on Name.
func (m *Model) moveElement(delta int) {
	switch m.editFocus {
	case editFieldAliases:
		m.editAliasCursor = clampInt(m.editAliasCursor+delta, 0, len(m.editAliases))
	case editFieldTags:
		m.editTagCursor = clampInt(m.editTagCursor+delta, 0, len(m.editTags))
	}
}

func (m Model) focusedChips() (chips []string, idx int, ok bool) {
	switch m.editFocus {
	case editFieldAliases:
		return m.editAliases, m.editAliasCursor, true
	case editFieldTags:
		return m.editTags, m.editTagCursor, true
	default:
		return nil, 0, false
	}
}

func (m Model) focusedOnChip() bool {
	chips, idx, ok := m.focusedChips()
	return ok && idx < len(chips)
}

func (m Model) focusedOnAddSlot() bool {
	chips, idx, ok := m.focusedChips()
	return ok && idx == len(chips)
}

// Persists the delete immediately; a no-op on the + add slot or Name.
func (m Model) deleteFocusedChip() (tea.Model, tea.Cmd) {
	if !m.focusedOnChip() {
		return m, nil
	}
	switch m.editFocus {
	case editFieldAliases:
		m.removeAlias(m.editAliasCursor)
	case editFieldTags:
		m.removeTag(m.editTagCursor)
	}
	return m, nil
}

// faultEdit says in the modal why an edit wasn't kept.
func (m *Model) faultEdit(what string, err error) {
	m.editFault = fmt.Sprintf("%s: %v", what, err)
}

func (m Model) enterEditFromNavigate() (tea.Model, tea.Cmd) {
	m.editMode = editModeEdit
	switch m.editFocus {
	case editFieldName:
		m.editBuffer = m.editName
		m.editIsNewChip = false
	default:
		chips, idx, _ := m.focusedChips()
		if idx < len(chips) {
			m.editBuffer = chips[idx]
			m.editIsNewChip = false
		} else {
			m.editBuffer = ""
			m.editIsNewChip = true
		}
	}
	m.editCursor = len([]rune(m.editBuffer))
	return m, nil
}

// Never discards — all work is already persisted; it only refreshes the cached
// records when something changed this session.
func (m Model) closeEditModal() (tea.Model, tea.Cmd) {
	m.modal = modalNone
	if m.editChanged {
		m.editChanged = false
		return m, m.loadProjects()
	}
	return m, nil
}

func (m *Model) insertEditRunes(text string) {
	runes := []rune(m.editBuffer)
	pos := clampInt(m.editCursor, 0, len(runes))
	inserted := []rune(text)
	out := make([]rune, 0, len(runes)+len(inserted))
	out = append(out, runes[:pos]...)
	out = append(out, inserted...)
	out = append(out, runes[pos:]...)
	m.editBuffer = string(out)
	m.editCursor = pos + len(inserted)
}

func (m *Model) backspaceEditBuffer() {
	if m.editCursor == 0 {
		return
	}
	runes := []rune(m.editBuffer)
	pos := clampInt(m.editCursor, 0, len(runes))
	m.editBuffer = string(runes[:pos-1]) + string(runes[pos:])
	m.editCursor = pos - 1
}

// A brand-new chip vanishes, an existing chip or Name keeps its prior value.
// Nothing persists.
func (m Model) discardEdit() (tea.Model, tea.Cmd) {
	m.editMode = editModeNavigate
	m.resetEditBuffer()
	// No slice mutation is needed either way — the buffer was never written
	// through — but the index must be re-clamped back into bounds.
	switch m.editFocus {
	case editFieldAliases:
		m.editAliasCursor = clampInt(m.editAliasCursor, 0, len(m.editAliases))
	case editFieldTags:
		m.editTagCursor = clampInt(m.editTagCursor, 0, len(m.editTags))
	}
	return m, nil
}

// Always exits edit mode. A value that can't be kept leaves the field as it was,
// the modal saying why.
func (m Model) commitEdit() (tea.Model, tea.Cmd) {
	value := strings.TrimSpace(m.editBuffer)
	field := m.editFocus
	m.editMode = editModeNavigate

	switch field {
	case editFieldName:
		m.commitName(value)
	case editFieldAliases:
		m.commitAlias(value)
	case editFieldTags:
		m.commitTag(value)
	}

	m.resetEditBuffer()
	return m, nil
}

// An empty Name reverts to the prior value — no Rename call, no error.
func (m *Model) commitName(value string) {
	if value == "" {
		return
	}
	if value == m.editName {
		return
	}
	if m.projectEditor != nil {
		if err := m.projectEditor.Rename(m.editProject.Path, value, "cli"); err != nil {
			m.faultEdit("couldn't rename the project", err)
			return
		}
	}
	m.editName = value
	m.editChanged = true
}

// Empty deletes the chip, and a duplicate dedupes silently: an edited chip goes,
// the one it repeats staying.
func (m *Model) commitAlias(value string) {
	idx := m.editAliasCursor
	switch at := slices.Index(m.editAliases, value); {
	case value == "" || at >= 0 && at != idx:
		m.dropAlias(idx)
	case at < 0:
		m.saveAlias(idx, value)
	}
}

// saveAlias stores value for the chip at idx, or for a new one past the last.
// The old alias goes only once the new one is stored, so a failure between the
// two leaves both, as the modal then shows.
func (m *Model) saveAlias(idx int, value string) {
	if err := m.storeAlias(value); err != nil {
		m.editFault = err.Error()
		return
	}
	m.editChanged = true
	m.editAliases = slices.Insert(m.editAliases, idx, value)
	if idx+1 < len(m.editAliases) {
		m.removeAlias(idx + 1)
		return
	}
	m.editAliasCursor = len(m.editAliases)
}

// storeAlias points the alias name at the project, unless it already names
// another directory. Its error is the user's to read.
func (m *Model) storeAlias(name string) error {
	if m.aliasEditor == nil {
		return nil
	}
	all, err := m.aliasEditor.Load()
	if err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	if path, held := all[name]; held && path != m.editProject.Path {
		return fmt.Errorf("alias %s already names %s", name, resolver.AbbreviateHome(m.home, path))
	}
	if err := m.aliasEditor.SetAndSave(name, m.editProject.Path, "cli"); err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	return nil
}

// Empty deletes; a duplicate dedupes silently (tags are case-sensitive).
func (m *Model) commitTag(value string) {
	idx := m.editTagCursor
	tag, ok := project.NormaliseTag(value)
	switch at := slices.Index(m.editTags, tag); {
	case !ok || at >= 0 && at != idx:
		m.dropTag(idx)
	case at < 0:
		m.saveTag(idx, tag)
	}
}

// saveTag stores tag in place of the chip at idx, or as a new one past the last.
func (m *Model) saveTag(idx int, tag string) {
	added := idx == len(m.editTags)
	if err := m.storeTag(idx, tag); err != nil {
		m.faultEdit("couldn't save tag "+tag, err)
		return
	}
	m.editChanged = true
	if added {
		m.editTags = append(m.editTags, tag)
		m.editTagCursor = len(m.editTags)
		return
	}
	m.editTags[idx] = tag
}

func (m *Model) storeTag(idx int, tag string) error {
	switch {
	case m.projectEditor == nil:
		return nil
	case idx < len(m.editTags):
		return m.projectEditor.ReplaceTag(m.editProject.Path, m.editTags[idx], tag)
	}
	return m.projectEditor.AddTag(m.editProject.Path, tag)
}

// dropAlias takes the chip at idx away, a new one past the last having nothing
// to take, and moves on to the + add slot.
func (m *Model) dropAlias(idx int) {
	if idx == len(m.editAliases) || m.removeAlias(idx) {
		m.editAliasCursor = len(m.editAliases)
	}
}

func (m *Model) dropTag(idx int) {
	if idx == len(m.editTags) || m.removeTag(idx) {
		m.editTagCursor = len(m.editTags)
	}
}

// removeAlias deletes the alias at idx from the store and the modal. One the
// store keeps keeps its chip.
func (m *Model) removeAlias(idx int) bool {
	name := m.editAliases[idx]
	if m.aliasEditor != nil {
		if _, err := m.aliasEditor.DeleteAndSave(name, "cli"); err != nil {
			m.faultEdit("couldn't remove alias "+name, err)
			return false
		}
	}
	m.editAliases = slices.Delete(m.editAliases, idx, idx+1)
	m.editChanged = true
	return true
}

func (m *Model) removeTag(idx int) bool {
	tag := m.editTags[idx]
	if m.projectEditor != nil {
		if err := m.projectEditor.RemoveTag(m.editProject.Path, tag); err != nil {
			m.faultEdit("couldn't remove tag "+tag, err)
			return false
		}
	}
	m.editTags = slices.Delete(m.editTags, idx, idx+1)
	m.editChanged = true
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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

// No ⚠ glyph (the band prepends it) and no "nothing opened" suffix — a pre-emptive
// block attempts nothing. It names neither the identity nor "see docs": on a named
// terminal it co-renders with the banner, which supplies both.
const (
	multiSelectBlockedUnsureFlash = "multi-select isn't available: " + spawn.UnsureTerminal
	multiSelectBlockedRemoteFlash = "multi-select isn't available over a remote connection"
	multiSelectBlockedNamedFlash  = "multi-select isn't available on this terminal"
)

func multiSelectBlockedFlashText(id spawn.Identity) string {
	switch {
	case id.Unsure:
		return multiSelectBlockedUnsureFlash
	case id.IsNull():
		return multiSelectBlockedRemoteFlash
	}
	return multiSelectBlockedNamedFlash
}

// Entry or a toggle on a header row (or an empty list) marks nothing rather than
// being special-cased.
func (m Model) handleMultiSelectToggle() (tea.Model, tea.Cmd) {
	if !m.multiSelectMode {
		// Proactive block: on a resolved-unsupported terminal `m` must not open a
		// walkable dead-end mode whose Enter can never fire a burst. Detection
		// unwired reports false here, so `m` still enters the mode.
		if m.DetectUnsupported() {
			cmd := m.setFlash(multiSelectBlockedFlashText(m.detectIdentity))
			return m, cmd
		}
		m.multiSelectMode = true
		m.selectedSessions = map[string]struct{}{}
		if si, ok := m.selectedSessionItem(); ok {
			m.selectedSessions[si.Session.Name] = struct{}{}
		}
		(&m).refreshSessionDelegate()
		return m, nil
	}
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	if m.selectedSessions == nil {
		m.selectedSessions = map[string]struct{}{}
	}
	name := si.Session.Name
	if _, marked := m.selectedSessions[name]; marked {
		delete(m.selectedSessions, name)
	} else {
		m.selectedSessions[name] = struct{}{}
	}
	(&m).refreshSessionDelegate()
	return m, nil
}

func (m Model) exitMultiSelect() Model {
	m.multiSelectMode = false
	m.selectedSessions = nil
	(&m).refreshSessionDelegate()
	return m
}

// Commits the marked set; the cursor is irrelevant. N=0 exits the mode without
// opening anything — it is not a quit.
func (m Model) handleMultiSelectEnter() (tea.Model, tea.Cmd) {
	switch len(m.selectedSessions) {
	case 0:
		m = m.exitMultiSelect()
		return m, nil
	case 1:
		var name string
		// len == 1, so this ranges once, binding the sole key.
		for name = range m.selectedSessions {
		}
		return m.openSession(name)
	default:
		return m.beginBurst(m.orderedMarkedSessions())
	}
}

func (m Model) handleKillKey() (tea.Model, tea.Cmd) {
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	if m.sessionKiller == nil {
		return m, nil
	}
	m.modal = modalKillConfirm
	m.pendingKill = si.Session
	return m, nil
}

func (m Model) updateModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok && keyIsCtrlC(keyMsg) {
		return m, tea.Quit
	}

	switch m.modal {
	case modalKillConfirm:
		return m.updateKillConfirmModal(msg)
	case modalTaken:
		return m.updateTakenModal(msg)
	case modalRename:
		return m.updateRenameModal(msg)
	case modalDeleteProject:
		return m.updateDeleteProjectModal(msg)
	case modalEditProject:
		return m.updateEditProjectModal(msg)
	case modalHelp:
		return m.updateHelpModal(msg)
	default:
		return m, nil
	}
}

// Key-exclusive: Esc must not fall through to the page's clear-filter/quit —
// help opened over an applied filter dismisses the help only.
func (m Model) updateHelpModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case isRuneKey(keyMsg, "?") || keyIsCode(keyMsg, tea.KeyEscape):
		m.modal = modalNone
	case keyIsCode(keyMsg, tea.KeyUp):
		m.helpScroll = m.helpScrolledBy(-1)
	case keyIsCode(keyMsg, tea.KeyDown):
		m.helpScroll = m.helpScrolledBy(+1)
	}
	return m, nil
}

// helpScrolledBy is the help modal's scroll moved delta rows, held within
// what the room the modal has lets it scroll, from where it's drawn.
func (m Model) helpScrolledBy(delta int) int {
	entries, legend := m.helpModalEntries()
	furthest := helpModalLayout(entries, legend, false, m.themeState.active, m.colourless).maxOffset(modalRoom(m.contentHeight()))
	return min(max(min(m.helpScroll, furthest)+delta, 0), furthest)
}

// helpModalEntries are the keys and legend the help modal lists over the
// active page: filtered through the same slice the footer renders from, so a
// blocked key leaves both surfaces in lockstep.
func (m Model) helpModalEntries() ([]keymapEntry, []helpLegendEntry) {
	if m.activePage == PageProjects {
		return m.projectsHelpKeymap(), nil
	}
	return m.sessionsHelpKeymap(), sessionsIndicatorLegend(m.themeState.active, m.colourless)
}

func (m Model) viewHelpModal() string {
	entries, legend := m.helpModalEntries()
	return renderHelpModalOnClearedCanvas(entries, legend, m.helpScroll, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
}

func (m Model) updateKillConfirmModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	name, fromInside := m.pendingKill.Name, m.killFromInside
	switch {
	case isRuneKey(keyMsg, "y"):
		killer := m.sessionKiller
		if fromInside {
			killer = m.askedKiller
		}
		m = m.closeKillConfirm()
		return m, m.actAndRefresh(func() error { return killer.KillSession(name) })
	case fromInside && keyIsCode(keyMsg, tea.KeyEscape):
		// Cancel puts the user back where they were: in the session.
		return m.closeKillConfirm().openSession(name)
	case keyIsCode(keyMsg, tea.KeyEscape), fromInside && isRuneKey(keyMsg, killKeyDetach):
		// k's cancel and the kill key's d both stay in the picker; `n` falls
		// through to the ignore-all tail.
		return m.closeKillConfirm(), nil
	}
	return m, nil
}

func (m Model) closeKillConfirm() Model {
	m.modal = modalNone
	m.pendingKill = Session{}
	m.killFromInside = false
	return m
}

// Enter takes the session back, attaching it here; Space watches it in the
// preview, attaching nothing; Esc leaves it where it went, going to the
// picker, re-read, the cursor still on its row. Every other key is ignored.
func (m Model) updateTakenModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	if m.takenEnded {
		return m.updateTakenEnded(keyMsg)
	}
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter):
		name := m.takenSession.Name
		return m.closeTaken().openSession(name)
	case keyIsCode(keyMsg, tea.KeySpace):
		return m.watchTaken()
	case keyIsCode(keyMsg, tea.KeyEscape):
		m = m.closeTaken()
		return m, m.fetchSessionsCmd()
	}
	return m, nil
}

// Once the taken session has ended, Enter and Esc go to the picker, re-read
// so the session's row is gone, Esc as it does before; q quits, to the shell.
// Every other key is ignored, so one pressed as the modal turns does nothing
// it didn't mean.
func (m Model) updateTakenEnded(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter), keyIsCode(keyMsg, tea.KeyEscape):
		m = m.closeTaken()
		return m, m.fetchSessionsCmd()
	case isRuneKey(keyMsg, takenKeyQuit):
		return m, tea.Quit
	}
	return m, nil
}

// watchTaken opens the preview on the taken session, which closes back to
// the modal. With no preview to open, the modal stays.
func (m Model) watchTaken() (tea.Model, tea.Cmd) {
	cmd, ok := m.openSessionPreview(m.takenSession)
	if !ok {
		return m, nil
	}
	m.modal, m.watchingTaken = modalNone, true
	m.activePage = pagePreview
	return m, cmd
}

// closeTaken closes the taken modal, and the watch of it with the modal.
func (m Model) closeTaken() Model {
	m.modal, m.watchingTaken, m.takenEnded = modalNone, false, false
	m.takenSession, m.takenBy = Session{}, ""
	return m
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

// flashError flashes err's own words, which are the user's to read.
func (m Model) flashError(err error) (tea.Model, tea.Cmd) {
	cmd := m.setFlash(err.Error())
	return m, cmd
}

func (m Model) handleRenameKey() (tea.Model, tea.Cmd) {
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	if m.sessionLabeller == nil {
		return m, nil
	}
	m.modal = modalRename
	m.renameTarget = si.Session
	ti := textinput.New()
	// No inline prompt: the modal renders its own labelled input box, so a
	// prompt here would double up inside it.
	ti.Prompt = ""
	ti.SetValue(m.renameTarget.DisplayName())
	ti.Focus()
	m.renameInput = ti
	return m, nil
}

func (m Model) updateRenameModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if ok {
		switch keyMsg.Code {
		case tea.KeyEnter:
			name, label := m.renameTarget.Name, m.renameInput.Value()
			m.modal = modalNone
			m.renameTarget = Session{}
			return m, m.actAndRefresh(func() error { return m.sessionLabeller.SetLabel(name, label) })
		case tea.KeyEscape:
			m.modal = modalNone
			m.renameTarget = Session{}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.renameInput, cmd = m.renameInput.Update(msg)
	return m, cmd
}

func (m Model) handleNewInCWD() (tea.Model, tea.Cmd) {
	if m.sessionCreator == nil {
		return m, nil
	}
	m, cmd := m.createSessionInCWD()
	return m, cmd
}

func (m Model) createSessionInCWD() (Model, tea.Cmd) {
	return m.createSession(m.cwd)
}

func (m Model) handleSessionListEnter() (tea.Model, tea.Cmd) {
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	return m.openSession(si.Session.Name)
}

// Alt-screen is set declaratively here so page composers stay string builders.
func (m Model) View() tea.View {
	// First-paint gate: under an adaptive pair, hold the real paint until the gate
	// resolves — painting first risks a visible flip of the whole theme. It holds
	// every owned-canvas surface, including the cold-path loading page.
	if !m.modeResolved() {
		v := tea.NewView(m.blankFrame())
		v.AltScreen = true
		return v
	}
	v := tea.NewView(m.fillCanvas(m.viewString()))
	v.AltScreen = true
	// Pointer input (pointer.go). Without it a terminal keeps a swipe for its own
	// scrollback, which the alt screen has none of.
	v.MouseMode = tea.MouseModeCellMotion
	// Under NO_COLOR the terminal keeps its native bg: leaving BackgroundColor
	// nil completes the canvas suppression.
	if m.colourless {
		return v
	}
	// Belt-and-braces gutter fill only — it paints the terminal's padding outside
	// the rendered grid on terminals that honour OSC 11. In-grid correctness does
	// not depend on it; fillCanvas paints every interior cell explicitly.
	v.BackgroundColor = m.themeState.active.Canvas.Color()
	return v
}

// Deliberately paints no canvas background — the mode is undecided, so committing
// to either canvas here is the flip the gate exists to avoid.
func (m Model) blankFrame() string {
	w, h := m.termDims()
	blank := strings.Repeat(" ", w)
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}
	return strings.Join(lines, "\n")
}

// Hinset and Vinset are the global content gutter, in cells and rows. It is
// folded into the width and height budgets at every SetSize site — part of the
// budget, not an uncounted band — so the pagination invariant stays exact.
const (
	Hinset = 2
	Vinset = 1
)

// Pre-first-WindowSizeMsg dimensions, so the frame never sizes to zero and
// blanks the screen.
const (
	fallbackTermWidth  = 80
	fallbackTermHeight = 24
)

func (m Model) termDims() (w, h int) {
	return dimsOrFallback(m.termWidth, m.termHeight)
}

func dimsOrFallback(w, h int) (width, height int) {
	width, height = w, h
	if width <= 0 {
		width = fallbackTermWidth
	}
	if height <= 0 {
		height = fallbackTermHeight
	}
	return width, height
}

// Clamps the inset to 0 when the dimension cannot hold it, so a tiny terminal
// degrades rather than producing a negative region.
func insetRegion(dim, inset int) int {
	if dim <= 2*inset {
		return dim
	}
	return dim - 2*inset
}

func (m Model) contentWidth() int {
	w, _ := m.termDims()
	return insetRegion(w, Hinset)
}

// Rewrites a resize to the inset content-region size so a sub-model that frames
// its own view sits inside the gutter. Any other message passes through.
func insetWindowSizeMsg(msg tea.Msg, contentW, contentH int) tea.Msg {
	wsm, ok := msg.(tea.WindowSizeMsg)
	if !ok {
		return msg
	}
	wsm.Width = contentW
	wsm.Height = contentH
	return wsm
}

// The vertical inset is subtracted in addition to what the list budget reserves.
func (m Model) contentHeight() int {
	_, h := m.termDims()
	return insetRegion(h, Vinset)
}

// listFloor is the least height a page's list is worth drawing at: its title
// and a blank, a group's heading over a session or a project's two lines, and a
// blank over the pagination dots.
const listFloor = 6

// stayingBandRows is how many rows a band that stays may take, its own blank
// among them, so either page keeps its footer, its list's floor, and at least
// half of the rows the two share.
func (m Model) stayingBandRows() int {
	width := m.contentWidth()
	footer := max(m.sessionFooterHeight(width), m.projectFooterHeight(width))
	shared := m.contentHeight() - m.headerHeight(width) - footer
	return min(shared-listFloor, shared/2)
}

// The last layer over the composed page, bar the theme slide-over, which is
// composited on the way out so the fill never paints over a panel cell.
func (m Model) fillCanvas(view string) string {
	w, h := m.termDims()
	contentW := m.contentWidth()
	contentH := m.contentHeight()
	filled := fillPaneCanvas(view, contentW, contentH, m.themeState.active, m.colourless)
	content := m.overlayThemePanelOnContent(filled, contentW, contentH)
	// NO_COLOR: keep the layout, but every gutter cell is a plain space with no
	// background SGR.
	if m.colourless {
		return insetColourless(content, w, h, contentW, contentH)
	}
	return insetCanvasCanvas(strings.Split(content, "\n"), w, h, contentW, canvasStyle(m.themeState.active))
}

// The position is load-bearing: after the fill, because the panel is opaque and
// paints its own cells, so the fill's backfill and pad must not process them;
// before the gutter inset, because the panel's right edge is the content region's,
// not the terminal's.
func (m Model) overlayThemePanelOnContent(content string, contentW, contentH int) string {
	if !m.themePanel.open {
		return content
	}
	// Re-stamped per frame rather than trusted from the last size-apply: a band
	// raised or cleared by a message the panel never sees would otherwise leave
	// the panel a row out of step with the page under it.
	p := m.themePanel
	p.bandRows = m.pageBandHeight()
	panel := renderThemePanel(p, contentH, m.themeState.active, m.colourless)
	return overlayThemePanel(content, panel, contentW)
}

// The band the page beneath the panel composes, in rows. Measured off the same
// slot renderers the pages' own height budgets use, so panel and page cannot
// disagree about how far the section header moved.
func (m Model) pageBandHeight() int {
	if m.activePage == PageProjects {
		return m.projectBandHeight()
	}
	return (&m).sessionBandHeight()
}

// Shared by both inset placers so coloured and colourless frames match in layout.
func gutterPadding(w, h, contentW, contentH int) (leftPad, rightPad, topPad, botPad int) {
	hGutter := w - contentW
	leftPad = hGutter / 2
	rightPad = hGutter - leftPad
	vGutter := h - contentH
	topPad = vGutter / 2
	botPad = vGutter - topPad
	return leftPad, rightPad, topPad, botPad
}

func insetCanvasCanvas(contentRows []string, w, h, contentW int, canvas lipgloss.Style) string {
	leftPad, rightPad, topPad, botPad := gutterPadding(w, h, contentW, len(contentRows))

	fullBlank := canvas.Render(strings.Repeat(" ", w))
	leftCol := ""
	if leftPad > 0 {
		leftCol = canvas.Render(strings.Repeat(" ", leftPad))
	}
	rightCol := ""
	if rightPad > 0 {
		rightCol = canvas.Render(strings.Repeat(" ", rightPad))
	}

	out := make([]string, 0, h)
	for range topPad {
		out = append(out, fullBlank)
	}
	for _, row := range contentRows {
		out = append(out, leftCol+row+rightCol)
	}
	for range botPad {
		out = append(out, fullBlank)
	}
	return strings.Join(out, "\n")
}

// Must keep fillPaneCanvas's line geometry; only the SGR-free padding differs.
func fillColourless(view string, w, h int) string {
	blank := strings.Repeat(" ", w)
	lines := strings.Split(view, "\n")
	out := make([]string, 0, h)
	for _, line := range lines {
		if len(out) == h {
			break
		}
		line = strings.TrimRight(line, " ")
		gap := w - lipgloss.Width(line)
		if gap > 0 {
			line += strings.Repeat(" ", gap)
		}
		out = append(out, line)
	}
	for len(out) < h {
		out = append(out, blank)
	}
	return strings.Join(out, "\n")
}

// Must keep insetCanvasCanvas's geometry; only the SGR-free gutters differ.
func insetColourless(content string, w, h, contentW, contentH int) string {
	leftPad, rightPad, topPad, botPad := gutterPadding(w, h, contentW, contentH)

	fullBlank := strings.Repeat(" ", w)
	leftCol := strings.Repeat(" ", leftPad)
	rightCol := strings.Repeat(" ", rightPad)

	out := make([]string, 0, h)
	for range topPad {
		out = append(out, fullBlank)
	}
	for row := range strings.SplitSeq(content, "\n") {
		out = append(out, leftCol+row+rightCol)
	}
	for range botPad {
		out = append(out, fullBlank)
	}
	return strings.Join(out, "\n")
}

// Folds the canvas background into every SGR that resets the background to
// default, so bare spacer cells cannot bleed the terminal's own theme through.
// SGRs setting an explicit background are left untouched. The parser is passed in
// so the per-line loop reuses one instance; sharing is safe — Params is unread.
func backfillCanvasBackground(line, canvasBg string, parser *ansi.Parser) string {
	if canvasBg == "" {
		return line
	}
	canvasSetParams := strings.Split(canvasBg, ";")

	var b strings.Builder
	b.Grow(len(line) + len(canvasBg) + 8)

	src := []byte(line)
	state := byte(0)
	bgActive := false

	// Content arrives grapheme-by-grapheme, so buffer a contiguous run and wrap it
	// once rather than per cell — that keeps the rendered text searchable and the
	// SGR overhead minimal.
	var run []byte
	flushRun := func() {
		if len(run) == 0 {
			return
		}
		if bgActive {
			b.Write(run)
		} else {
			// Close with a reset so no state leaks past the run.
			b.WriteString("\x1b[")
			b.WriteString(canvasBg)
			b.WriteByte('m')
			b.Write(run)
			b.WriteString("\x1b[m")
		}
		run = run[:0]
	}

	for len(src) > 0 {
		seq, width, n, newState := ansi.DecodeSequence(src, state, parser)
		if n == 0 {
			break
		}
		isSGR := ansi.HasCsiPrefix(seq) && seq[len(seq)-1] == 'm'
		switch {
		case isSGR:
			flushRun()
			params := sgrParamsList(string(seq))
			bgActive = sgrBackgroundActive(bgActive, params)
			if !bgActive {
				// The sequence dropped the bg to terminal-default; fold the
				// canvas params into it so the following cells stay painted.
				b.WriteString(rewriteSGRWithCanvasBg(params, canvasSetParams))
				bgActive = true
			} else {
				b.Write(seq)
			}
		case width > 0:
			run = append(run, seq...)
		default:
			flushRun()
			b.Write(seq)
		}
		src = src[n:]
		state = newState
	}
	flushRun()
	return b.String()
}

func rewriteSGRWithCanvasBg(originalParams, canvasParams []string) string {
	merged := make([]string, 0, len(originalParams)+len(canvasParams))
	for _, p := range originalParams {
		// A bare reset arrives as one empty param; substitute an explicit "0"
		// so the rewritten sequence has no leading ";".
		if p == "" {
			merged = append(merged, "0")
			continue
		}
		merged = append(merged, p)
	}
	merged = append(merged, canvasParams...)
	return "\x1b[" + strings.Join(merged, ";") + "m"
}

// A bare "\x1b[m" yields a single empty element, which callers treat as a full
// reset.
func sgrParamsList(seq string) []string {
	inner := strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
	if inner == "" {
		return []string{""}
	}
	return strings.Split(inner, ";")
}

// Folds an SGR sequence's parameters into the running "is an explicit background
// active?" flag. Extended-colour runs are consumed whole so a colour channel
// value that happens to equal a bg code can never be misread as a bg change.
func sgrBackgroundActive(active bool, params []string) bool {
	for i := 0; i < len(params); i++ {
		switch p := params[i]; {
		case p == "" || p == "0" || p == "49":
			active = false
		case p == "48":
			active = true
			i = consumeExtendedColorRun(params, i)
		case p == "38":
			i = consumeExtendedColorRun(params, i)
		case isNamedBackground(p):
			active = true
		}
	}
	return active
}

// Returns the index of the last channel parameter of an extended-colour SGR run
// starting at i (38/48 followed by 2;r;g;b or 5;n). An over-run index needs no
// clamp — the caller's loop re-checks the bound.
func consumeExtendedColorRun(params []string, i int) int {
	if i+1 >= len(params) {
		return i
	}
	switch params[i+1] {
	case "2":
		return i + 4
	case "5":
		return i + 2
	}
	return i
}

func isNamedBackground(p string) bool {
	switch p {
	case "40", "41", "42", "43", "44", "45", "46", "47",
		"100", "101", "102", "103", "104", "105", "106", "107":
		return true
	}
	return false
}

// Derived through lipgloss so the backfill folds the same bytes the leaf styles
// paint. An empty result disables the backfill.
func canvasBgParams(c color.Color) string {
	probe := lipgloss.NewStyle().Background(c).Render(" ")
	idx := strings.IndexByte(probe, 'm')
	if idx <= 0 || !strings.HasPrefix(probe, "\x1b[") {
		return ""
	}
	return probe[len("\x1b["):idx]
}

// Strips bubbles/list's trailing block-padding first. An over-width line is never
// truncated here — horizontal overflow is handled by name truncation.
func padLineToCanvasWidth(line string, width int, canvas lipgloss.Style) string {
	line = strings.TrimRight(line, " ")
	gap := width - lipgloss.Width(line)
	if gap <= 0 {
		return line
	}
	return line + canvas.Render(strings.Repeat(" ", gap))
}

func (m Model) viewString() string {
	switch m.activePage {
	case PageLoading:
		return m.viewLoading()
	case PageProjects:
		return m.viewProjectList()
	case pagePreview:
		return m.preview.View()
	default:
		return m.viewSessionList()
	}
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

// With a modal open the page chrome is not composed at all: only the centred
// panel is returned, and the outer fill paints the cleared backdrop.
func (m Model) viewProjectList() string {
	switch m.modal {
	case modalDeleteProject:
		return renderDeleteModalOnClearedCanvas(m.pendingDeleteName, m.pendingDeletePath, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
	case modalEditProject:
		return renderEditModalOnClearedCanvas(m, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
	case modalHelp:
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
		if m.commandPending {
			return renderCommandPendingFooter(m.contentWidth(), m.themeState.active, m.colourless)
		}
		// Gated after command-pending so that footer wins.
		if m.projectListEmpty() {
			return renderEmptyProjectsFooter(m.contentWidth(), m.themeState.active, m.colourless)
		}
		return renderProjectsFooter(m.projectsHelpKeymap(), m.contentWidth(), m.themeState.active, m.colourless)
	}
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

// The composed view and the height budget must resolve the header here, against
// the same width and mode.
func (m Model) renderHeader() string {
	return renderHeaderBlock(m.contentWidth(), m.themeState.active, m.colourless)
}

// Named-only: the !IsNull() leg keeps a NULL/remote client from claiming the row,
// since its banner would carry nothing actionable. Both the header swap and the
// signpost suppression read this predicate, so they cannot drift.
func (m Model) unsupportedBannerActive() bool {
	return m.DetectUnsupported() && !m.multiSelectMode && !m.detectIdentity.IsNull()
}

// Filters the copy only, so the footer cannot advertise a key that can only flash.
// A narrow or short terminal is deliberately not filtered: that is a space
// shortage the panel degrades for, not a capability absence.
func (m Model) sessionsHelpKeymap() []keymapEntry {
	entries := sessionsKeymap()
	if m.multiKeyBlocked() {
		entries = dropKeymapKey(entries, "m")
	}
	if m.themeKeyBlocked() {
		entries = dropKeymapKey(entries, "t")
	}
	return entries
}

// Filters `t` alone — `m` is a Sessions binding this page never lists.
func (m Model) projectsHelpKeymap() []keymapEntry {
	entries := projectsKeymap()
	if m.themeKeyBlocked() {
		entries = dropKeymapKey(entries, "t")
	}
	return entries
}

// Detection resolving unsupported while the mode is open still leaves `m` a live
// row-toggle, hence the second leg.
func (m Model) multiKeyBlocked() bool {
	return m.DetectUnsupported() && !m.multiSelectMode
}

// Under NO_COLOR the panel previews nothing and a commit would persist a choice
// with no visible feedback.
func (m Model) themeKeyBlocked() bool {
	return m.colourless
}

// Preserves order; only the blocked path pays the allocation.
func dropKeymapKey(entries []keymapEntry, key string) []keymapEntry {
	filtered := make([]keymapEntry, 0, len(entries))
	for _, e := range entries {
		if e.Key == key {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered
}

// A no-newline listView has no tail, so header is returned bare.
func replaceHeaderLine(listView, header string) string {
	idx := strings.IndexByte(listView, '\n')
	if idx < 0 {
		return header
	}
	return header + listView[idx:]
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

// Measured against the same width and mode the render uses, so the reserved
// budget and the render agree exactly.
func (m Model) headerHeight(width int) int {
	return lipgloss.Height(renderHeaderBlock(width, m.themeState.active, m.colourless))
}

// Preserves the title row byte-for-byte and renders at the body's existing
// height, so the composed view height is unchanged.
func (m Model) replaceListBodyWithNoMatches(listView string) string {
	bodyHeight := max(
		m.sessionList.Height()-1, 1)
	body := renderNoMatchesBody(m.sessionList.FilterValue(), m.contentWidth(), bodyHeight, m.themeState.active, m.colourless)
	idx := strings.IndexByte(listView, '\n')
	if idx < 0 {
		return listView + "\n" + body
	}
	return listView[:idx+1] + body
}

const byTagSignpostText = "No tags yet — add tags in a project's editor: press x for projects, then e to edit"
