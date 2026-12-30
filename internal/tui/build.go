package tui

import (
	"log/slog"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
)

// Deps is the seam set Build assembles a Model from. Optional seams are
// nil-tolerant — a nil field leaves that capability unwired; Lister is required.
type Deps struct {
	Lister SessionLister

	Killer SessionKiller
	// Restorer brings an asleep session back as it is opened. Nil opens one as
	// a running session is.
	Restorer SessionRestorer
	Labeller SessionLabeller
	Creator  SessionCreator
	// Agents are those the new-session card starts, in the order it lists them.
	Agents []config.Agent
	// CreateFatal is the fatal a mint's failure is, nil for one that is none
	// and so flashes. Nil maps none.
	CreateFatal func(error) error

	ProjectStore  ProjectStore
	ProjectEditor ProjectEditor
	AliasEditor   AliasEditor
	History       HistoryReader
	// Transcripts reads what was saved for an asleep session, which its preview
	// shows. Nil leaves it nothing to preview.
	Transcripts TranscriptReader
	// PreviewRefresh is how long an open preview shows a body before it reads
	// its session again, so it shows the session live; zero reads it once.
	PreviewRefresh time.Duration
	// PreviewOpen is whether the preview was left open beside the list, and
	// PreviewPersister keeps whether it is since. Nil keeps it for this picker
	// alone.
	PreviewOpen      bool
	PreviewPersister PreviewPersister
	// DirRunner finds the project of a session's cwd, for a session with no
	// recorded directory.
	DirRunner resolver.CommandRunner
	// DirKey reduces a directory to the key sessions are matched to projects
	// by. Nil takes project.CanonicalDirKey, which resolves symlinks on disk; a
	// capture pins one that reads nothing.
	DirKey func(string) string
	// Folders reads the disk for the new-session card. Without it, the card offers
	// only the folders Portal knows of.
	Folders       FolderReader
	ModePersister ModePersister
	// Folds is what the list opens folded, and FoldPersister keeps what is
	// folded since. Nil keeps it for this picker alone.
	Folds         prefs.Folds
	FoldPersister FoldPersister
	// GroupEditor changes the groups; without one, none can be.
	GroupEditor GroupEditor
	// StopKeeper tells what ran until the sessions last stopped. Nil tells of no
	// stop.
	StopKeeper StopKeeper
	// Watcher keeps the open list as its sessions are, looking every
	// WatchEvery. Nil, or a zero WatchEvery, leaves it as its last listing.
	Watcher    SessionWatcher
	WatchEvery time.Duration
	// AgesAsOf tells the time the rows' ages are given as of, nil for the
	// picker's clock; a capture pins it, so no frame tells the time.
	AgesAsOf       func() time.Time
	ThemePersister ThemePersister
	ThemeSource    ThemeSource
	Detector       TerminalDetector
	Resolve        spawn.AdapterResolver

	// The picker burst reuses Resolve above rather than taking a second resolver.
	// Presence asks a marked session whether it is there to open.
	Presence    func(string) spawn.Presence
	AckChannel  spawn.AckChannelFull
	SpawnExe    spawn.ExecutableResolver
	SpawnEnv    spawn.WindowEnv
	SpawnLogger *slog.Logger
	// Failures are why what was asked of a picker before it didn't happen, each to be
	// told.
	Failures []error
	// Unfinished is what the picker before this one was still doing to sessions.
	Unfinished Unfinished
	// Left is the session this terminal has just left: the picker opens with the
	// highlight on it, where the list has it.
	Left string
	// KillAsk is the session the kill key asked to kill from inside it: the
	// picker opens on its kill prompt once its row is listed, whose Esc
	// attaches it again. Keys typed before then are dropped.
	KillAsk string
	// AskedKiller kills on y at the prompt KillAsk opens; without one, no
	// prompt opens.
	AskedKiller SessionKiller
	// Snoozer puts sessions to sleep; without one, none can be.
	Snoozer SessionSnoozer
	// SnoozeAsk is what a snooze key asked for from inside a session: the picker
	// snoozes it, as z does, once its row is listed. Keys typed before then are
	// dropped.
	SnoozeAsk SnoozeAsk
	// Signpost is the session that left this terminal with nobody here asking it to:
	// the picker opens on the screen that says where it is once its row is listed,
	// whose Enter opens it here. Keys typed before then are dropped.
	Signpost Signpost
	// SignpostReader reads what becomes of that session, every SignpostEvery while
	// the screen is up. Nil, or a zero SignpostEvery, reads nothing.
	SignpostReader SignpostReader
	SignpostEvery  time.Duration
	// SessionReader reads one session as the picker shows it: an open of a session
	// the listing found not answering reads it again before refusing it. Nil refuses
	// such an open on the listing's word.
	SessionReader SessionReader

	CWD string
	// Home is the home directory session directories are abbreviated against.
	// Empty takes the process's, which New resolves once; a capture pins one so
	// no frame reads $HOME.
	Home        string
	InitialMode prefs.SessionListMode
	Theme       theme.Nomination
	// ThemeKeys are config.json's keys as read — post-translation, with no
	// defaults substituted (the zero value is the shipped adaptive pair). A
	// snapshot: re-reading config.json would import another instance's commit.
	ThemeKeys theme.RawKeys

	// Search nil means the picker was not reached by a search form.
	Search *SearchForm

	// InitialFilter is what the picker opens finding or, with a Command to run, with
	// typed in its new-session card.
	InitialFilter string
	Command       []string
	// CurrentSession is the session the picker runs inside, empty outside one.
	CurrentSession string
	// ProgressReceiver is the bootstrap running behind the picker: non-nil
	// opens it on its loading page, which the bootstrap's events dismiss.
	ProgressReceiver tea.Cmd
	// NoColor is read by the cmd layer so internal/tui stays env-free.
	NoColor bool

	Capture CaptureSeeds
}

// SearchForm is the term a session search opened the picker with. It declares
// the session domain, so it lands on the list whatever the term matches.
type SearchForm struct {
	Term string
	// Decide classifies the search against the session list at the point that
	// list can answer for it. A session named is the one to attach, brought back
	// first when it is asleep, the zero Session opens the picker, and a non-nil
	// error is a failed session-list read. Nil leaves the classification
	// unwired.
	Decide func() (Session, error)
}

// CaptureSeeds declares first-frame state a one-shot fixture render cannot
// reach by keypress or async lifecycle. Every field is a no-op at its zero
// value. Seeds declare state, never text, so a fixture cannot put a
// paraphrase on a captured frame.
type CaptureSeeds struct {
	Flash       string
	MultiSelect []string
	Cursor      string
	// ThemeCursor is placement only — it applies no theme, so the palette
	// stays the one the nomination carries.
	ThemeCursor       string
	ThemeCommitFailed bool
	Detection         *spawn.Identity
	GoneFlagged       []string
	// BurstOpening is (done, total).
	BurstOpening [2]int
	// Opening is the session whose open is taking long.
	Opening string
	// Still holds the marks that spin on their first frame, so what is drawn is the
	// same however long it took.
	Still bool
	// StartupWarnings are those a bootstrap behind the loading page left.
	StartupWarnings []BootstrapWarning
}

func Build(deps Deps) Model {
	opts := []Option{
		WithKiller(deps.Killer),
		WithSessionRestorer(deps.Restorer),
		WithAskedKiller(deps.AskedKiller),
		WithSessionSnoozer(deps.Snoozer),
		WithLabeller(deps.Labeller),
		WithProjectStore(deps.ProjectStore),
		WithSessionCreator(deps.Creator),
		WithAgents(deps.Agents),
		WithCreateFatal(deps.CreateFatal),
		WithCWD(deps.CWD),
	}
	if deps.AgesAsOf != nil {
		opts = append(opts, WithAgesAsOf(deps.AgesAsOf))
	}
	if deps.GroupEditor != nil {
		opts = append(opts, WithGroupEditor(deps.GroupEditor))
	}
	if deps.StopKeeper != nil {
		opts = append(opts, WithStopKeeper(deps.StopKeeper))
	}
	if deps.Watcher != nil {
		opts = append(opts, WithSessionWatcher(deps.Watcher, deps.WatchEvery))
	}
	if deps.FoldPersister != nil {
		opts = append(opts, WithFoldPersister(deps.FoldPersister))
	}
	opts = append(opts, WithFolds(deps.Folds))
	if deps.Home != "" {
		opts = append(opts, WithHome(deps.Home))
	}
	if deps.ProgressReceiver != nil {
		opts = append(opts, WithBootstrapping(deps.ProgressReceiver))
	}
	if deps.ProjectEditor != nil {
		opts = append(opts, WithProjectEditor(deps.ProjectEditor))
	}
	if deps.AliasEditor != nil {
		opts = append(opts, WithAliasEditor(deps.AliasEditor))
	}
	if deps.History != nil {
		opts = append(opts, WithHistory(deps.History), WithPreviewRefresh(deps.PreviewRefresh), WithPreviewOpen(deps.PreviewOpen))
	}
	if deps.PreviewPersister != nil {
		opts = append(opts, WithPreviewPersister(deps.PreviewPersister))
	}
	if deps.Transcripts != nil {
		opts = append(opts, WithTranscripts(deps.Transcripts))
	}
	if deps.DirRunner != nil {
		opts = append(opts, WithDirRunner(deps.DirRunner))
	}
	if deps.DirKey != nil {
		opts = append(opts, WithDirKey(deps.DirKey))
	}
	if deps.Folders != nil {
		opts = append(opts, WithFolderReader(deps.Folders))
	}
	if deps.Search != nil {
		opts = append(opts, WithSearchForm(deps.Search.Term), WithSearchDecision(deps.Search.Decide))
	}
	opts = append(opts, WithInitialMode(deps.InitialMode))
	opts = append(opts, WithThemeNomination(deps.Theme))
	opts = append(opts, WithColourless(deps.NoColor))
	if deps.ModePersister != nil {
		opts = append(opts, WithModePersister(deps.ModePersister))
	}
	if deps.ThemePersister != nil {
		opts = append(opts, WithThemePersister(deps.ThemePersister))
	}
	opts = append(opts, WithThemeKeys(deps.ThemeKeys))
	if deps.ThemeSource != nil {
		opts = append(opts, WithThemeSource(deps.ThemeSource))
	}
	opts = append(opts, WithTerminalDetector(deps.Detector))
	opts = append(opts, WithResolve(deps.Resolve))

	opts = append(opts, WithPresence(deps.Presence))
	opts = append(opts, WithAckChannel(deps.AckChannel))
	opts = append(opts, WithSpawnExe(deps.SpawnExe))
	opts = append(opts, WithSpawnEnv(deps.SpawnEnv))
	opts = append(opts, WithSpawnLogger(deps.SpawnLogger))
	opts = append(opts, WithFailures(deps.Failures))
	opts = append(opts, WithLeft(deps.Left))
	opts = append(opts, WithUnfinished(deps.Unfinished))
	opts = append(opts, WithKillAsk(deps.KillAsk))
	opts = append(opts, WithSnoozeAsk(deps.SnoozeAsk))
	opts = append(opts, WithSignpost(deps.Signpost))
	opts = append(opts, WithSessionReader(deps.SessionReader))
	opts = append(opts, WithSignpostWatch(deps.SignpostReader, deps.SignpostEvery))

	// Capture seeds must apply as Options — before armAppearanceDetection and
	// the first WindowSizeMsg resync reserve the band row.
	opts = append(opts, WithInitialFlash(deps.Capture.Flash))

	opts = append(opts, WithInitialMultiSelect(deps.Capture.MultiSelect))
	opts = append(opts, WithInitialCursor(deps.Capture.Cursor))
	opts = append(opts, WithInitialThemeCursor(deps.Capture.ThemeCursor))
	opts = append(opts, WithInitialThemeCommitFailed(deps.Capture.ThemeCommitFailed))

	opts = append(opts, WithInitialDetection(deps.Capture.Detection))
	opts = append(opts, WithInitialGoneFlagged(deps.Capture.GoneFlagged))
	opts = append(opts, WithInitialOpening(deps.Capture.Opening))
	opts = append(opts, WithInitialBurstOpening(deps.Capture.BurstOpening[0], deps.Capture.BurstOpening[1]))
	opts = append(opts, WithInitialStartupWarnings(deps.Capture.StartupWarnings))
	opts = append(opts, WithStillMarks(deps.Capture.Still))

	m := New(deps.Lister, opts...)
	switch {
	case len(deps.Command) > 0:
		m = m.WithCommand(deps.Command, deps.InitialFilter)
	case deps.Search == nil && deps.InitialFilter != "":
		m = m.WithInitialFilter(deps.InitialFilter)
	}
	if deps.CurrentSession != "" {
		m = m.WithCurrentSession(deps.CurrentSession)
	}
	m.armAppearanceDetection()
	return m
}
