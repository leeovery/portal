package capture

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
)

// Placeholder cause — only the UserMessage renders, so it is never classified.
var errFixtureFatal = errors.New("permission denied")

type Fixture struct {
	name string
	// The render size the fixture requires, per dimension, where its frame IS a
	// geometry rather than content at whatever size the caller has. Zero takes
	// the caller's.
	width, height int
	// The terminal its golden frame is kept at, per dimension, where the screen
	// is designed for one other than the harness's. Zero takes harnessSize's.
	frame Size

	Lister *fakeLister

	projectStore  *fakeProjectStore
	projectEditor tui.ProjectEditor
	aliasEditor   tui.AliasEditor
	folders       fakeFolders
	// cwd is the folder the picker was run from, empty for the home directory.
	cwd         string
	initialMode prefs.SessionListMode
	folds       prefs.Folds
	// stop is the sessions' last stop, which the list tells of until it's
	// answered.
	stop tui.Stop
	// asOf is when it's drawn, fixtureNow unless it says another time.
	asOf time.Time
	// search non-nil opens the picker as a session search did, with the term
	// committed as the list's filter.
	search *tui.SearchForm
	// currentSession is the session the picker is opened from inside, empty outside one.
	currentSession string
	// killAsk opens the picker as the kill key does from inside the session it
	// names, killing it.
	killAsk string
	// ends is what ending each session it names would cut short, which a snooze or a kill
	// asks about first.
	ends map[string]agents.Work
	// signpost opens the picker as an attach whose session went elsewhere, or was snoozed
	// from inside, does: on the screen saying where.
	signpost           tui.Signpost
	initialMultiSelect []string
	initialCursor      string
	// themes is the themes directory as the themes card finds it, nil leaving t with
	// nothing to open, and themeKeys what is picked.
	themes    *theme.Enumeration
	themeKeys theme.RawKeys
	// terminal is the mode a picker is in that has somewhere to save a theme, so one
	// with none picked asks for it. Nil saves none and asks for none.
	terminal           *theme.Member
	initialDetection   *spawn.Identity
	initialGoneFlagged []string
	// The in-burst Opening band as (done, total).
	initialBurstOpening [2]int
	// initialOpening is the session whose open is taking long.
	initialOpening string
	initialFlash   string
	// failures are why what was asked of a picker before didn't happen.
	failures []error
	// startupWarnings are what a bootstrap behind the loading page left.
	startupWarnings []tui.BootstrapWarning
	command         []string
	// agents are those config.json lists, for the new-session card to start.
	agents      []config.Agent
	history     string
	historyFile string
	// transcripts are what was saved for a session, by its name, which an
	// asleep session's preview shows, there being no History of it.
	transcripts map[string]string
	// previewOpen has the preview left open beside the list by a picker before.
	previewOpen   bool
	loadingEvents []tui.BootstrapProgressMsg
	fatalEvent    tui.BootstrapFatalMsg
	// Tapes are scaffolding and do not live in the repository, so the post-load
	// key script is declared here.
	captureKeys []tea.KeyPressMsg
	// landsLastKeyRead runs the last capture key's command and delivers what it
	// returns, as a running program would: the preview's body arrives that way.
	// It delivers only that command's own message, not any it leads to.
	landsLastKeyRead bool
	// landsEveryRead delivers what each capture key leads to, to the end, before the
	// next: what a card asks of the disk. Only for keys that lead to no timer.
	landsEveryRead bool
	noColor        bool
}

// Deps hands the palette to two seams that must agree — the constant nomination
// and the faked ThemeSource — or the themes card's open repaints the frame off
// `--theme`.
func (f *Fixture) Deps(th theme.Theme) tui.Deps {
	// The picker's own, so a session a drawing snoozes is awake in the next.
	lister := &fakeLister{sessions: slices.Clone(f.Lister.sessions)}
	store := f.projectStore.clone()
	deps := tui.Deps{
		Theme:         theme.ConstantNomination(th),
		ThemeKeys:     f.themeKeys,
		ThemeSource:   f.themeSource(th),
		Lister:        lister,
		Killer:        fakeKiller{lister: lister},
		Snoozer:       fakeSnoozer{lister: lister, ends: f.ends},
		Labeller:      fakeLabeller{},
		Creator:       fakeCreator{},
		Agents:        f.agents,
		ProjectStore:  store,
		GroupEditor:   store,
		StopKeeper:    &fakeStopKeeper{stop: f.stop},
		AgesAsOf:      func() time.Time { return cmp.Or(f.asOf, fixtureNow) },
		Folds:         f.folds,
		ProjectEditor: f.projectEditor,
		AliasEditor:   f.aliasEditor,
		Folders:       f.folders,
		History:       fakeHistory{content: f.history, file: f.historyFile, asleep: f.Lister.notRunning()},
		Transcripts:   f.transcriptReader(),
		PreviewOpen:   f.previewOpen,
		// DirRunner stays nil, so the git fallback resolves nothing and a
		// fixture session carrying no recorded directory groups into the
		// sessions in no group; ModePersister and FoldPersister stay nil, so an order or
		// a fold is kept nowhere.
		// A fixture's paths are made up, so they match by their text: resolving
		// one on disk stats /home, an automount on macOS, at every build.
		DirKey:         filepath.Clean,
		InitialMode:    f.initialMode,
		Search:         f.search,
		CurrentSession: f.currentSession,
		SessionAsk:     tui.SessionAsk{Session: f.killAsk, Kill: true},
		Signpost:       f.signpost,
		Failures:       f.failures,
		Command:        f.command,
		CWD:            cmp.Or(f.cwd, fixtureHome),
		Home:           fixtureHome,
		NoColor:        f.noColor,
		Capture: tui.CaptureSeeds{
			Terminal:        f.terminal,
			MultiSelect:     f.initialMultiSelect,
			Cursor:          f.initialCursor,
			Detection:       f.initialDetection,
			GoneFlagged:     f.initialGoneFlagged,
			BurstOpening:    f.initialBurstOpening,
			Opening:         f.initialOpening,
			Flash:           f.initialFlash,
			StartupWarnings: f.startupWarnings,
		},
		ProgressReceiver: loadingReceiverOrNil(f.loadingEvents, f.fatalEvent),
	}
	if f.terminal != nil {
		deps.ThemePersister = refusingThemePersister{f.themeKeys}
	}
	return deps
}

// Nil when the fixture declares no themes — a nil source makes `t` a silent no-op.
func (f *Fixture) themeSource(th theme.Theme) tui.ThemeSource {
	if f.themes == nil {
		return nil
	}
	return fakeThemeSource{palette: th, enumeration: *f.themes}
}

// Nil rather than a reader of nothing: Build wires any non-nil one.
func (f *Fixture) transcriptReader() tui.TranscriptReader {
	if f.transcripts == nil {
		return nil
	}
	return fakeTranscripts{transcripts: f.transcripts}
}

func loadingReceiverOrNil(events []tui.BootstrapProgressMsg, fatal tui.BootstrapFatalMsg) tea.Cmd {
	if fatal.FailedStep > 0 {
		return loadingFatalReceiver(events, fatal)
	}
	if len(events) == 0 {
		return nil
	}
	return loadingProgressReceiver(events)
}

func (f *Fixture) Name() string { return f.name }

// fixtureBuilders is the registry: both lookups derive from it, and each builder
// names its own fixture, so a builder's name cannot be reachable by one lookup
// and absent from the other.
func fixtureBuilders() []func() *Fixture {
	return append([]func() *Fixture{
		sessionsByStateFixture,
		sessionsByStatePhoneFixture,
		sessionsByStateWideFixture,
		sessionsByStateNarrowFixture,
		sessionsByStateColourlessFixture,
		sessionsScrolledFixture,
		sessionsAllFixture,
		sessionsAllPhoneFixture,
		sessionsByStateFoldedFixture,
		sessionsMostRecentFixture,
		sessionsByGroupFixture,
		sessionsByGroupFoldedFixture,
		sessionsByGroupHiddenFixture,
		sessionsByGroupHiddenOpenFixture,
		sessionsOnAHeadingFixture,
		sessionsOnTheAsleepFixture,
		sessionsOneGroupFixture,
		sessionsOneGroupEmptyFixture,
		sessionsPickNotShownFixture,
		sessionsFewFixture,
		sessionsInsideFixture,
		sessionsLabelledFixture,
		sessionsEmptyFixture,
		sessionsInlineFlashFixture,
		sessionsStartupWarningsFixture,
		sessionsRenameRefusedLabelFixture,
		sessionsHelpFixture,
		sessionsFilteringFixture,
		sessionsNoMatchesFixture,
		sessionsFindingFixture,
		sessionsFindingPhoneFixture,
		sessionsFindingNothingFixture,
		sessionsFindingScatteredFixture,
		sessionsFindingFolderFixture,
		sessionsFoundColourlessFixture,
		sessionsFoundFixture,
		sessionsFoundPhoneFixture,
		sessionsFoundLastKilledFixture,
		sessionsRestartedFixture,
		sessionsRestartedByGroupPhoneFixture,
		sessionsRunningFixture,
		sessionsRunningMostRecentFixture,
		sessionsKillConfirmFixture,
		sessionsKillAskFixture,
		sessionsSnoozeAskFixture,
		sessionsSnoozeAskUntoldFixture,
		sessionsSnoozeAskRunningFixture,
		sessionsSnoozeAskSuspendedFixture,
		sessionsSnoozeAskUnknownFixture,
		sessionsSnoozedFixture,
		sessionsTakenFixture,
		sessionsTakenEndedFixture,
		sessionsSnoozingFixture,
		sessionsSnoozingFailedFixture,
		sessionsSnoozedElsewhereFixture,
		sessionsSnoozedElsewhereOpeningFixture,
		sessionsSnoozedElsewhereStillAsleepFixture,
		sessionsKilledElsewhereFixture,
		sessionsInBackgroundFixture,
		sessionsMultiSelectActiveFixture,
		sessionsUnsupportedTerminalFixture,
		sessionsPickingRemoteFixture,
		sessionsPickingRemoteRefusedFixture,
		sessionsPickedAsleepFixture,
		sessionsSnoozeSeveralFixture,
		sessionsKillSeveralFixture,
		sessionsKillSeveralLongFixture,
		sessionsKilledFixture,
		sessionsKilledOpenFixture,
		sessionsKilledAllFixture,
		sessionsKilledNarrowFixture,
		sessionsKilledAloneFixture,
		sessionsKilledDeleteFixture,
		sessionsKilledJustNowFixture,
		sessionsUnsupportedNullFixture,
		sessionsMultiSelectPreflightAbortFixture,
		sessionsBurstOpeningFixture,
		sessionsOpeningFixture,
		sessionsNoGroupsSignpostFixture,
		sessionsSearchResultsFixture,
		sessionsSearchHomeFixture,
		sessionsNotAnsweringFixture,
		sessionsNotAnsweringByGroupFixture,
		newSessionFixture,
		newSessionPhoneFixture,
		newSessionNarrowFixture,
		newSessionTypingFixture,
		newSessionPathFixture,
		newSessionNoMatchFixture,
		newSessionNoProjectsFixture,
		newSessionUnreadableFixture,
		newSessionCommandFixture,
		newSessionColourlessFixture,
		newSessionAgentFixture,
		newSessionAgentPhoneFixture,
		newSessionAgentColourlessFixture,
		newSessionAgentsFixture,
		newSessionAgentsPhoneFixture,
		agentPickFixture,
		agentPickPhoneFixture,
		agentPickNarrowFixture,
		projectCardFixture,
		projectCardNameFixture,
		projectCardRefusedFixture,
		projectCardColourlessFixture,
		projectRemoveFixture,
		groupsFixture,
		groupsPhoneFixture,
		groupsNarrowFixture,
		groupsColourlessFixture,
		groupsHiddenFixture,
		groupsNoneFixture,
		groupsManyFixture,
		groupDeleteFixture,
		groupDeleteLongFixture,
		groupCardFixture,
		groupCardColourlessFixture,
		groupCardFoldersFixture,
		groupNewFixture,
		groupNamingFixture,
		linkFolderFixture,
		linkFolderNarrowFixture,
		linkFolderElsewhereFixture,
		themesPairFixture,
		themesPairPhoneFixture,
		themesPairNarrowFixture,
		themesFixedFixture,
		themesFixedPhoneFixture,
		themesFixedNarrowFixture,
		themesUnusableFixture,
		themesUnusablePhoneFixture,
		themesUnusableNarrowFixture,
		themesUnreadableFixture,
		themesLongFixture,
		themesRefusedFixture,
		themesFirstFixture,
		themesFirstPhoneFixture,
		themesFirstNarrowFixture,
		themesMissingFixture,
		themesMissingPhoneFixture,
		themesMissingNarrowFixture,
		previewScreenFixture,
		previewLongScrollbackFixture,
		previewZmxHistoryFixture,
		previewAsleepTranscriptFixture,
		previewAsleepScreenFixture,
		previewAsleepNothingSavedFixture,
		loadingScreenFixture,
		loadingErrorFixture,
	}, previewFixtures()...)
}

func FixtureByName(name string) (*Fixture, error) {
	for _, build := range fixtureBuilders() {
		if fx := build(); fx.Name() == name {
			return fx, nil
		}
	}
	return nil, unknownFixture(name)
}

func unknownFixture(name string) error {
	return fmt.Errorf("unknown fixture %q (available: %s)", name, strings.Join(FixtureNames(), ", "))
}

// FixtureNames includes the standalone names too, which are tea.Models of
// their own rather than a *Fixture. StandaloneNames() is the set FixtureByName
// does not resolve.
func FixtureNames() []string {
	builders := fixtureBuilders()
	standalone := StandaloneNames()
	names := make([]string, 0, len(builders)+len(standalone))
	for _, build := range builders {
		names = append(names, build().Name())
	}
	names = append(names, standalone...)
	slices.Sort(names)
	return names
}

// A dozen sessions, which fit most terminals with nothing to scroll to. Each has
// a recorded Dir, so none needs the git fallback the harness leaves unwired.
func sessionsFewFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "orchard-pipeline-code-based", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "orchard-pipeline-codify", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "kiln-relayx-explore", Dir: "/home/user/code/kiln"},
		{Name: "lumen webhooks and watchers", Dir: "/home/user/code/lumen"},
		{Name: "tessera-proxy-Vb3kQw", Dir: "/home/user/code/tessera"},
		{Name: "atelier-web-m4TzpD", Dir: "/home/user/code/atelier"},
		{Name: "lumen-sync-engine", Dir: "/home/user/code/lumen"},
		{Name: "kiln-aws-migration", Dir: "/home/user/code/kiln"},
		{Name: "relay-v1-api-Hq7wNe", Dir: "/home/user/code/relay"},
		{Name: "relayx-3RJDWA", Dir: "/home/user/code/relayx"},
		{Name: "loom-p84cXa", Dir: "/home/user/code/loom"},
		{Name: "quill-Ue9fLr", Dir: "/home/user/code/quill"},
	}

	return &Fixture{
		name:         "sessions-few",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: nil},
		initialMode:  prefs.ModeByState,
	}
}

// The picker opened from inside a session, which the list leaves out and the top names.
func sessionsInsideFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name, fx.currentSession = "sessions-inside", "quill-Ue9fLr"
	return fx
}

func sessionsEmptyFixture() *Fixture {
	return &Fixture{
		name:         "sessions-empty",
		Lister:       &fakeLister{sessions: nil},
		projectStore: &fakeProjectStore{projects: nil},
		initialMode:  prefs.ModeByState,
	}
}

// Sessions some of which are labelled, two of them alike.
func sessionsLabelledFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "orchard-pipeline-Vb3kQw", Label: "release checklist", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "orchard-pipeline-codify", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "orchard-pipeline-Hq7wNe", Label: "api · user search", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "kiln-m4TzpD", Label: "spike", Dir: "/home/user/code/kiln"},
		{Name: "kiln-3RJDWA", Label: "spike", Dir: "/home/user/code/kiln"},
		{Name: "kiln-aws-migration", Dir: "/home/user/code/kiln"},
		{Name: "scratch-p84cXa", Label: "notes on the outage", Dir: "/home/user/code/untracked-scratch"},
		{Name: "scratch-Ue9fLr", Dir: "/home/user/code/untracked-scratch"},
	}

	projects := []project.Project{
		{Path: "/home/user/code/orchard-pipeline", Name: "orchard-pipeline"},
		{Path: "/home/user/code/kiln", Name: "kiln"},
	}

	return &Fixture{
		name:         "sessions-labelled",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: projects},
		initialMode:  prefs.ModeByState,
	}
}

func sessionsInlineFlashFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "kiln-relayx-explore", Dir: "/home/user/code/kiln"},
		{Name: "orchard-pipeline-codify", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "relayx-3RJDWA", Dir: "/home/user/code/relayx"},
		{Name: "tessera-proxy-Vb3kQw", Dir: "/home/user/code/tessera"},
	}

	return &Fixture{
		name:         "sessions-inline-flash",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: nil},
		initialMode:  prefs.ModeByState,
		initialFlash: "quill-Ue9fLr closed externally — list updated",
	}
}

// The refusal is typed, never seeded: the keys open the real rename modal and
// add a zero-width space, a format character the text input keeps, so the band
// carries the index's own refusal rather than a copy this file could drift from.
func sessionsRenameRefusedLabelFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-rename-refused-label"
	fx.captureKeys = []tea.KeyPressMsg{keyRune('r'), keyRune('\u200b'), keyEnter()}
	fx.landsLastKeyRead = true
	return fx
}

func sessionsHelpFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-help"
	fx.captureKeys = []tea.KeyPressMsg{keyRune('?')}
	return fx
}

// The term is typed, not committed: the frame is the filter input still taking
// keys, with the rows it has narrowed to beneath.
func sessionsFilteringFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-filtering"
	fx.captureKeys = finding(sessionsFilteringTerm)
	return fx
}

// Matches the three relay sessions, one of them mid-name, and nothing else of
// the fixture's.
const sessionsFilteringTerm = "relay"

// A filter nothing matches, too long for the list beside an open preview, whose
// width all that stands in for the rows keeps to.
func sessionsNoMatchesFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.frame, fx.previewOpen = "sessions-no-matches", tabletSize, true
	fx.captureKeys = slices.Concat([]tea.KeyPressMsg{keyRune('/')}, keysTyping("something nobody has called anything yet, long as this one gets"))
	return fx
}

func keysTyping(s string) []tea.KeyPressMsg {
	keys := make([]tea.KeyPressMsg, 0, len(s))
	for _, r := range s {
		keys = append(keys, keyRune(r))
	}
	return keys
}

// The question k asks before it stops an agent at work, over a labelled row, so the
// frame shows which of the session's names it asks about.
func sessionsKillConfirmFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-kill-confirm"
	fx.initialCursor = "orchard-pipeline-Hq7wNe"
	fx.ends = map[string]agents.Work{"orchard-pipeline-Hq7wNe": agents.AtWork}
	fx.captureKeys = []tea.KeyPressMsg{keyRune('k')}
	return fx
}

// The same question as the kill key asks it from inside a session.
func sessionsKillAskFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-kill-ask"
	fx.killAsk = "orchard-pipeline-Hq7wNe"
	fx.ends = map[string]agents.Work{fx.killAsk: agents.AtWork}
	return fx
}

// The question z asks before it stops an agent at work, over a labelled row, so
// the frame shows which of the session's names it asks about.
func sessionsSnoozeAskFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-snooze-ask"
	fx.initialCursor = "orchard-pipeline-Hq7wNe"
	fx.ends = map[string]agents.Work{"orchard-pipeline-Hq7wNe": agents.AtWork}
	fx.captureKeys = []tea.KeyPressMsg{keyRune('z')}
	return fx
}

// The same question of a session that didn't answer, whose agent may be at work
// for all Portal can tell.
func sessionsSnoozeAskUntoldFixture() *Fixture {
	fx := sessionsNotAnsweringFixture()
	fx.name = "sessions-snooze-ask-untold"
	fx.initialCursor = "quill-Ue9fLr"
	fx.captureKeys = []tea.KeyPressMsg{keyRune('z')}
	return fx
}

// The same question of a program Portal hears nothing from.
func sessionsSnoozeAskRunningFixture() *Fixture {
	fx := sessionsRunningFixture()
	fx.name = "sessions-snooze-ask-running"
	fx.captureKeys = []tea.KeyPressMsg{keyRune('z')}
	return fx
}

// The same question of a program suspended, its session at a prompt.
func sessionsSnoozeAskSuspendedFixture() *Fixture {
	return snoozeAskOfShell("sessions-snooze-ask-suspended", agents.Runs(foreground.Job{Name: "vim", Suspended: true}))
}

// The same question where nothing can tell what runs, as of top, or under sudo.
func sessionsSnoozeAskUnknownFixture() *Fixture {
	return snoozeAskOfShell("sessions-snooze-ask-unknown", agents.RunsUntold)
}

// snoozeAskOfShell is the fixture name, z pressed on a session shown as a shell
// whose snooze would cut ends short.
func snoozeAskOfShell(name string, ends agents.Work) *Fixture {
	fx := sessionsRunningFixture()
	fx.name, fx.initialCursor = name, "tidy the shell setup"
	fx.ends = map[string]agents.Work{fx.initialCursor: ends}
	fx.captureKeys = []tea.KeyPressMsg{keyRune('z')}
	return fx
}

// The screen an attach another terminal took lands on, naming the session by
// its label and saying where it went.
func sessionsTakenFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-taken"
	fx.signpost = tui.Signpost{Session: "orchard-pipeline-Hq7wNe", By: "SSH from 192.0.2.20"}
	return fx
}

// The taken screen once its session has ended while taken: saying so and
// where it had gone, offering the picker or the shell.
func sessionsTakenEndedFixture() *Fixture {
	fx := sessionsTakenFixture()
	fx.name = "sessions-taken-ended"
	fx.signpost.Where = tui.Ended
	return fx
}

// The screen the snooze key lands on from inside the session, which a one-shot render
// can't wait for the snooze to end on.
func sessionsSnoozingFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-snoozing"
	fx.signpost = tui.Signpost{Session: "orchard-pipeline-Hq7wNe", Where: tui.Snoozing}
	return fx
}

// The same screen once that snooze has failed, the session running still.
func sessionsSnoozingFailedFixture() *Fixture {
	fx := sessionsInBackgroundFixture()
	fx.name = "sessions-snoozing-failed"
	fx.failures = []error{errors.New("Couldn't snooze api · user search: it isn't answering. It's still running.")} //nolint:staticcheck // user-facing message
	return fx
}

// The screen an attach lands on whose session was snoozed from somewhere else,
// saying how long ago.
func sessionsSnoozedElsewhereFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-snoozed-elsewhere"
	for i, s := range fx.Lister.sessions {
		if s.Name == "orchard-pipeline-Hq7wNe" {
			fx.Lister.sessions[i].Asleep, fx.Lister.sessions[i].Snoozed = true, true
			fx.Lister.sessions[i].Doing = being(agents.Shell, 14*time.Hour)
		}
	}
	fx.signpost = tui.Signpost{Session: "orchard-pipeline-Hq7wNe", Where: tui.Snoozed}
	return fx
}

// The same screen once the session runs again with no terminal on it.
func sessionsInBackgroundFixture() *Fixture {
	fx := sessionsTakenFixture()
	fx.name = "sessions-in-background"
	fx.signpost.By, fx.signpost.Where = "", tui.InBackground
	return fx
}

// The snoozed screen as an open asked for there takes a while.
func sessionsSnoozedElsewhereOpeningFixture() *Fixture {
	fx := sessionsSnoozedElsewhereFixture()
	fx.name = "sessions-snoozed-elsewhere-opening"
	fx.initialOpening = "orchard-pipeline-Hq7wNe"
	return fx
}

// The snoozed screen, its session not brought back.
func sessionsSnoozedElsewhereStillAsleepFixture() *Fixture {
	fx := sessionsSnoozedElsewhereFixture()
	fx.name = "sessions-snoozed-elsewhere-still-asleep"
	fx.failures = []error{errors.New("Couldn't bring back api · user search: /Volumes/Orchard isn't there. It's still asleep.")} //nolint:staticcheck // user-facing message
	return fx
}

// The screen an attach lands on whose session was killed from somewhere else, saying
// how long ago.
func sessionsKilledElsewhereFixture() *Fixture {
	fx := sessionsLabelledFixture()
	fx.name = "sessions-killed-elsewhere"
	for i, s := range fx.Lister.sessions {
		if s.Name == "orchard-pipeline-Hq7wNe" {
			fx.Lister.sessions[i].Killed = fixtureNow.Add(-5 * time.Minute)
		}
	}
	fx.signpost = tui.Signpost{Session: "orchard-pipeline-Hq7wNe", Where: tui.Killed}
	return fx
}

func sessionsMultiSelectActiveFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-multi-select-active"
	fx.initialMultiSelect = []string{
		"orchard-pipeline-codify",
		"kiln-relayx-explore",
		"atelier-web-m4TzpD",
	}
	fx.initialCursor = "kiln-relayx-explore"
	return fx
}

// Apple Terminal is a recognised-but-undriven identity that resolves
// unsupported, so the band says so.
func sessionsUnsupportedTerminalFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-unsupported-terminal"
	fx.initialDetection = &spawn.Identity{Name: "Apple Terminal", BundleID: "com.apple.Terminal"}
	return fx
}

// The band is for a terminal with a name, so the null identity shows none: the
// frame is sessions-few's, by design.
func sessionsUnsupportedNullFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-unsupported-null"
	fx.initialDetection = &spawn.Identity{}
	return fx
}

func sessionsMultiSelectPreflightAbortFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-multi-select-preflight-abort"
	fx.initialMultiSelect = []string{
		"orchard-pipeline-codify",
		"kiln-relayx-explore",
		"atelier-web-m4TzpD",
	}
	fx.initialCursor = "kiln-relayx-explore"
	fx.initialGoneFlagged = []string{"kiln-relayx-explore"}
	return fx
}

// An asleep session that is taking a while to come back.
func sessionsOpeningFixture() *Fixture {
	const slow = "cost alert overnight"
	fx := sessionsByStateFixture()
	fx.name, fx.initialCursor, fx.initialOpening = "sessions-opening", slow, slow
	return fx
}

func sessionsBurstOpeningFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-burst-opening"
	fx.initialMultiSelect = []string{
		"orchard-pipeline-codify",
		"kiln-relayx-explore",
		"atelier-web-m4TzpD",
	}
	fx.initialBurstOpening = [2]int{2, 3}
	return fx
}

// Two lines to a warning, as bootstrap words them, and more warnings than a
// short terminal has room for.
func sessionsStartupWarningsFixture() *Fixture {
	fx := sessionsFewFixture()
	fx.name = "sessions-startup-warnings"
	fx.startupWarnings = []tui.BootstrapWarning{
		{Lines: []string{"Portal couldn't replace its save daemon — the old one is still saving.", "Run `portal doctor` for details."}},
		{Lines: []string{"Portal couldn't restore 2 saved sessions — kept for the next restore.", "Check `portal doctor` or ~/.config/portal/state/portal.log."}},
		{Lines: []string{"Portal couldn't record that it has started — it will start in full again on the next command.", "Check `portal doctor` or ~/.config/portal/state/portal.log."}},
	}
	return fx
}

// The project store is populated deliberately: having no groups, not a
// missing store, must drive the signpost.
func sessionsNoGroupsSignpostFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "kiln-relayx-explore", Dir: "/home/user/code/kiln"},
		{Name: "orchard-pipeline-codify", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "relayx-3RJDWA", Dir: "/home/user/code/relayx"},
		{Name: "tessera-proxy-Vb3kQw", Dir: "/home/user/code/tessera"},
	}

	projects := []project.Project{
		{Path: "/home/user/code/kiln", Name: "kiln"},
		{Path: "/home/user/code/orchard-pipeline", Name: "orchard-pipeline"},
		{Path: "/home/user/code/relayx", Name: "relayx"},
		{Path: "/home/user/code/tessera", Name: "tessera"},
	}

	return &Fixture{
		name:         "sessions-no-groups-signpost",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: projects},
		initialMode:  prefs.ModeByGroup,
	}
}

// fixtureHome is the home directory every fixture's model abbreviates against,
// handed to it through Deps, so no frame reads the process's $HOME.
const fixtureHome = "/home/user"

// One frame carrying every branch of the search-opened directory column: a home
// path shown abbreviated, a row matched on its directory alone, a row whose
// recorded directory is empty, a path deep enough to be left-truncated at the
// widths these captures are taken at, a path outside home that stays absolute,
// and a session matching neither field so the narrowing is visible by its
// absence.
//
// legacy-port-shim carries no Dir, against this file's recorded-Dir convention:
// the git fallback is unwired, so a grouped rebuild resolves nothing and
// routes it to the catch-all.
func sessionsSearchResultsFixture() *Fixture {
	home := fixtureHome
	portalDir := filepath.Join(home, "code/portal")
	gatewayDir := filepath.Join(home, "code/portal-gateway")
	lumenDir := filepath.Join(home, "code/lumen")

	sessions := []tui.Session{
		{Name: "portal-a1b2", Dir: portalDir},
		{Name: "api-work", Dir: gatewayDir},
		{Name: "legacy-port-shim"},
		{Name: "portal-design-exports-review", Dir: filepath.Join(portalDir, "internal/capture/testdata/reference/design-exports/frames/archive/2026-q3")},
		{Name: "portal-notes", Dir: "/opt/portal-tools"},
		{Name: "lumen-sync-engine", Dir: lumenDir},
	}

	projects := []project.Project{
		{Path: portalDir, Name: "portal", Group: "work"},
		{Path: gatewayDir, Name: "portal-gateway", Group: "work"},
		{Path: "/opt/portal-tools", Name: "portal-tools", Group: "tools"},
		{Path: lumenDir, Name: "lumen"},
	}

	return &Fixture{
		name:         "sessions-search-results",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: projects},
		initialMode:  prefs.ModeByState,
		search:       &tui.SearchForm{Term: "port"},
	}
}

// The same sessions searched by a term only the home abbreviation can match:
// every row present is there because its directory folded to ~/code under the
// fixture's pinned home, which the process's $HOME never is in a test.
func sessionsSearchHomeFixture() *Fixture {
	fx := sessionsSearchResultsFixture()
	fx.name = "sessions-search-home"
	fx.search = &tui.SearchForm{Term: "~/code"}
	return fx
}

// Two sessions that did not answer, one known by what was recorded of it and one by
// its name alone, beside ones that did — one under the cursor, so both the selected
// and the canvas dimming show.
func sessionsNotAnsweringFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "kiln-relayx-explore", NotAnswering: true},
		{Name: "orchard-pipeline-codify", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "lumen-sync-engine", Dir: "/home/user/code/lumen"},
		{Name: "quill-Ue9fLr", Label: "cut the start-up time", Dir: "/home/user/code/quill", NotAnswering: true},
		{Name: "loom-p84cXa", Dir: "/home/user/code/loom"},
	}

	return &Fixture{
		name:         "sessions-not-answering",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: nil},
		initialMode:  prefs.ModeByState,
	}
}

// The history stays generic terminal output: no fixture may reference a
// specific tool.
func previewScreenFixture() *Fixture {
	sessions := []tui.Session{
		{Name: "tessera-proxy-Vb3kQw", Dir: "/home/user/code/tessera"},
		{Name: "orchard-pipeline-code-based", Dir: "/home/user/code/orchard-pipeline"},
		{Name: "kiln-relayx-explore", Dir: "/home/user/code/kiln"},
		{Name: "lumen-sync-engine", Dir: "/home/user/code/lumen"},
	}

	history := "$ kubectl rollout status deploy/tessera-proxy\n" +
		"deployment \"tessera-proxy\" successfully rolled out\n" +
		"$ make build\n" +
		"go build -o bin/tessera-proxy ./cmd/tessera-proxy\n" +
		"build complete in 4.2s\n" +
		"$ ./bin/tessera-proxy --check\n" +
		"config ok · 3 routes · listening on :8080\n"

	return &Fixture{
		name:         "preview-screen",
		Lister:       &fakeLister{sessions: atWork(sessions)},
		projectStore: &fakeProjectStore{projects: nil},
		initialMode:  prefs.ModeByState,
		history:      history,
		// The history is tessera's, so the cursor sits on its row.
		initialCursor: "tessera-proxy-Vb3kQw",
		captureKeys:   []tea.KeyPressMsg{{Code: tea.KeySpace}},
		// Without the read landing, the frame is the preview's loading line.
		landsLastKeyRead: true,
	}
}

// Overflows any terminal, so the preview's scrolling — keys and swipe alike —
// has somewhere to go in the live view. Numbered lines make each step visible.
func previewLongScrollbackFixture() *Fixture {
	fx := previewScreenFixture()
	fx.name = "preview-long-scrollback"
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "%3d  build step %d complete\n", i, i)
	}
	fx.history = b.String()
	return fx
}

// Drawn from zmx's own serialisation of a real session, so the frame shows the
// preview's rendering of what zmx sends, not of what a fixture author typed.
func previewZmxHistoryFixture() *Fixture {
	fx := previewScreenFixture()
	fx.name = "preview-zmx-history"
	fx.historyFile = zmxHistoryFile()
	return fx
}

// tessera is asleep, so it has no History and its preview is its saved
// transcript.
func previewAsleepTranscriptFixture() *Fixture {
	fx := previewScreenFixture()
	fx.name = "preview-asleep-transcript"
	fx.Lister.sessions[0].Asleep = true
	fx.transcripts = map[string]string{
		"tessera-proxy-Vb3kQw": "$ ./scripts/seed-fixtures --region north\r\n" +
			"seeding 14 orchards · 212 rows\r\n" +
			"rows written: 212 · skipped: 0\r\n" +
			"$ ./scripts/verify-ledger\r\n" +
			"ledger balanced at 48,310 entries\r\n" +
			"$ ",
	}
	return fx
}

// tessera is asleep, and ran a full-screen program before the restart, so its
// preview is that program's last screen.
func previewAsleepScreenFixture() *Fixture {
	fx := previewAsleepTranscriptFixture()
	fx.name = "preview-asleep-screen"
	fx.transcripts = map[string]string{
		"tessera-proxy-Vb3kQw": "\x1b[?1049h\x1b[?25l" +
			"\x1b[7m tidewatch · harbour north                      auto 5s \x1b[0m\r\n" +
			"\r\n" +
			"  \x1b[1mBERTH    VESSEL            DRAUGHT   STATUS\x1b[0m\r\n" +
			"  ├ 01     Morning Lark      4.2 m     \x1b[38;5;2mmoored\x1b[0m\r\n" +
			"  ├ 02     Copper Finch      3.8 m     \x1b[38;5;2mmoored\x1b[0m\r\n" +
			"  ├ 03     —                 —         free\r\n" +
			"  └ 04     Saltmarsh Queen   6.1 m     \x1b[38;5;3mdue 18:40\x1b[0m\r\n" +
			"\r\n" +
			"  high water 19:12 · 5.4 m    wind SW 14 kn\r\n" +
			"\r\n" +
			"\x1b[7m ↑↓ berth   enter details   q quit                       \x1b[0m" +
			"\x1b[4;3H\x1b[0m",
	}
	return fx
}

// tessera is asleep and nothing was saved for it, so its preview says so.
func previewAsleepNothingSavedFixture() *Fixture {
	fx := previewAsleepTranscriptFixture()
	fx.name = "preview-asleep-nothing-saved"
	fx.transcripts = map[string]string{}
	return fx
}

func loadingScreenFixture() *Fixture {
	events := []tui.BootstrapProgressMsg{
		{Index: 1},
		{Index: 2},
		{Index: 3},
		{Index: 4},
		// Sets the active "Restoring sessions" 2/3 counter without completing
		// restore, so the page sits mid-restore.
		{Index: 5, RestoreN: 2, RestoreM: 3},
	}
	return &Fixture{
		name:          "loading-screen",
		Lister:        &fakeLister{sessions: nil},
		projectStore:  &fakeProjectStore{projects: nil},
		initialMode:   prefs.ModeByState,
		loadingEvents: events,
	}
}

func loadingErrorFixture() *Fixture {
	events := []tui.BootstrapProgressMsg{
		{Index: 1},
	}
	return &Fixture{
		name:          "loading-error",
		Lister:        &fakeLister{sessions: nil},
		projectStore:  &fakeProjectStore{projects: nil},
		initialMode:   prefs.ModeByState,
		loadingEvents: events,
		fatalEvent: tui.BootstrapFatalMsg{
			FailedStep: 2,
			Message:    "Portal failed to remove the bootstrapped latch: permission denied",
			Err:        errFixtureFatal,
		},
	}
}
