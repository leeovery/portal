package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hooksweep"
	"github.com/leeovery/portal/internal/jsonfile"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/state"
	"github.com/spf13/cobra"
)

// ErrDoctorUnhealthy drives a non-zero exit and is deliberately silent on
// stderr — the rendered report is already on stdout.
var ErrDoctorUnhealthy = errors.New("doctor unhealthy")

type checkStatus int

const (
	// Zero value: an unset status counts as unhealthy, never as a passing check.
	checkUnknown checkStatus = iota
	checkPass
	checkFail
	// checkInfo and checkNotEvaluable never drive the exit code.
	checkInfo
	checkNotEvaluable
)

type checkResult struct {
	name   string
	status checkStatus
	detail string
}

// advisory sits outside the pass/fail catalog, and so outside the exit code.
// line is the whole rendered string, glyph included — the renderer only indents.
type advisory struct {
	line string
}

// DoctorDeps fields are all optional: an unset one falls through to the
// production default in resolveDoctorDeps, and nothing left nil aborts
// diagnosis.
type DoctorDeps struct {
	StateDir  string
	ThemesDir string
	// ZmxDir is the zmx dir the dir check judges and, unless a test injects
	// its own, the one the sessions are listed and probed in.
	ZmxDir string
	// Zmx finds the zmx on PATH and checks it as the bootstrap's first step
	// does: its path, or why Portal can't use it, worded for the user.
	Zmx          func(ctx context.Context) (string, error)
	ListSessions func(ctx context.Context) ([]backend.Session, error)
	// ProtocolVersion reads the protocol a session's daemon speaks. It is the
	// zmx driver's own, on no backend interface.
	ProtocolVersion func(ctx context.Context, name string) (int, error)
	// Names is the backend as restore asks it about a saved session's name,
	// bound on ZmxDir. Nil when that dir can't be bound, which leaves the kept
	// sessions unjudged.
	Names        restore.Names
	HookStore    *hooks.Store
	ProjectStore *project.Store
	ConfigStore  *config.Store
	Detector     TerminalDetector
	Resolve      spawn.AdapterResolver
	// Saver reads the saver session and its daemon. Unset, it is read over
	// the driver bound on ZmxDir, through a host that signals nothing.
	Saver doctorSaver
	// Version is the version a daemon of this Portal records; empty is this
	// binary's.
	Version string
	// DaemonSettle is how long a daemon still starting is waited for; zero is
	// saverhost.ReadyWait, the wait the saver's own ensure gives it.
	DaemonSettle time.Duration
}

var doctorDeps *DoctorDeps

// resolveDoctorDeps returns the seams doctor runs against: whatever a test
// injected, with the production default filled in for each seam it left unset.
// A new seam costs one fill line here; leaving it out is a nil dereference at
// first use rather than an injection the diagnosis silently ignores.
func resolveDoctorDeps() *DoctorDeps {
	deps := &DoctorDeps{}
	if doctorDeps != nil {
		*deps = *doctorDeps
	}

	if deps.ZmxDir == "" {
		deps.ZmxDir = zmx.DirFor(os.Environ())
	}
	if deps.Zmx == nil {
		deps.Zmx = doctorZmx
	}
	if deps.Version == "" {
		deps.Version = Version()
	}
	if deps.ListSessions == nil || deps.ProtocolVersion == nil {
		list, protocolVersion := zmxSessionReads(deps.ZmxDir)
		if deps.ListSessions == nil {
			deps.ListSessions = list
		}
		if deps.ProtocolVersion == nil {
			deps.ProtocolVersion = protocolVersion
		}
	}
	// Detection and the name rule run through the driver bound on the dir
	// doctor judges. A dir it refuses to bind leaves the host-terminal check
	// and the asleep sessions out; the dir check reports why.
	driver, bindErr := bindZmxAt(zmxProgram, deps.ZmxDir)
	if bindErr == nil && (deps.Detector == nil || deps.Resolve == nil) {
		// Read-only: detection asks the runner registry, which otherwise
		// removes the entry of a runner it proves dead.
		seams := buildProductionSpawnSeams(context.Background(), driver, readOnlyRunners{})
		if deps.Detector == nil {
			deps.Detector = seams.Detector
		}
		if deps.Resolve == nil {
			deps.Resolve = seams.Resolve
		}
	}
	if bindErr == nil && deps.Names == nil {
		deps.Names = driver
	}

	if deps.Saver == nil {
		deps.Saver = readOnlySaver(deps)
	}
	if deps.DaemonSettle == 0 {
		deps.DaemonSettle = saverhost.ReadyWait
	}

	// Each best-effort load is constructed only for a seam left unset, so an
	// injected store costs no config read.
	if deps.HookStore == nil {
		if hookStore, err := loadHookStore(); err == nil {
			deps.HookStore = hookStore
		}
	}
	if deps.ProjectStore == nil {
		if projectStore, err := loadProjectStore(); err == nil {
			deps.ProjectStore = projectStore
		}
	}
	if deps.ConfigStore == nil {
		if configStore, err := loadConfigStore(); err == nil {
			deps.ConfigStore = configStore
		}
	}
	if deps.ThemesDir == "" {
		if themesDir, err := themesDirPath(); err == nil {
			deps.ThemesDir = themesDir
		}
	}

	return deps
}

// zmxSessionReads are the driver's listing and protocol read, both bound on
// dir. A dir the driver refuses to bind answers every read with that refusal.
func zmxSessionReads(dir string) (func(context.Context) ([]backend.Session, error), func(context.Context, string) (int, error)) {
	driver, err := bindZmxAt(zmxProgram, dir)
	if err != nil {
		return func(context.Context) ([]backend.Session, error) { return nil, err },
			func(context.Context, string) (int, error) { return 0, err }
	}
	return driver.List, driver.ProtocolVersion
}

var doctorCmd = &cobra.Command{
	Use:           "doctor",
	Short:         "Diagnose Portal's health",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, args []string) error {
		deps := resolveDoctorDeps()
		results := runDoctorDiagnosis(cmd.Context(), deps)
		renderDoctorReport(cmd.OutOrStdout(), results, collectThemeAdvisories(deps))

		fix, _ := cmd.Flags().GetBool("fix")
		if !fix {
			if doctorUnhealthy(results) {
				return ErrDoctorUnhealthy
			}
			return nil
		}

		if line := fixRefusal(cmd.Context(), deps); line != "" {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), line)
			return ErrDoctorUnhealthy
		}
		// The exit is driven solely by the post-repair re-diagnosis below; the
		// repairs never touch it directly.
		runDoctorFix(cmd, deps)
		postResults := runDoctorDiagnosis(cmd.Context(), deps)
		// Re-collected, not carried down from the first pass: the whole second
		// report must describe one moment.
		renderDoctorReport(cmd.OutOrStdout(), postResults, collectThemeAdvisories(deps))
		if doctorUnhealthy(postResults) {
			return ErrDoctorUnhealthy
		}
		return nil
	},
}

// The lines of a --fix that repaired nothing: the state's zmx dir check
// failed, or the saver saves another state.
const (
	fixRefusedLine       = "Skipped every repair: " + otherStateStandDownPhrase
	fixOtherStateDirLine = "Skipped every repair: " + saver.SessionName + " saves the state in %s, not this one"
)

// fixRefusal is why --fix makes no repair, empty when it may make them. The
// repairs write state, so a state directory that belongs to another zmx
// directory gets none, nor one beside a saver proved another state
// directory's, which says this state is a scratch one paired with another's
// sessions; a prune in either would reap hooks that are another's. The
// diagnosis names why. A state directory that can't be resolved is the
// repairs' own to skip.
func fixRefusal(ctx context.Context, deps *DoctorDeps) string {
	dir, err := doctorStateDir(deps)
	if err != nil {
		return ""
	}
	if zmxDirOwner(dir, deps.ZmxDir).Refusal() != nil {
		return fixRefusedLine
	}
	if other := otherStateDir(ctx, deps.Saver); other != nil {
		return fmt.Sprintf(fixOtherStateDirLine, other.Other)
	}
	return ""
}

// runDoctorFix applies only repairs that are reversible by reconstruction, each
// best-effort so a failure is left for the re-diagnosis to report. Themes get no
// repair step at all: rewriting a broken theme file would destroy user-authored
// content, and creating or seeding the themes directory is something Portal
// never does — diagnosed or not.
func runDoctorFix(cmd *cobra.Command, deps *DoctorDeps) {
	w := cmd.OutOrStdout()
	pruneDoctorStaleHooks(cmd.Context(), w, deps)
	pruneDoctorStaleProjects(w, deps)
	sweepDoctorLogs(deps)
}

// pruneDoctorStaleHooks runs the daemon's sweep once. A sweep that removed
// nothing for a reason renders that reason — why it declined, or that it
// failed — so a prune that could not run never looks like one that ran and
// found nothing.
func pruneDoctorStaleHooks(ctx context.Context, w io.Writer, deps *DoctorDeps) {
	if deps.HookStore == nil {
		reportFailedPrune(w, storeReadPhrase)
		return
	}
	dir, _ := doctorStateDir(deps)
	outcome, err := hooksweep.Run(ctx, hooksweep.Sources{List: deps.ListSessions, StateDir: dir}, deps.HookStore)
	switch {
	case err != nil:
		reportFailedPrune(w, sweepFailurePhrase(err))
	case outcome.DeclineReason != "":
		reportSkippedPrune(w, outcome.DeclineReason)
	case len(outcome.Removed) > 0:
		reportPrunedHooks(w, outcome.Removed)
	}
}

// reportPrunedHooks names each removed key on a line of its own, in the
// sweep's sorted order: a first prune can remove many.
func reportPrunedHooks(w io.Writer, removed []string) {
	_, _ = fmt.Fprintf(w, "Pruned %s:\n", pluralCount(len(removed), "stale hook", "stale hooks"))
	for _, key := range removed {
		_, _ = fmt.Fprintf(w, "  %s\n", key)
	}
}

// The phrases both surface vocabularies share are written once here, so
// re-wording one moves every line that prints it.
const (
	restoreStandDownPhrase       = "restore in progress"
	restoringReadStandDownPhrase = "could not read the restoring flag"
	stateDirStandDownPhrase      = "could not resolve the state directory"
	listStandDownPhrase          = "could not list sessions"
	indexStandDownPhrase         = "could not read sessions.json"
	statesStandDownPhrase        = "could not read agents.json"
	otherStateStandDownPhrase    = "state's zmx dir failed"
	hooksFileStandDownPhrase     = "stale hooks failed"
	zmxDirStandDownPhrase        = "could not use the zmx dir"
	noSessionsStandDownPhrase    = "no sessions listed or saved"
	lockStandDownPhrase          = "hooks.json is locked"
	massReapStandDownPhrase      = "half or more of hooks.json's keys name no session listed or saved"
)

// The phrases of a hook store or sweep that failed. They read alongside the
// stand-down phrases above and are deliberately not among them: no reason
// names them, because the cycle declined nothing.
const (
	storeReadPhrase      = "could not read hooks.json"
	storeMalformedPhrase = "hooks.json holds malformed JSON"
	sweepFailedPhrase    = "the sweep could not complete"
)

// storeFailurePhrase words a hooks.json that could not be read or parsed.
func storeFailurePhrase(err error) string {
	if errors.Is(err, hooks.ErrMalformed) {
		return storeMalformedPhrase
	}
	return storeReadPhrase
}

// sweepFailurePhrase words a sweep that ran and failed, naming the store when
// the store is what failed it.
func sweepFailurePhrase(err error) string {
	if errors.Is(err, hooks.ErrStoreRead) {
		return storeFailurePhrase(err)
	}
	return sweepFailedPhrase
}

// skippedPrunePhrases completes "Skipped stale hook prune: …" for a user who
// asked for a repair.
var skippedPrunePhrases = map[hooksweep.Reason]string{
	hooksweep.ReasonRestoring:           restoreStandDownPhrase,
	hooksweep.ReasonRestoringReadFailed: restoringReadStandDownPhrase,
	hooksweep.ReasonStateDirUnresolved:  stateDirStandDownPhrase,
	hooksweep.ReasonListFailed:          listStandDownPhrase,
	hooksweep.ReasonIndexUnusable:       indexStandDownPhrase,
	hooksweep.ReasonNoSessions:          noSessionsStandDownPhrase,
	hooksweep.ReasonLockTimeout:         lockStandDownPhrase,
	hooksweep.ReasonMassReap:            massReapStandDownPhrase,
}

// notEvaluableDetails renders a stand-down reason as the reason the count
// cannot be taken, so the diagnosis reports exactly what the reaper declined
// to judge. A restore, an install with no sessions, a held lock and a mass
// reap held are states, so they say the count waits on them; the rest name
// the read that failed.
var notEvaluableDetails = map[hooksweep.Reason]string{
	hooksweep.ReasonRestoring:           restoreStandDownPhrase + " (not evaluable)",
	hooksweep.ReasonRestoringReadFailed: restoringReadStandDownPhrase,
	hooksweep.ReasonStateDirUnresolved:  stateDirStandDownPhrase,
	hooksweep.ReasonListFailed:          listStandDownPhrase,
	hooksweep.ReasonIndexUnusable:       indexStandDownPhrase,
	hooksweep.ReasonNoSessions:          noSessionsStandDownPhrase + " (not evaluable)",
	hooksweep.ReasonLockTimeout:         lockStandDownPhrase + " (not evaluable)",
	hooksweep.ReasonMassReap:            massReapStandDownPhrase + " (not evaluable)",
}

// reportSkippedPrune renders a prune that removed nothing from the shared
// reason vocabulary, so no branch can reach for words of its own. A reason no
// vocabulary words renders nothing rather than its own slug: exhaustiveness is
// a test's to enforce.
func reportSkippedPrune(w io.Writer, reason hooksweep.Reason) {
	_, _ = fmt.Fprintf(w, "Skipped stale hook prune: %s\n", skippedPrunePhrases[reason])
}

// reportFailedPrune renders a prune that failed. It reads as a skipped prune
// because that is what the user got, but it is no stand-down — the sweep
// declined nothing — so its phrase is a failure's, never a reason's.
func reportFailedPrune(w io.Writer, phrase string) {
	_, _ = fmt.Fprintf(w, "Skipped stale hook prune: %s\n", phrase)
}

func pruneDoctorStaleProjects(w io.Writer, deps *DoctorDeps) {
	if deps.ProjectStore == nil {
		return
	}
	removed, err := deps.ProjectStore.CleanStale()
	if err != nil {
		bootstrapLogger.Warn("doctor --fix: stale-project prune failed", "error", err)
		return
	}
	for _, p := range removed {
		_, _ = fmt.Fprintf(w, "Pruned stale project: %s (%s)\n", p.Name, p.Path)
	}
}

// sweepDoctorLogs is unconditional maintenance, not the repair of a diagnosed
// condition — there is no stale-logs check.
func sweepDoctorLogs(deps *DoctorDeps) {
	stateDir, err := doctorStateDir(deps)
	if err != nil {
		bootstrapLogger.Warn("doctor --fix: state dir unresolvable, skipping log sweep", "error", err)
		return
	}
	if err := log.SweepLogsForClean(stateDir); err != nil {
		bootstrapLogger.Warn("doctor --fix: log sweep failed", "error", err)
	}
}

// doctorStateDir resolves the state directory read-only — never EnsureDir;
// doctor creates nothing. It is empty when it can't be resolved.
func doctorStateDir(deps *DoctorDeps) (string, error) {
	if deps.StateDir != "" {
		return deps.StateDir, nil
	}
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	return dir, nil
}

func runDoctorDiagnosis(ctx context.Context, deps *DoctorDeps) []checkResult {
	dir, dirErr := doctorStateDir(deps)
	// Listed once for every check that judges the sessions, so a session that
	// doesn't answer costs one listing's bound, not one per check.
	sessions, listErr := deps.ListSessions(ctx)
	listed := func(context.Context) ([]backend.Session, error) { return sessions, listErr }
	idle := nothingToSave(sessions, listErr, dir, dirErr)

	stateZmxDir := checkStateZmxDir(dir, dirErr, deps.ZmxDir)
	saverRead := readSaverPresence(ctx, deps.Saver)
	stored, storeErr := doctorHooks(deps.HookStore)

	results := []checkResult{
		checkZmxBinary(ctx, deps.Zmx),
		checkZmxDir(deps.ZmxDir),
		checkSessionsAnswer(ctx, listed, deps.ProtocolVersion),
		checkSaver(saverRead, idle),
		checkDaemon(ctx, deps.Saver, dir, dirErr, deps.Version, deps.DaemonSettle, idle),
		checkStateDirSane(dir, dirErr),
		stateZmxDir,
		checkSessionsJSON(dir, dirErr),
		checkStaleHooks(ctx, stored, storeErr, hooksweep.Sources{List: listed, StateDir: dir}),
		checkStaleProjects(deps.ProjectStore),
		// The sessions were listed in the zmx dir doctor binds, which a failed
		// check says is not the state dir's, or can't say is.
		checkAsleep(ctx, dir, dirErr, sessions, listErr, stateZmxDir.status != checkFail, deps.Names, saverRead),
		checkReportedStates(dir, dirErr, sessions, listErr, stateZmxDir.status != checkFail),
		checkResumeCommands(stored, storeErr),
		checkKeyConfig(deps.ConfigStore),
		checkAgents(deps.ConfigStore),
	}
	if deps.Detector != nil && deps.Resolve != nil {
		results = append(results, checkHostTerminal(deps.Detector, deps.Resolve))
	}
	results = append(results, checkResumeMode(deps.ConfigStore))
	return results
}

// checkZmxBinary shows the zmx find finds, or why Portal can't use it.
func checkZmxBinary(ctx context.Context, find func(context.Context) (string, error)) checkResult {
	const name = "zmx"
	path, err := find(ctx)
	if err != nil {
		return checkResult{name: name, status: checkFail, detail: err.Error()}
	}
	return checkResult{name: name, status: checkPass, detail: path}
}

// doctorZmx is the zmx line's check of the zmx on PATH. cmd's TestMain makes
// it panic: a test that reaches it would run the developer's zmx.
var doctorZmx = findZmxReadOnly

// findZmxReadOnly is the bootstrap's own check of the zmx on PATH, bound to
// a scratch directory it removes after: zmx version makes the directory it
// is bound to, which doctor's read-only path never makes.
func findZmxReadOnly(ctx context.Context) (string, error) {
	scratch, err := os.MkdirTemp("", "portal-doctor-zmx-")
	if err != nil {
		return "", fmt.Errorf("make a scratch directory to run zmx in: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	return productionZmxCheck(scratch).Find(ctx)
}

// zmx makes its directory with its first session, so one not made yet holds
// none and is healthy.
func checkZmxDir(dir string) checkResult {
	const name = "zmx dir"
	if !filepath.IsAbs(dir) {
		return checkResult{name: name, status: checkFail, detail: fmt.Sprintf("%q is not an absolute path", dir)}
	}
	return checkDirReadable(name, dir)
}

// checkSessionsAnswer names every session that did not answer the listing,
// with what its daemon says when asked for its protocol alone. A session that
// ended since the listing is no session at all. A failed listing is the zmx
// dir check's to judge, so it is not evaluable here. Portal's own sessions
// count: one of them not answering is as much a fault as a user's.
func checkSessionsAnswer(ctx context.Context, list func(context.Context) ([]backend.Session, error), protocolVersion func(context.Context, string) (int, error)) checkResult {
	const name = "sessions"
	sessions, err := list(ctx)
	if err != nil {
		return checkResult{name: name, status: checkNotEvaluable, detail: listStandDownPhrase + ": " + err.Error()}
	}
	var silent []string
	for _, s := range sessions {
		if !s.Answered {
			silent = append(silent, s.Name)
		}
	}
	reasons, ended := unansweredReasons(ctx, protocolVersion, silent)
	total := len(sessions) - ended
	switch {
	case total == 0:
		return checkResult{name: name, status: checkPass, detail: "no sessions"}
	case len(reasons) == 0:
		return checkResult{name: name, status: checkPass, detail: pluralCount(total, "session answering", "sessions answering")}
	}
	return checkResult{
		name:   name,
		status: checkFail,
		detail: fmt.Sprintf("%d of %d not answering: %s", len(reasons), total, strings.Join(reasons, ", ")),
	}
}

// maxProtocolProbes caps the probes in flight, each holding a socket open, as
// the listing caps its own.
const maxProtocolProbes = 64

// unansweredReasons probes the silent sessions at once, up to the cap, so
// daemons that give no answer cost one probe ceiling between them. An Info
// request changes nothing on a daemon. It returns the named reasons in the
// sessions' order, and how many sessions had ended.
func unansweredReasons(ctx context.Context, protocolVersion func(context.Context, string) (int, error), names []string) (reasons []string, ended int) {
	answers := make([]string, len(names))
	slots := make(chan struct{}, maxProtocolProbes)
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			answers[i] = unansweredReason(ctx, protocolVersion, n)
		})
	}
	wg.Wait()
	for i, answer := range answers {
		if answer == "" {
			ended++
			continue
		}
		reasons = append(reasons, names[i]+" ("+answer+")")
	}
	return reasons, ended
}

// unansweredReason words why a session did not answer, empty for one that has
// ended. A daemon whose header reads protocol 1 still failed the listing every
// command reads, so it is named as not answering too.
func unansweredReason(ctx context.Context, protocolVersion func(context.Context, string) (int, error), name string) string {
	version, err := protocolVersion(ctx, name)
	switch {
	case errors.Is(err, backend.ErrNoSuchSession):
		return ""
	case errors.Is(err, zmx.ErrRefusing):
		return "refuses connections: " + stillHeld
	case err != nil || version == zmx.ProtocolVersion:
		return "no answer"
	default:
		return fmt.Sprintf("speaks protocol %d; Portal speaks %d", version, zmx.ProtocolVersion)
	}
}

func checkResumeMode(store *config.Store) checkResult {
	const name = "resume mode"
	return checkResult{name: name, status: checkInfo, detail: installResumeModeOf(store).String()}
}

// configReadStandDownPhrase words a config.json the key-config and agents checks could
// not read.
const configReadStandDownPhrase = "could not read config.json"

// checkKeyConfig reads the attach runner's keys as an attach does. A fallback
// or a default lost to another action's key is reported, never failed: the runner
// binds what is left.
func checkKeyConfig(store *config.Store) checkResult {
	const name = "key config"
	if store == nil {
		return checkResult{name: name, status: checkNotEvaluable, detail: configReadStandDownPhrase}
	}
	raw, err := store.LoadKeys()
	if err != nil {
		return configUnread(name, err, "keys keep their defaults")
	}
	bindings, warnings := attachkeys.Parse(raw)
	if len(warnings) == 0 {
		return checkResult{name: name, status: checkPass, detail: bindings.String()}
	}
	said := make([]string, 0, len(warnings))
	for _, w := range warnings {
		said = append(said, w.String())
	}
	return checkResult{name: name, status: checkInfo, detail: strings.Join(said, "; ")}
}

// checkAgents reads the agents as the picker does. One left out is reported, never
// failed, and nothing any holds is quoted. With none listed there is nothing to pass.
func checkAgents(store *config.Store) checkResult {
	const name = "agents"
	if store == nil {
		return checkResult{name: name, status: checkNotEvaluable, detail: configReadStandDownPhrase}
	}
	agents, leftOut, err := store.LoadAgents()
	switch {
	case err != nil:
		return configUnread(name, err, "no agents are read")
	case len(leftOut) > 0:
		return checkResult{name: name, status: checkInfo, detail: strings.Join(leftOut, "; ")}
	case len(agents) == 0:
		return checkResult{name: name, status: checkInfo, detail: "none listed"}
	}
	return checkResult{name: name, status: checkPass, detail: fmt.Sprintf("%d listed", len(agents))}
}

// configUnread is the check name of a config.json that err kept from being read, so being
// what becomes of its setting where the file can't be made sense of.
func configUnread(name string, err error, so string) checkResult {
	switch {
	case errors.Is(err, jsonfile.ErrInvalidJSON):
		return checkResult{name: name, status: checkInfo, detail: "config.json is not valid JSON; " + so}
	case errors.Is(err, jsonfile.ErrNotObject):
		return checkResult{name: name, status: checkInfo, detail: "config.json is not a JSON object; " + so}
	}
	return checkResult{name: name, status: checkNotEvaluable, detail: configReadStandDownPhrase}
}

// An unsupported, remote or unsettled host is an environmental state, not a
// Portal-health defect, so this line never drives the exit code. A NULL identity
// short-circuits before Resolve, so a config `*` catch-all cannot reclassify a
// remote client.
func checkHostTerminal(detector TerminalDetector, resolve spawn.AdapterResolver) checkResult {
	const name = "host terminal"
	id := detector.Detect()
	if id.Unsure {
		return checkResult{name: name, status: checkInfo, detail: "unsupported (" + spawn.UnsureTerminal + ")"}
	}
	if id.IsNull() {
		return checkResult{name: name, status: checkInfo, detail: "unsupported (remote session)"}
	}
	if _, resolution := resolve(id); resolution == spawn.ResolutionUnsupported {
		return checkResult{name: name, status: checkInfo, detail: fmt.Sprintf("%s (unsupported)", id.Name)}
	}
	return checkResult{name: name, status: checkInfo, detail: fmt.Sprintf("%s (supported)", id.Name)}
}

// doctorHooks reads hooks.json once for every check that judges it, and
// strictly, so one that doesn't parse isn't read as no hooks. No store to read
// is, to a user, the file that could not be read.
func doctorHooks(store *hooks.Store) (hooks.Snapshot, error) {
	if store == nil {
		return nil, errors.New("hooks.json could not be located")
	}
	return store.LoadStrict(hooks.ViaDoctor)
}

// checkStaleHooks counts the keys of persisted the daemon's sweep would remove,
// removing none. A hooks.json that can't be read or doesn't parse, which err
// says, is a defect, so it fails here as itself rather than reading as no hooks
// or as whatever the other reads make of it. Past it, the sweep's own judgement
// decides, stand-downs included, so the count and the sweep never disagree on
// what is stale.
func checkStaleHooks(ctx context.Context, persisted hooks.Snapshot, err error, src hooksweep.Sources) checkResult {
	const name = "stale hooks"
	if err != nil {
		return checkResult{name: name, status: checkFail, detail: storeFailurePhrase(err)}
	}
	stale, d := hooksweep.Stale(ctx, src, persisted)
	switch {
	case d.Declined():
		return staleHooksNotEvaluable(name, d.Reason())
	case len(persisted) == 0:
		return checkResult{name: name, status: checkPass, detail: "no hooks"}
	case len(stale) > 0:
		return checkResult{name: name, status: checkFail, detail: pluralCount(len(stale), "stale hook entry", "stale hook entries")}
	}
	return checkResult{name: name, status: checkPass, detail: "no stale hooks"}
}

// checkResumeCommands counts the resume commands persisted holds, stale ones
// among them. What is wrong with a hooks.json that can't be read is the stale
// hooks check's to say, once.
func checkResumeCommands(persisted hooks.Snapshot, err error) checkResult {
	const name = "resume commands"
	if err != nil {
		return checkResult{name: name, status: checkNotEvaluable, detail: hooksFileStandDownPhrase}
	}
	stored := 0
	for _, events := range persisted {
		if _, ok := events[hooks.EventOnResume.String()]; ok {
			stored++
		}
	}
	return checkResult{name: name, status: checkInfo, detail: fmt.Sprintf("%d stored", stored)}
}

func staleHooksNotEvaluable(name string, reason hooksweep.Reason) checkResult {
	return checkResult{name: name, status: checkNotEvaluable, detail: notEvaluableDetails[reason]}
}

const projectsReadPhrase = "could not read projects.json"

// projectsFailureDetail gives a projects.json that does not decode its decoder's
// reason, which names the field, the value or the byte at fault. The picker's
// new-session card sends the user here for it.
func projectsFailureDetail(err error) string {
	if errors.Is(err, project.ErrMalformed) {
		return err.Error()
	}
	return projectsReadPhrase
}

// checkStaleProjects counts the projects a prune would remove, removing none. A
// projects.json that can't be read or doesn't decode is a defect, so it fails
// here as itself, as hooks.json does: until it is mended Portal records no
// project. With no store the file could not be located, so nothing was judged.
func checkStaleProjects(store *project.Store) checkResult {
	const name = "stale projects"
	if store == nil {
		return checkResult{name: name, status: checkNotEvaluable, detail: projectsReadPhrase}
	}
	stale, err := store.StaleEntries()
	if err != nil {
		return checkResult{name: name, status: checkFail, detail: projectsFailureDetail(err)}
	}
	if len(stale) > 0 {
		return checkResult{name: name, status: checkFail, detail: pluralCount(len(stale), "stale project", "stale projects")}
	}
	return checkResult{name: name, status: checkPass, detail: "no stale projects"}
}

func pluralCount(n int, singular, plural string) string {
	unit := plural
	if n == 1 {
		unit = singular
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// A not-yet-created state directory passes: a fresh install is healthy.
func checkStateDirSane(dir string, dirErr error) checkResult {
	const name = "state dir"
	if dirErr != nil {
		return checkResult{name: name, status: checkFail, detail: "unresolvable"}
	}
	return checkDirReadable(name, dir)
}

// The state's zmx dir check's failures.
const (
	// otherZmxDirDetail is a state directory that belongs to another zmx
	// directory: the one it belongs to, the record, and the one this Portal
	// uses.
	otherZmxDirDetail = "belongs to the zmx sessions in %[1]s (recorded in %[2]s), but this Portal is using %[3]s; run it with ZMX_DIR=%[1]s, or give it a state of its own with PORTAL_STATE_DIR"
	// unreadableZmxDirDetail is a record doctor can't read: its path, and why.
	unreadableZmxDirDetail = "can't read %[1]s: %[2]v; delete it, and Portal records the directory in use at its next start"
)

// checkStateZmxDir reads, as the bootstrap does but recording nothing, which
// zmx directory the state directory belongs to. A state directory that
// records none yet passes: the next bootstrap records this one.
func checkStateZmxDir(dir string, dirErr error, zmxDir string) checkResult {
	const name = "state's zmx dir"
	if dirErr != nil {
		return checkResult{name: name, status: checkFail, detail: "unresolvable"}
	}
	recorded, err := zmxDirOwner(dir, zmxDir).Recorded()
	other, isOther := errors.AsType[*bootstrap.OtherZmxDirError](err)
	record, isRecord := errors.AsType[*bootstrap.ZmxDirRecordError](err)
	switch {
	case isOther:
		return checkResult{name: name, status: checkFail, detail: fmt.Sprintf(otherZmxDirDetail, other.Recorded, other.Record, other.Using)}
	case isRecord:
		return checkResult{name: name, status: checkFail, detail: fmt.Sprintf(unreadableZmxDirDetail, record.Path, record.Err)}
	case recorded == "":
		return checkResult{name: name, status: checkPass, detail: "not recorded yet"}
	}
	return checkResult{name: name, status: checkPass, detail: recorded}
}

// checkDirReadable passes a directory that can be read, or that is not made
// yet. Opening it is the read: a stat alone passes a directory that refuses
// to be listed.
func checkDirReadable(name, dir string) checkResult {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return checkResult{name: name, status: checkPass, detail: "not created yet"}
	case err != nil:
		return checkResult{name: name, status: checkFail, detail: "unreadable"}
	case !info.IsDir():
		return checkResult{name: name, status: checkFail, detail: "not a directory"}
	}
	f, err := os.Open(dir)
	if err != nil {
		return checkResult{name: name, status: checkFail, detail: "unreadable"}
	}
	_ = f.Close()
	return checkResult{name: name, status: checkPass, detail: dir}
}

// An absent sessions.json is a fresh install, told apart from an empty index.
// Doctor is exempt from the root's stop on an unusable index, so it names one
// itself.
func checkSessionsJSON(dir string, dirErr error) checkResult {
	const name = "sessions.json"
	if dirErr != nil {
		return checkResult{name: name, status: checkFail, detail: "unresolvable"}
	}
	if _, err := os.Stat(sessionindex.Path(dir)); errors.Is(err, fs.ErrNotExist) {
		return checkResult{name: name, status: checkPass, detail: "no sessions indexed yet"}
	}
	idx, err := sessionindex.Read(dir)
	if err != nil {
		return checkResult{name: name, status: checkFail, detail: unusableIndexDetail(err)}
	}
	return checkResult{name: name, status: checkPass, detail: pluralCount(idx.Len(), "session indexed", "sessions indexed")}
}

func unusableIndexDetail(err error) string {
	if versionErr, ok := errors.AsType[*sessionindex.VersionError](err); ok {
		return fmt.Sprintf("version %d, from another version of Portal; this one reads version %d", versionErr.Found, sessionindex.SchemaVersion)
	}
	if _, ok := errors.AsType[*fs.PathError](err); ok {
		return "unreadable"
	}
	return "corrupt"
}

func renderDoctorReport(w io.Writer, results []checkResult, advisories []advisory) {
	_, _ = fmt.Fprintln(w, "Portal doctor:")
	for _, r := range results {
		_, _ = fmt.Fprintf(w, "  %s %s: %s\n", checkMarker(r.status), r.name, r.detail)
	}
	// The variable-length advisory block trails the catalog and never interleaves,
	// so a reader can expect a given check at a given place.
	for _, a := range advisories {
		_, _ = fmt.Fprintf(w, "  %s\n", a.line)
	}
	_, _ = fmt.Fprintf(w, "  %s\n", doctorSummaryLine(results, advisories))
}

func checkMarker(s checkStatus) string {
	switch s {
	case checkPass:
		return "✓"
	case checkFail:
		return "✗"
	case checkNotEvaluable:
		return "·"
	case checkInfo:
		return " "
	default:
		return " "
	}
}

func doctorUnhealthy(results []checkResult) bool {
	for _, r := range results {
		if r.status == checkFail || r.status == checkUnknown {
			return true
		}
	}
	return false
}

// doctorCheckCounts explains the exit code and never computes it, so its arms
// must agree with doctorUnhealthy.
func doctorCheckCounts(results []checkResult) (passed, total int) {
	for _, r := range results {
		switch r.status {
		case checkPass:
			passed++
			total++
		case checkFail, checkUnknown:
			total++
		case checkInfo, checkNotEvaluable:
			// Outside the exit-code class: counted by neither, deliberately.
		}
	}
	return passed, total
}

// The checks count deliberately skips pluralCount — doctor's catalog never has
// a single member — while the advisory count, which routinely does, takes it.
func doctorSummaryLine(results []checkResult, advisories []advisory) string {
	passed, total := doctorCheckCounts(results)
	summary := fmt.Sprintf("%d checks passed", passed)
	if passed != total {
		summary = fmt.Sprintf("%d of %d checks passed", passed, total)
	}
	if m := len(advisories); m > 0 {
		summary += " · " + pluralCount(m, "advisory", "advisories")
	}
	return summary
}

func init() {
	doctorCmd.Flags().Bool("fix", false, "apply low-stakes reversible repairs, then re-diagnose")
	rootCmd.AddCommand(doctorCmd)
}
