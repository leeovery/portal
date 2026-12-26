package tui

import (
	"context"
	"log/slog"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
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

type SessionLister interface {
	ListSessions() ([]Session, error)
}

// ProjectStore is projects.json. Load gives the projects the last used first.
type ProjectStore interface {
	Load() (project.Catalog, error)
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

type ProjectEditor interface {
	Rename(path, newName, via string) error
}

// Mutations go through the audited combined methods, not raw Set/Delete/Save, so
// every TUI alias edit is audited; Load stays for the collision pre-check.
type AliasEditor interface {
	Load() (map[string]string, error)
	SetAndSave(name, path, via string) error
	DeleteAndSave(name, via string) (bool, error)
}

type Model struct {
	sessionList sessionList
	sessions    []Session
	// asOf is when the ages the list shows are told as of. A view tells the
	// time by it alone, so drawing again changes nothing.
	asOf time.Time
	// agesAsOf tells that time, nil for the picker's clock: now, itself nil for
	// the wall's.
	agesAsOf func() time.Time
	now      func() time.Time
	catalog  project.Catalog
	// projectIndex is a derived cache: it must be rebuilt whenever catalog
	// changes, so always replace both via setCatalog.
	projectIndex project.Index
	// dirKey reads a folder's key from the disk, off the update loop. dirKeys is
	// those found, and dirsAsked every folder asked after (session_place.go).
	dirKey          func(string) string
	dirKeys         map[string]string
	dirsAsked       map[string]bool
	sessionListMode prefs.SessionListMode
	modePersister   ModePersister
	folds           folds
	foldPersister   FoldPersister
	groupHider      GroupHider
	// sessionBandRows is the height of the notice band the list was last sized
	// under.
	sessionBandRows int
	// pictures is the list as it was drawn before each change that was none of
	// the user's doing, resting until when that has the acting keys do nothing, and
	// restBegan when that began. lastDrawn is the list as it was before what covers it
	// now, nil with nothing over it, and projectsHead the head of the projects as they
	// were last filtered, which is where that filter goes back to, taken away (seen.go).
	pictures     []picture
	resting      time.Time
	restBegan    time.Time
	lastDrawn    *look
	projectsHead lineID
	// readings numbers every read of the sessions and the projects, sessionsRead
	// and projectsRead being the last of each to land; the stamps are what the
	// files each reads stood at then.
	readings                     *readings
	sessionsRead, projectsRead   uint64
	sessionsStamp, projectsStamp string
	// watcher keeps the open list as its sessions are, looking every watchEvery
	// (session_watch.go). watchGen numbers its watches, and stopWatch ends the
	// one under way.
	watcher    SessionWatcher
	watchEvery time.Duration
	watchGen   uint64
	stopWatch  context.CancelFunc
	// colourless is the NO_COLOR carve-out; canvas-dependent surfaces read it
	// rather than re-deriving NO_COLOR. No canvas is painted and detection skips.
	colourless      bool
	selected        string
	sessionLister   SessionLister
	sessionKiller   SessionKiller
	sessionRestorer SessionRestorer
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
	searchDecide func() (Session, error)
	// The gate's own state, not the closure field, is the single-shot guard: a
	// repeated gate message while the decision is out must neither dispatch it
	// again nor dismiss the page ahead of its answer.
	searchDecideInFlight bool
	searchAttached       bool
	searchErr            error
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
	// as the list is first drawn; empty once it has.
	killAsk string
	// sessionSnoozer puts sessions to sleep, and snoozing holds the name of
	// each it is putting to sleep now.
	sessionSnoozer SessionSnoozer
	snoozing       map[string]bool
	// snoozeAsk is the session the snooze key asked to snooze, snoozed as the
	// list is first drawn; empty once it has.
	snoozeAsk string
	// pendingSnooze is the session the snooze prompt asks about, pendingWork what
	// can be told of its work, and snoozeFromInside set while the snooze key asked,
	// whose Esc attaches it again.
	pendingSnooze    Session
	pendingWork      agents.Work
	snoozeFromInside bool
	// takenAsk is the session another terminal took, whose modal opens as the
	// list is first drawn; empty once it has.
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
	// an open of a session the listing found not answering.
	sessionReader SessionReader
	// openGen numbers the opens that wait on a read or on a session brought
	// back, so only the last one asked acts.
	openGen uint64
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

	// The warnings of the bootstrap behind the picker: buffered are the notice
	// band's, handed over by a loading page, and pending those with no band to
	// show them, or that it cut. Both are written at teardown.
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

	// dirRunner finds the project of a session's cwd, for one with no directory
	// recorded, and foundDirs is what it found, by cwd. That is a guess, never
	// written anywhere and never put in Session.Dir: a cwd drifts from where the
	// session was made, and a search must not come to find a session by a path
	// it wasn't found by a moment earlier. Nil finds none.
	dirRunner resolver.CommandRunner
	foundDirs map[string]string
	cwdsAsked map[string]bool

	// flashText empty means no flash. flashGen is bumped on every setFlash so a
	// stale tick from a replaced flash cannot early-clear the current message.
	flashText string
	// flashLabel is the part of it that stands out, empty for none.
	flashLabel string
	flashGen   uint64
	// flashRole is how the flash is drawn: a warning, or what was done.
	flashRole noticeBandRole
	// flashOrigin is the precedence tier: reset by setFlash and stamped only by
	// setThemeFlash, so an unrelated message cannot inherit it.
	flashOrigin flashOrigin
	// openingFlashTicks arms the opening flash's clear in Init, where its tick
	// can first be scheduled.
	openingFlashTicks bool
	// selectedSessions is keyed on Session.Name. Lazily initialised;
	// exitMultiSelect nils it back out.
	multiSelectMode  bool
	selectedSessions map[string]struct{}

	// abortBannerText is why a pre-flight opened nothing, and goneFlagged the
	// sessions it found gone, whose rows say so. Both clear on the next key;
	// survivors stay marked.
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
	// editAliasCursor is the focused element's index within the aliases: chips
	// occupy [0, len-1] and the trailing + add slot is at index len.
	editAliasCursor int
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
	tapPress *tapTarget
	// The wheel gesture under way and the surface it began on (pointer.go).
	wheel wheelGesture

	// A non-blanking overlay, unlike the modals above. While closed, the composed
	// frame is byte-identical to a model with no panel at all.
	themePanel themePanel

	// Outlives themePanel, which is why the two are separate structs.
	themeState themeState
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
		home:     resolver.ProcessHome(),
		dirKey:   project.CanonicalDirKey,
		readings: &readings{},
	}
	for _, opt := range opts {
		opt(&m)
	}
	m.setCatalog(project.Catalog{})
	m.rebuildSessionList()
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
	if m.searchForm && m.searchTerm != "" {
		m.sessionList.filter = containing(m.searchTerm)
	}
	if m.searchForm && m.searchTerm == "" {
		// A term-less form opens on the filter's box, whose every key is typed.
		m.sessionList.filterTo("", list.Filtering)
	}
	m.wheel.startLost()
	return m
}

func NewModelWithSessions(sessions []Session) Model {
	m := Model{
		sessions:    sessions,
		listed:      true,
		sessionList: newSessionList(nil),
		projectList: newProjectList(),
		readings:    &readings{},
		activePage:  PageSessions,
		// Seeded as New does: a zero Theme renders silently colourless. The
		// zero-value gate is already resolved, so this model paints immediately.
		themeState: themeState{active: defaultDarkTheme()},
	}
	m.asOf = m.agesTime()
	m.rebuildSessionList()
	m.applySessionListSize()
	m.applyProjectListSize(m.contentWidth(), m.contentHeight())
	m.wheel.startLost()
	return m
}

func (m Model) Init() tea.Cmd {
	// Issued regardless of the nomination's shape — a constant skips the gate,
	// never the query — because the exit-time background restore and the
	// mid-session constant → adaptive conversion both need the reply in hand.
	requestBg := tea.Cmd(tea.RequestBackgroundColor)

	// Races the OSC 11 query so a non-responding terminal still resolves. Nil for
	// an already-resolved gate, which is harmless in Batch.
	detectTimeout := m.themeState.gate.timeoutCmd()

	cmds := []tea.Cmd{requestBg, detectTimeout, m.pruneProjects()}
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

// Update takes in msg, then settles the list under what it brought: a notice
// band come or gone, and a list changed under a user who asked for none of it.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	was := m.look()
	next, cmd := m.update(msg)
	next.fitSessionBand()
	next.noteChange(was, msg)
	return next, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.route(msg)
	return next.(Model), cmd
}

// usersOwn reports whether msg is the user's doing.
func usersOwn(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
		return true
	}
	return false
}

func (m Model) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// agesTime is the time ages are given as of when the list next changes.
func (m Model) agesTime() time.Time {
	if m.agesAsOf != nil {
		return m.agesAsOf()
	}
	return m.clock()
}

func (m Model) route(msg tea.Msg) (model tea.Model, cmd tea.Cmd) {
	m.noteRowSeen()
	msg = keypadEnterAsReturn(msg)
	if wsm, ok := msg.(tea.WindowSizeMsg); ok {
		m.termWidth = wsm.Width
		m.termHeight = wsm.Height
		// Lists size to the inset content region, not the full terminal, so
		// the composed view fits inside the global gutter.
		m.applySessionListSize()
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
		// of rows a re-list has since replaced.
		return m, nil
	case SessionsMsg:
		return m.applySessionsMsg(msg)
	case watchedMsg:
		return m.landWatched(msg)
	case placesFoundMsg:
		cmd := m.takeInPlaces(msg)
		return m, cmd
	case dirKeysMsg:
		cmd := m.takeInKeys(msg)
		return m, cmd
	case openReadMsg:
		return m.landOpenRead(msg)
	case takenWatchTickMsg:
		return m, m.readTaken(msg)
	case takenReadMsg:
		cmd := m.applyTakenRead(msg)
		return m, cmd
	case snoozedMsg:
		return m.landSnoozed(msg)
	case broughtBackMsg:
		return m.landBroughtBack(msg)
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
			m.bufferedWarnings = msg.Warnings
		} else if m.commandPending {
			// No loading gate to hand these to, and this page's band is the
			// pending-command banner's, so the teardown write is the route.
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
		if !m.opensAtOnce(msg.Session) {
			// Why it can't be opened flashes on the list, where it can be read.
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
			return m.openBurstTrigger()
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
	// modal, or snoozes the snooze key's session, or finds its session gone, a
	// key would act on rows the user hasn't seen, Enter on the wrong one: typed
	// ahead, it is dropped.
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
