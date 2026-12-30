// Package restore brings back the saved sessions the backend no longer holds:
// once a bootstrap, each whose resume command is eager, and any other as it is
// opened, asleep until then, a killed one from among those killed. Each is made
// again under its own name, running the hydrate helper, which replays the
// session's saved transcript and hands the session to its resume command or its
// shell.
package restore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// via is the surface restore's writes to the index record.
const via = "internal"

// Config is what a Restorer works over.
type Config struct {
	// Backend lists the live sessions and makes the restored ones.
	Backend backend.Backend
	// StateDir holds sessions.json, the sessions' flags and their transcripts.
	StateDir string
	// Exe is the portal binary every restored session runs as its hydrate
	// helper, as an absolute path. It has no default: under go test the
	// running binary is the test binary, which a restored session would run as
	// the whole suite.
	Exe string
	// Eager reads, once a Restore, whose resume command is eager, so whose
	// session Restore makes. An error, or none given, leaves every session
	// asleep.
	Eager func() (func(session string) bool, error)
	// Unopened says nobody is opening the sessions made, so the login shell
	// each ends up in starts from a login's environment, not its maker's.
	Unopened bool
	// Logger records the run under its caller's component; nil discards.
	Logger *slog.Logger
}

// Result is what a restore did, for its caller to warn of.
type Result struct {
	// IndexErr is why sessions.json couldn't be read: it is unreadable,
	// malformed or another version's. Nothing was restored.
	IndexErr error
	// ListErr is why the backend's sessions couldn't be listed. Nothing was
	// restored.
	ListErr error
	// Unlooked is why a session was left asleep that would have been restored had
	// a look ahead of bootstrap.lock found where it starts, wrapping ErrUnlooked:
	// the next bootstrap looks again.
	Unlooked error
	// Restored counts the sessions made again. Failed counts those that
	// couldn't be, retries and all, whose entries stay for the next bootstrap
	// to retry.
	Restored, Failed int
	// Unsupported is why restore stopped short: a session it made speaks a
	// protocol Portal doesn't support, as every session it made next would.
	// The backend has tried to end that session, the error saying whether it
	// went. The sessions it was to try again count as failed, and they and
	// the entries it didn't reach stay for the next bootstrap.
	Unsupported error
}

// Restorer restores the saved sessions. It is not safe for concurrent use.
type Restorer struct {
	backend  backend.Backend
	dir      string
	exe      string
	eager    func() (func(session string) bool, error)
	unopened bool
	logger   *slog.Logger
	progress func(n, m int)
	// claimRule, bootTime, bootID, now and wait are state.ClaimRule over the
	// backend's names, state.BootTime, state.BootID, time.Now and a wait on a
	// timer but in tests.
	claimRule func(dir string) sessionindex.Rule
	bootTime  func() time.Time
	bootID    func() string
	now       func() time.Time
	wait      func(ctx context.Context, d time.Duration) error
	// readFolder and lookWait are readFolder and LookWait but in tests. starts
	// is what the last look found, and lookErr why it couldn't look.
	readFolder func(dir string) error
	lookWait   time.Duration
	starts     map[folders]startPoint
	lookErr    error
	// endingStuck is that AwaitEnding couldn't wait out the last it was asked to.
	endingStuck bool
}

// exeName is the base name of every portal binary, as the daemon's identity
// requires of one. A binary named otherwise is none a restored session should
// run: a test binary runs the whole suite, as a debugger's build or a renamed
// go test -c build may.
const exeName = "portal"

// RetryBudget bounds, in all, a restore's retries of the sessions its first
// pass couldn't make for a reason that may pass, as a pty the burst of
// creates couldn't have: the waits between them, and every retry started
// within it. A retry started inside it runs to its end.
const RetryBudget = 15 * time.Second

// RetryBudgetEnv names the budget, as state.SandboxDuration reads it, that an
// integration build's restore keeps in place of RetryBudget, so a test of a
// session restore can't make need not wait it out. Nothing in a production
// build reads it.
const RetryBudgetEnv = "PORTAL_TEST_RETRY_BUDGET"

// Listings is the most times a Restore lists the sessions: before its first
// session, after its first pass, and once its retries end.
const Listings = 3

// retryBackoff is the wait before each round of retries, the last repeating.
var retryBackoff = []time.Duration{time.Second, 3 * time.Second}

// New returns a Restorer over cfg. It refuses a Config with no Backend or no
// StateDir, and an Exe that is not an absolute path to a binary named portal.
func New(cfg Config) (*Restorer, error) {
	switch {
	case cfg.Backend == nil:
		return nil, errors.New("restore: no backend to restore sessions in")
	case cfg.StateDir == "":
		return nil, errors.New("restore: no state directory to restore sessions from")
	case !filepath.IsAbs(cfg.Exe):
		return nil, fmt.Errorf("restore: the hydrate helper's executable must be an absolute path, not %q", cfg.Exe)
	case filepath.Base(cfg.Exe) != exeName:
		return nil, fmt.Errorf("restore: the hydrate helper's executable %q is not named %s", cfg.Exe, exeName)
	}
	return &Restorer{
		backend: cfg.Backend, dir: cfg.StateDir, exe: cfg.Exe, eager: cfg.Eager, unopened: cfg.Unopened, logger: log.OrDiscard(cfg.Logger),
		claimRule: func(dir string) sessionindex.Rule { return state.ClaimRule(dir, cfg.Backend.ValidateName) },
		bootTime:  state.BootTime, bootID: state.BootID, now: time.Now, wait: backend.Pause,
		readFolder: func(dir string) error { return readFolder(dir, project.VolumeAway) }, lookWait: LookWait,
	}, nil
}

// SetProgress has Restore report each session it takes up: the nth of the m
// it makes, those it leaves asleep not counted.
func (r *Restorer) SetProgress(fn func(n, m int)) { r.progress = fn }

// ErrIndexUnread is a MarkOwed that couldn't read sessions.json.
var ErrIndexUnread = errors.New("the saved sessions can't be read")

// MarkOwed marks owed, under the commit lock, every saved entry whose session
// the backend doesn't list, Portal's own aside. A bootstrap that finds no
// saver running calls it before any saver can commit: the saver's world ended
// with those sessions, by a logout, every zmx daemon dying or a crash, so no
// saver saw them end, and each stays for a restore to bring back, this boot's
// included, until the helper of one restore makes finishes, or the saver finds
// one live after all. Each it finds newly ended records one moment, this one,
// as when it stopped; one asleep already keeps its own. With no session
// running, the index records the stop that ended them; with one, only the saver
// ended, and each that went while none
// watched is asleep and no more. It fails, marking nothing,
// when the index can't be read, wrapping ErrIndexUnread: a saver started over
// entries it never marked would drop them once the file could be read again. It
// fails too when the backend can't be listed or the marks can't be written.
func (r *Restorer) MarkOwed(ctx context.Context) error {
	if _, err := sessionindex.Read(r.dir); err != nil {
		return fmt.Errorf("%w: %w", ErrIndexUnread, err)
	}
	live, err := r.backend.List(ctx)
	if err != nil {
		return fmt.Errorf("list sessions: %w", err)
	}
	listed, stopped := names(live), r.now()
	running := slices.ContainsFunc(live, func(s backend.Session) bool { return !backend.IsPortalOwned(s.Name) })
	how := ending{boot: r.bootID(), booted: r.bootTime(), seen: state.SaverLastSaw(r.dir, stopped)}
	_, err = sessionindex.Update(r.dir, via, func(idx *sessionindex.Index) error {
		marked := false
		for _, e := range idx.Entries() {
			if owedWithNoSaver(e, listed) && idx.Owe(e.Name, stopped) && !e.LeftAsleep() {
				marked = true
			}
		}
		if !running {
			how.recordIn(idx, marked, stopped)
		}
		return nil
	})
	return err
}

// owedWithNoSaver reports whether a bootstrap that finds no saver running
// marks e owed, as MarkOwed does: no session in listed holds its name, and it
// isn't one of Portal's own.
func owedWithNoSaver(e sessionindex.Entry, listed map[string]bool) bool {
	return !listed[e.Name] && !backend.IsPortalOwned(e.Name)
}

// Restore makes again, in index order, the session of every saved entry whose
// resume command is eager, that no session the backend lists holds under its
// name, nor a live one under another spelling of it, Portal's own aside, and
// that is owed a restore or may predate this boot. One it would make but for
// its command not being eager, or for a snooze having put it to sleep, or for
// its folder being out of reach, as LookAhead found it before the caller took
// bootstrap.lock, it leaves asleep: its entry, and all Portal keeps beside it,
// as they are, for BringBack to make as it is opened. One LookAhead never
// looked at it leaves asleep too, saying so in Unlooked. It skips any other
// entry from this boot, whose session ended while a saver watched and is the
// saver's to drop; with no boot time to judge by, every entry may predate the
// boot. A session it couldn't make for a reason that may pass, as one still
// being snoozed or killed, it tries again, within RetryBudget, once every
// other has had its first try, with any it made whose helper died before
// finishing, as a listing after the first pass shows. A listing once the
// retries end counts restored one it couldn't make that runs its helper all
// the same, and failed one its retries made whose helper died too. A session
// it can't make keeps its entry for the next bootstrap. It asks the backend
// nothing when sessions.json can't be read, makes nothing when the backend
// can't be listed, and makes no further session once ctx ends or the backend
// refuses one it made as speaking a protocol Portal doesn't support.
func (r *Restorer) Restore(ctx context.Context) Result {
	start := time.Now()
	pass := &run{Restorer: r, raised: map[string]bool{}}
	pass.restore(ctx)
	r.logger.Info("restore complete", "restored", pass.res.Restored, "failed", pass.res.Failed, "anomalous", pass.anomalous, log.Took(start))
	return pass.res
}

// Brought is what BringBack found of a kept session under the lock.
type Brought int

const (
	// BroughtBack is a session made again, its helper replaying its
	// transcript and waiting for the attach: attach it.
	BroughtBack Brought = iota + 1
	// AlreadyLive is a session that holds the name by now, as a bootstrap's
	// restore made while the caller waited for the lock: attach it.
	AlreadyLive
	// NoLongerKept is an entry gone, as a killed session's is to any but
	// BringBackKilled, or no longer one a restore would make again: the name
	// resolves as if it had never been kept.
	NoLongerKept
)

// BringBack makes again the session of the entry named name, as Restore makes
// each of the sessions it restores, when the entry is still kept as Kept judges
// it, the index read and the sessions listed afresh. Its helper waits for a
// terminal to hold the session before it starts its command, as the caller is
// about to attach it. The caller holds bootstrap.lock, so no bootstrap's
// restore runs meanwhile, and called LookFor before it took it: a session whose
// folder that found out of reach is left asleep, the error saying why, and one
// whose folder it never looked at is ErrUnlooked. One being snoozed or killed is
// ErrBeingEnded, unless AwaitEnding couldn't wait that out. It is one try, with
// no retry: a failure is returned, the entry left kept, as is a refusal of a
// session made by a zmx Portal can't talk to, wrapping
// backend.ErrUnsupportedProtocol. sessions.json unread, or the sessions
// unlisted, is a failure too: it can't judge the entry.
func (r *Restorer) BringBack(ctx context.Context, name string) (Brought, error) {
	return r.bringBackAs(ctx, name, &run{Restorer: r, opened: true, raised: map[string]bool{}})
}

// BringBackKilled is BringBack for a session its user opened from among the
// killed, and the one way any of those comes back. Its entry goes back to the
// rest first, asleep, and from there it is any asleep session, one opened from
// there meanwhile included. One whose folder is out of reach stays killed.
func (r *Restorer) BringBackKilled(ctx context.Context, name string) (Brought, error) {
	return r.bringBackAs(ctx, name, &run{Restorer: r, opened: true, killed: true, raised: map[string]bool{}})
}

func (r *Restorer) bringBackAs(ctx context.Context, name string, pass *run) (Brought, error) {
	start := time.Now()
	brought, err := pass.bringBack(ctx, name)
	r.logger.Info("restore complete", "session", name, "restored", pass.res.Restored, "failed", pass.res.Failed, "anomalous", pass.anomalous, log.Took(start))
	return brought, err
}

func (r *run) bringBack(ctx context.Context, name string) (Brought, error) {
	if _, err := r.readIndex(); err != nil {
		return 0, err
	}
	if err := r.listFor(ctx, name); err != nil {
		return 0, err
	}
	// Judged on the index read again, now that whatever was ending the session has
	// written its last: before then, one a kill was yet to move reads as asleep.
	idx, err := r.readIndex()
	if err != nil {
		return 0, err
	}
	e, ok := r.wanted(idx, name)
	if !ok {
		r.logger.Debug("session skipped", "session", name, "reason", "its entry is gone")
		return NoLongerKept, nil
	}
	if why := r.listing.notKept(ctx, e); why != "" {
		r.logger.Debug("session skipped", "session", name, "reason", why)
		if r.listing.listed[name] {
			return AlreadyLive, nil
		}
		return NoLongerKept, nil
	}
	there, err := r.reopen(idx, name)
	if err == nil && !there {
		r.logger.Debug("session skipped", "session", name, "reason", "it is killed no longer")
		return NoLongerKept, nil
	}
	if err == nil {
		err = r.restoreOne(ctx, e)
	}
	if err != nil {
		r.res.Failed++
		r.warn("restore session failed", name, "error", err)
		return 0, err
	}
	return BroughtBack, nil
}

// listFor lists the sessions, and settles the ending of the one named name where it
// isn't among them.
func (r *run) listFor(ctx context.Context, name string) error {
	live, err := r.backend.List(ctx)
	if err != nil {
		r.logger.Warn("list sessions failed", "error", err)
		return fmt.Errorf("list sessions: %w", err)
	}
	r.listing = r.judging(live)
	if r.listing.listed[name] {
		return nil
	}
	return r.settleEnding(ctx, name)
}

func (r *run) readIndex() (sessionindex.Index, error) {
	idx, err := sessionindex.Read(r.dir)
	if err != nil {
		r.logger.Warn("sessions.json unreadable", "error", err)
	}
	return idx, err
}

// wanted is the entry of the session name the run is to bring back: that of a
// killed one, as it is once opened, for a run that brings those back alone.
func (r *run) wanted(idx sessionindex.Index, name string) (sessionindex.Entry, bool) {
	if k, killed := idx.LookupKilled(name); killed && r.killed {
		return k.Reopened(), true
	}
	return idx.Lookup(name)
}

// reopen moves the session name, where idx has it killed, back to the entries,
// to be made again from there as any asleep one is, and reports whether it is
// there, as one that was never killed is: another can have opened a killed one,
// or deleted it, since. One with nowhere to start yet stays killed.
func (r *run) reopen(idx sessionindex.Index, name string) (there bool, err error) {
	k, killed := idx.LookupKilled(name)
	if !killed {
		return true, nil
	}
	if _, err := r.startOf(k.Entry); err != nil {
		return false, err
	}
	_, err = sessionindex.Update(r.dir, via, func(idx *sessionindex.Index) error {
		there = idx.Reopen(k)
		return nil
	})
	return there && err == nil, err
}

// run is one Restore, or one BringBack: what it did, how many warnings its
// sessions drew, the sessions whose hydrating flag it raised, its rule over
// the sessions it listed, which reads each lookup it makes, and the sessions
// it made.
type run struct {
	*Restorer
	// opened has the run's sessions wait for a terminal before they start
	// their commands, being brought back as they are opened.
	opened bool
	// killed has the run bring back a session its user opened from the killed.
	killed    bool
	res       Result
	anomalous int
	raised    map[string]bool
	listing   judging
	made      []made
}

// made is a session a run made: the entry it read, and the session as it
// recorded it.
type made struct {
	read sessionindex.Entry
	live backend.Session
}

// recordedIn reports whether e still records the creation restore recorded
// of m: the session's, or, for one that reported none, the one restore read.
func (m made) recordedIn(e sessionindex.Entry) bool {
	if m.live.Created.IsZero() {
		return e.RecordsCreationOf(m.read)
	}
	return e.SameCreation(m.live.Created, m.live.PID)
}

// retried is the detail of a failure a retry may clear. It says only that
// restore may try again: a context ending, or a later session refused as
// unsupported, stops it before its retries.
const retried = "may be tried again within this bootstrap"

func (r *run) restore(ctx context.Context) {
	idx, err := r.readIndex()
	if err != nil {
		r.res.IndexErr = err
		return
	}
	if idx.Len() == 0 {
		return
	}
	live, err := r.backend.List(ctx)
	if err != nil {
		r.logger.Warn("list sessions failed", "error", err)
		r.res.ListErr = err
		return
	}
	r.listing = r.judging(live)
	due := r.awake(r.due(ctx, idx.Entries()))
	var again []sessionindex.Entry
	for i, e := range due {
		if ctx.Err() != nil {
			r.cancelled(ctx, fmt.Sprintf("%d of %d sessions left for the next bootstrap", len(due)-i, len(due)))
			r.res.Failed += len(again)
			return
		}
		if r.progress != nil {
			r.progress(i+1, len(due))
		}
		if r.firstTry(ctx, e) {
			again = append(again, e)
		}
		if r.res.Unsupported != nil {
			break
		}
	}
	again = append(again, r.helpersDied(ctx)...)
	firstPass := len(r.made)
	left := r.retry(ctx, again)
	r.res.Failed += r.lastListing(ctx, left, r.made[firstPass:])
}

// errHelperDied is a session restore made that ended before its helper
// finished restoring it.
var errHelperDied = errors.New("its session ended before its helper finished restoring it")

// helpersDied is the sessions the first pass made whose helpers died, as a
// listing taken after it shows, each returned as its entry now reads, to be
// tried again.
func (r *run) helpersDied(ctx context.Context) []sessionindex.Entry {
	if len(r.made) == 0 {
		return nil
	}
	const unchecked = "the sessions restore made are left unchecked"
	live, ok := r.relisted(ctx, unchecked)
	if !ok {
		return nil
	}
	return r.died(live, r.made, unchecked, retried)
}

// leftOwed is the detail of a session whose helper died that no retry is left
// to make again.
const leftOwed = "left owed for the next bootstrap"

// lastListing is how many sessions fail, judged once the retries end by one
// listing taken then. Of left, the sessions restore couldn't make, each fails
// unless the listing finds it running restore's helper, which counts
// restored: a Create that timed out under load, its every lookup timing out
// too, may have made it all the same. Of remade, the sessions the retries
// made, each whose helper died too fails, its entry left owed. It lists
// nothing when there is neither.
func (r *run) lastListing(ctx context.Context, left []sessionindex.Entry, remade []made) int {
	if len(left) == 0 && len(remade) == 0 {
		return 0
	}
	live, ok := r.relisted(ctx, "the sessions restore couldn't make are counted failed, and those its retries made restored, unchecked")
	if !ok {
		return len(left)
	}
	failed := len(r.died(live, remade, "the sessions restore's retries made are counted restored unchecked", leftOwed))
	for _, e := range left {
		if s, ok := live[e.Name]; ok && r.RunsHelper(s) {
			r.restored(e, s)
			continue
		}
		failed++
	}
	return failed
}

// died is those of sessions, made by this run, that live no longer holds,
// whose restores never finished: each entry still owed, recording the
// creation restore made, with no snooze having ended it. A helper that dies
// before its claim, on a panic or an exec that fails, ends its session at once.
// Each is warned of, detail saying what follows, counted restored no more,
// left asleep as it was before restore made it, and returned as its entry then
// reads. With sessions.json unreadable, it warns so,
// unchecked saying what that leaves, and returns none.
func (r *run) died(live map[string]backend.Session, sessions []made, unchecked, detail string) []sessionindex.Entry {
	idx, err := sessionindex.Read(r.dir)
	if err != nil {
		r.logger.Warn("sessions.json unreadable", "detail", unchecked, "error", err)
		return nil
	}
	var died []sessionindex.Entry
	var stopped []made
	for _, m := range sessions {
		latest, ok := idx.Lookup(m.read.Name)
		if _, listed := live[m.read.Name]; listed || !ok || !latest.Owed || latest.Snoozed() || !m.recordedIn(latest) {
			continue
		}
		r.res.Restored--
		r.warn("restore session failed", latest.Name, "error", errHelperDied, "detail", detail)
		if m.read.Asleep.By == sessionindex.AsleepByStop {
			latest.Asleep = m.read.Asleep
			stopped = append(stopped, m)
		}
		died = append(died, latest)
	}
	r.asleepAgain(stopped)
	return died
}

// asleepAgain has the entry of each of sessions, which a stop ended and whose
// restore came to nothing, say so again: it ran until then, and no later.
func (r *run) asleepAgain(sessions []made) {
	if len(sessions) == 0 {
		return
	}
	if _, err := sessionindex.Update(r.dir, via, func(idx *sessionindex.Index) error {
		for _, m := range sessions {
			if e, ok := idx.Lookup(m.read.Name); ok && e.Owed && m.recordedIn(e) {
				idx.Owe(e.Name, m.read.Asleep.At)
			}
		}
		return nil
	}); err != nil {
		r.logger.Warn("sessions left asleep unrecorded", "error", err)
	}
}

// relisted is the sessions the backend lists now, by name, and whether it
// could list them, which a context already ended never asks. A listing that
// fails is warned of, detail saying what it leaves unchecked.
func (r *run) relisted(ctx context.Context, detail string) (map[string]backend.Session, bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	live, err := r.backend.List(ctx)
	if err != nil {
		r.logger.Warn("list sessions failed", "detail", detail, "error", err)
		return nil, false
	}
	byName := make(map[string]backend.Session, len(live))
	for _, s := range live {
		byName[s.Name] = s
	}
	return byName, true
}

// firstTry restores e, logging a failure, and reports whether it failed for a
// reason a retry may clear.
func (r *run) firstTry(ctx context.Context, e sessionindex.Entry) bool {
	err := r.makeAgain(ctx, e)
	switch {
	case err == nil:
		return false
	case isForGood(err):
		r.res.Failed++
		r.warn("restore session failed", e.Name, "error", err)
		return false
	}
	r.warn("restore session failed", e.Name, "error", err, "detail", retried)
	return true
}

// retry tries the sessions left again, in rounds retryBackoff apart, starting
// a round only while RetryBudget, counted from the first pass's end, has room
// for its wait, and a session's try only while it lasts. It returns those
// still unmade but for good, which retryRound counts. It stops once ctx ends,
// saying so when it leaves sessions unrestored, and tries nothing once the
// backend has refused a session as unsupported, the first pass's or its own.
func (r *run) retry(ctx context.Context, left []sessionindex.Entry) []sessionindex.Entry {
	deadline := r.now().Add(state.SandboxDuration(RetryBudgetEnv, RetryBudget))
	for round := 0; len(left) > 0 && r.res.Unsupported == nil; round++ {
		backoff := retryBackoff[min(round, len(retryBackoff)-1)]
		if !r.now().Add(backoff).Before(deadline) {
			break
		}
		if r.wait(ctx, backoff) == nil {
			left = r.retryRound(ctx, left, deadline)
		}
		if ctx.Err() != nil && len(left) > 0 {
			r.cancelled(ctx, fmt.Sprintf("%d sessions it was trying again left for the next bootstrap", len(left)))
			break
		}
	}
	return left
}

// retryRound tries each session left once more, and returns those that failed
// again for a reason a retry may clear, with those it had no time or context
// left to try, or that a refusal as unsupported stopped it reaching. One
// failing for good is counted failed here.
func (r *run) retryRound(ctx context.Context, left []sessionindex.Entry, deadline time.Time) []sessionindex.Entry {
	var still []sessionindex.Entry
	for i, e := range left {
		if ctx.Err() != nil || !r.now().Before(deadline) || r.res.Unsupported != nil {
			return append(still, left[i:]...)
		}
		err := r.tryAgain(ctx, e)
		switch {
		case err == nil:
			continue
		case isForGood(err):
			r.res.Failed++
		default:
			still = append(still, e)
		}
		r.logger.Debug("restore retry failed", "session", e.Name, "error", err)
	}
	return still
}

// errUnsettled is why a retry's lookup couldn't settle a session an earlier
// try may have made.
var errUnsettled = errors.New("an earlier try left it unsettled")

// tryAgain tries e once more, and returns nil once e needs no more tries. It
// raises e's flag only once its lookup has found the name free: an earlier
// try may have made the session after all, whose helper may have lowered the
// flag already, and raised again it would keep the saver off that session for
// good. A name found free is made again only while its entry is still due and
// records the creation restore read: one a helper has claimed since, or the
// user's end dropped, is restore's no more. A session running restore's
// helper is restored as it stands, and another holding the name fails for
// good. One that can't be looked up is left for the next round, nothing
// raised and nothing made.
func (r *run) tryAgain(ctx context.Context, e sessionindex.Entry) error {
	live, err := r.listing.session(ctx, e.Name)
	if !errors.Is(err, backend.ErrNoSuchSession) || heldAs(err) {
		if live, err = r.judge(e.Name, live, err, errUnsettled); err == nil {
			r.restored(e, live)
		}
		return err
	}
	return r.makeAgain(ctx, e)
}

// makeAgain makes e's session, whose name is free, while e is still due, judged once
// nothing is ending it.
func (r *run) makeAgain(ctx context.Context, e sessionindex.Entry) error {
	if err := r.settleEnding(ctx, e.Name); err != nil {
		return err
	}
	why, err := r.noLongerDue(e)
	switch {
	case err != nil:
		return err
	case why != "":
		r.logger.Debug("session skipped", "session", e.Name, "reason", why)
		return nil
	}
	return r.restoreOne(ctx, e)
}

// noLongerDue says why e, read before the listing that found its name free, is
// restore's no more as sessions.json holds it now, and is empty while it is
// still due and records the creation restore read. A snooze that ended its
// session since shows by now, marking it first.
func (r *run) noLongerDue(e sessionindex.Entry) (string, error) {
	idx, err := sessionindex.Read(r.dir)
	if err != nil {
		return "", fmt.Errorf("read sessions.json again: %w", err)
	}
	latest, ok := idx.Lookup(e.Name)
	switch {
	case !ok:
		return "its entry is gone", nil
	case !latest.RecordsCreationOf(e):
		return "its entry records another creation", nil
	case latest.Snoozed():
		return snoozed, nil
	}
	return skipped(latest, nil, r.claimRule(r.dir)), nil
}

func (r *run) cancelled(ctx context.Context, detail string) {
	r.logger.Warn("restore cancelled", "detail", detail, "error", context.Cause(ctx))
}

// snoozed is why Restore leaves a session asleep however eager its resume
// command: nothing but an open undoes a snooze.
const snoozed = "a snooze put it to sleep"

// awake is those of due whose sessions Restore makes: each whose resume
// command is eager, that no snooze put to sleep, and that has somewhere to
// start. The rest it leaves asleep.
func (r *run) awake(due []sessionindex.Entry) []sessionindex.Entry {
	if len(due) == 0 {
		return nil
	}
	eager := r.readEager()
	var awake []sessionindex.Entry
	for _, e := range due {
		switch {
		case e.Snoozed():
			r.logger.Debug("session skipped", "session", e.Name, "reason", snoozed)
		case !eager(e.Name):
			r.logger.Debug("session skipped", "session", e.Name, "reason", "it is asleep until it is opened")
		case r.startable(e):
			awake = append(awake, e)
		}
	}
	return awake
}

// readEager reads whose resume command is eager: no session's when it can't
// be read, since one left asleep is a keystroke from coming back, and a
// command run unasked can't be taken back.
func (r *run) readEager() func(session string) bool {
	none := func(string) bool { return false }
	if r.eager == nil {
		return none
	}
	eager, err := r.eager()
	if err != nil {
		r.logger.Warn("resume commands unreadable", "detail", "every session is left asleep", "error", err)
		return none
	}
	return eager
}

// due is the entries a restore may bring back now.
func (r *run) due(ctx context.Context, entries []sessionindex.Entry) []sessionindex.Entry {
	var due []sessionindex.Entry
	for _, e := range entries {
		if why := r.listing.skips(ctx, e); why != "" {
			r.logger.Debug("session skipped", "session", e.Name, "reason", why)
			continue
		}
		due = append(due, e)
	}
	return due
}

// judging is restore's rule over the sessions live lists.
func (r *Restorer) judging(live []backend.Session) judging {
	return judging{listed: names(live), rule: r.claimRule(r.dir), names: r.backend}
}

// names is the set of the sessions' names.
func names(sessions []backend.Session) map[string]bool {
	set := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		set[s.Name] = true
	}
	return set
}

// skipped says why the entry's session is not restored, and is empty when it
// is: its session is listed, answering or not, it is one of Portal's own, or
// it is owed no restore and can't predate this boot, as rule judges it.
func skipped(e sessionindex.Entry, listed map[string]bool, rule sessionindex.Rule) string {
	switch {
	case listed[e.Name]:
		return "it is live"
	case backend.IsPortalOwned(e.Name):
		return "it is one of Portal's own"
	case !e.Owed && !rule.MayPredateBoot(e):
		return "it ended this boot"
	}
	return ""
}

// refusedName is why restore never tries an entry under a name the backend's
// Create refuses.
const refusedName = "its name is one the backend can never create"

// unmakeable is restoreOne's refusal of an entry whose name the backend's
// Create, validName, refuses: a failure no retry can clear, never tried.
func unmakeable(e sessionindex.Entry, validName func(name string) error) error {
	if err := validName(e.Name); err != nil {
		return forGood(fmt.Errorf("%s: %w", refusedName, err))
	}
	return nil
}

// Names is the backend as restore asks it about a saved session's name:
// whether its Create accepts the name, and the live session holding it, a
// *backend.HeldAsError when one holds it only under another spelling.
type Names interface {
	ValidateName(name string) error
	Session(ctx context.Context, name string) (backend.Session, error)
}

// judging is restore's one rule over a listing of the live sessions: which
// saved entries it makes again.
type judging struct {
	listed map[string]bool
	rule   sessionindex.Rule
	names  Names
}

// heldElsewhere is why restore skips an entry whose name a live session holds
// only under another spelling, as a folding filesystem holds foo's socket as
// Foo's: Create refuses the name while that session lives.
const heldElsewhere = "another spelling of its name is live"

// skips says why restore skips the entry now, and is empty when it doesn't:
// why skipped says, or a session the listing holds having its name under
// another spelling. Such an entry stays as it is, made again once that
// session ends.
func (j judging) skips(ctx context.Context, e sessionindex.Entry) string {
	if why := skipped(e, j.listed, j.rule); why != "" {
		return why
	}
	if j.heldElsewhere(ctx, e.Name) {
		return heldElsewhere
	}
	return ""
}

// heldElsewhere reports whether a live session holds name under another
// spelling, as the backend finds it. Only a name the listing holds under
// another case is asked about. A pair the filesystem folds that case-folding
// doesn't is tried, and fails as held.
func (j judging) heldElsewhere(ctx context.Context, name string) bool {
	if !j.listsAnotherCase(name) {
		return false
	}
	_, err := j.session(ctx, name)
	return heldAs(err)
}

// session is the live session holding name, as the backend's Session finds
// it, its answer settled.
func (j judging) session(ctx context.Context, name string) (backend.Session, error) {
	live, err := j.names.Session(ctx, name)
	return live, j.settled(ctx, err)
}

// settled is err, a lookup's answer, read by restore's one rule of a name held
// under another spelling: that spelling holds the name only while it is live,
// as the listing holds it or answering now. Any other such answer, a stale
// socket's, which Create replaces, is no session, a failure that may pass.
func (j judging) settled(ctx context.Context, err error) error {
	held, ok := errors.AsType[*backend.HeldAsError](err)
	if !ok || j.listed[held.Held] {
		return err
	}
	if _, answer := j.names.Session(ctx, held.Held); answer == nil {
		return err
	}
	return fmt.Errorf("held as %q, which isn't live: %w", held.Held, backend.ErrNoSuchSession)
}

// listsAnotherCase reports whether the listing holds name under another case.
func (j judging) listsAnotherCase(name string) bool {
	for listed := range j.listed {
		if listed != name && strings.EqualFold(listed, name) {
			return true
		}
	}
	return false
}

// notKept says why the entry isn't kept, and is empty when it is: kept is an
// entry a restore would make again now, one skips passes under a name
// unmakeable passes. Restore counts a due entry under a name Create refuses
// as failed, so such an entry is due but not kept.
func (j judging) notKept(ctx context.Context, e sessionindex.Entry) string {
	if why := j.skips(ctx, e); why != "" {
		return why
	}
	if unmakeable(e, j.names.ValidateName) != nil {
		return refusedName
	}
	return ""
}

// Keeping is what Kept judges the saved entries by, besides the live
// sessions.
type Keeping struct {
	// Rule is the claim rule, judging which entries may predate this boot.
	Rule sessionindex.Rule
	// Names is the backend.
	Names Names
	// NoSaver judges as the next bootstrap does when it finds no saver
	// running: every entry it marks owed counts as owed.
	NoSaver bool
}

// Kept is the entries, in their order, that are asleep: each a restore could
// make again now, a saved session no session in live holds under its name, nor
// a live one under another spelling of it, not one of Portal's own, owed a
// restore or one the rule judges may predate this boot, under a name the
// backend's Create accepts. It is the one rule of what is asleep: BringBack
// brings such a session back as it is opened.
func Kept(ctx context.Context, entries []sessionindex.Entry, live []backend.Session, k Keeping) []sessionindex.Entry {
	j := judging{listed: names(live), rule: k.Rule, names: k.Names}
	var kept []sessionindex.Entry
	for _, e := range entries {
		judged := e
		if k.NoSaver && owedWithNoSaver(e, j.listed) {
			judged.Owed = true
		}
		if j.notKept(ctx, judged) == "" {
			kept = append(kept, e)
		}
	}
	return kept
}

// restoreOne makes the entry's session again, and says why it couldn't, marked
// forGood when no retry can help. A name Create refuses is never tried, nor a
// session whose folder is out of reach. The session's hydrating flag goes up
// first, keeping the saver off it until the helper has replayed its transcript,
// and a session whose flag can't be looked for or raised is not made.
func (r *run) restoreOne(ctx context.Context, e sessionindex.Entry) error {
	if err := unmakeable(e, r.backend.ValidateName); err != nil {
		return err
	}
	dir, err := r.startOf(e)
	if err != nil {
		return forGood(err)
	}
	if err := r.raise(e.Name); err != nil {
		return fmt.Errorf("raise its hydrating flag: %w", err)
	}
	s, err := r.backend.Create(ctx, e.Name, dir, r.command(e))
	switch {
	case errors.Is(err, backend.ErrUnsupportedProtocol):
		return r.unsupported(e.Name, err)
	case err != nil:
		s, err = r.madeAnyway(ctx, e.Name, err)
	case s.Created.IsZero():
		s, err = r.unconfirmed(ctx, e.Name)
	}
	if err != nil {
		return err
	}
	r.restored(e, s)
	return nil
}

// raise raises the session's hydrating flag, remembered as this run's unless
// it was up already: one raised before the run is another's to lower.
func (r *run) raise(name string) error {
	up, err := state.Hydrating.Exists(r.dir, name)
	if err != nil || up {
		return err
	}
	if err := state.Hydrating.Set(r.dir, name); err != nil {
		return err
	}
	r.raised[name] = true
	return nil
}

// madeAnyway looks up the session a Create that failed may have made all the
// same, as one that timed out waiting for it to answer has, and judges it.
func (r *run) madeAnyway(ctx context.Context, name string, createErr error) (backend.Session, error) {
	live, err := r.holder(context.WithoutCancel(ctx), name)
	return r.judge(name, live, err, createErr)
}

// errUnconfirmed is a Create that said it made its session but read no
// creation of it.
var errUnconfirmed = errors.New("zmx reported the session made, but it never answered")

// unconfirmed looks up again the session a Create reported made but read no
// creation of, and judges it. zmx reports a session made before its daemon
// has the session's pty, so one that couldn't have it was never made.
func (r *run) unconfirmed(ctx context.Context, name string) (backend.Session, error) {
	live, err := backend.AskAgain(ctx, r.backend, name, r.wait)
	return r.judge(name, live, r.listing.settled(context.WithoutCancel(ctx), err), errUnconfirmed)
}

// judge settles a session a Create may have made, by the session the lookup
// found holding its name, live, or the error it gave, settled, cause saying
// why the Create alone couldn't. A session running restore's helper for the
// name is restored, its flag the helper's to lower. Any other session holding
// the name, under it or under another spelling, is not restore's, so that is
// a failure for good, and its flag comes down whoever raised it: left up, it
// would keep the saver off that session for good. With no session under the
// name the failure may pass, and only a flag this run raised comes down. A
// session that can't be looked up may be the helper's, so its flag stays.
func (r *run) judge(name string, live backend.Session, err, cause error) (backend.Session, error) {
	switch {
	case err == nil && r.RunsHelper(live):
		return live, nil
	case err == nil:
		r.lowerHydrating(name)
		return backend.Session{}, forGood(fmt.Errorf("%w; the session holding its name runs %s, not restore's helper", cause, proctable.Describe(live.PID)))
	case heldAs(err):
		r.lowerHydrating(name)
		return backend.Session{}, forGood(fmt.Errorf("%w; %w", cause, err))
	case errors.Is(err, backend.ErrNoSuchSession):
		if r.raised[name] {
			r.lowerHydrating(name)
		}
		return backend.Session{}, cause
	}
	return backend.Session{}, fmt.Errorf("%w; can't tell whether it was made: %w", cause, err)
}

// unsupported stops the run on a Create the backend refused because the
// session it made speaks a protocol Portal doesn't support: every Create
// after it would make another. It is a failure for good, never looked up
// again: a retry would remake the name, or restore a session the backend
// couldn't end. Only a flag this run raised comes down, as for a session that
// isn't there.
func (r *run) unsupported(name string, err error) error {
	if r.raised[name] {
		r.lowerHydrating(name)
	}
	r.res.Unsupported = err
	return forGood(err)
}

// holder is the session holding the name, asked for a second time a probe's
// ceiling after a first answer of none: a Create cut short once zmx has forked
// the session's daemon, before its socket listens, leaves a session that
// answers to no one yet.
func (r *run) holder(ctx context.Context, name string) (backend.Session, error) {
	live, err := r.listing.session(ctx, name)
	if errors.Is(err, backend.ErrNoSuchSession) && !heldAs(err) {
		_ = r.wait(ctx, backend.RecheckAfter)
		live, err = r.listing.session(ctx, name)
	}
	return live, err
}

// forGoodError marks a failure no retry within the bootstrap can clear: a name
// Create refuses, one another session holds, a session of a protocol Portal
// doesn't support, or one whose folder is out of reach.
type forGoodError struct{ error }

func (e forGoodError) Unwrap() error { return e.error }

func forGood(err error) error { return forGoodError{err} }

func isForGood(err error) bool {
	_, ok := errors.AsType[forGoodError](err)
	return ok
}

// heldAs reports whether err, a lookup's answer as settled reads it, is that a
// live session holds the name only under another spelling.
func heldAs(err error) bool {
	_, ok := errors.AsType[*backend.HeldAsError](err)
	return ok
}

// restored records the session's creation as the entry's own, under the
// commit lock every writer of the index holds, still owed a restore until its
// helper finishes. A session reporting no creation records none: the hydrate
// helper's claim records it.
func (r *run) restored(e sessionindex.Entry, s backend.Session) {
	r.res.Restored++
	r.made = append(r.made, made{read: e, live: s})
	if _, err := sessionindex.Update(r.dir, via, func(idx *sessionindex.Index) error {
		idx.Restored(e, s.Created, s.PID)
		return nil
	}); err != nil {
		r.warn("record session creation failed", e.Name, "error", err)
	}
	r.logger.Debug("session restored", "session", e.Name, "path", r.starts[foldersOf(e)].dir)
}

func (r *run) lowerHydrating(name string) {
	if _, err := state.Hydrating.Clear(r.dir, name); err != nil {
		r.warn("clear hydrating flag failed", name, "error", err)
	}
}

// warn logs a warning about the named session, which the run's summary
// counts as anomalous.
func (r *run) warn(msg, name string, attrs ...any) {
	r.anomalous++
	r.logger.Warn(msg, append([]any{"session", name}, attrs...)...)
}

// command is the hydrate helper's argv for the entry's session, naming its
// transcript only when it has one to replay, and saying to wait for a terminal
// only when one is about to attach.
func (r *run) command(e sessionindex.Entry) []string {
	argv := r.helper(e.Name)
	if r.opened {
		argv = append(argv, awaitTerminalFlag)
	}
	if r.unopened {
		argv = append(argv, unopenedFlag)
	}
	if file, ok := r.transcript(e); ok {
		argv = append(argv, fileFlag, file)
	}
	return argv
}

// The hydrate helper's flags beside its session: the transcript it replays,
// that a terminal is about to attach, which it waits for, and that nobody is
// opening the session.
const (
	fileFlag          = "--file"
	awaitTerminalFlag = "--await-terminal"
	unopenedFlag      = "--unopened"
)

// helper is the hydrate helper's argv for the named session, before the flags
// it may take besides.
func (r *Restorer) helper(name string) []string {
	return helperAt(r.exe, name)
}

// helperAt is the hydrate helper's argv for the named session run by the
// portal at exe, before the flags it may take besides.
func helperAt(exe, name string) []string {
	return []string{exe, "state", "hydrate", "--session", name}
}

// RunsHelper reports whether s was made running the hydrate helper restore
// gives every session it restores, for s's own name, followed by its other
// flags, or any others, or none: such a session's hydrating flag is its
// helper's to lower, never restore's or a sweep's. Any binary named portal
// counts, wherever it is: a session restored by one at another path, a dev
// build or another install, keeps its flag under this one. The path is read
// from s's command as reported, as the words before one of its spaces, and
// counts only when the helper run from it would be reported as s's command is:
// so the words `env X=1 /x/portal`, which that path's own argument would show
// quoted, name no portal. zmx reports a session's command as it was made, so a
// helper that has handed the session to its shell still counts.
func (r *Restorer) RunsHelper(s backend.Session) bool {
	for end := 0; end <= len(s.Command); end++ {
		if end < len(s.Command) && s.Command[end] != ' ' {
			continue
		}
		if path, ok := portalPath(s.Command[:end]); ok && r.backend.CommandBegins(s.Command, helperAt(path, s.Name)) {
			return true
		}
	}
	return false
}

// portalPath is the path word, one argument as the backend shows it, names,
// quoted or not, and whether that path is a binary named portal.
func portalPath(word string) (string, bool) {
	path := word
	if quoted, ok := strings.CutPrefix(word, "'"); ok {
		path = strings.ReplaceAll(strings.TrimSuffix(quoted, "'"), `'\''`, "'")
	}
	return path, filepath.Base(path) == exeName
}

// transcript is the file holding the entry's saved transcript, and whether
// the helper should replay it: it exists, or can't be looked for, a failure
// the helper records when it opens it. A file the entry names that is no
// transcript of its session is never read.
func (r *run) transcript(e sessionindex.Entry) (string, bool) {
	if e.ScrollbackFile == "" {
		return "", false
	}
	path, err := state.ScrollbackPath(r.dir, e)
	if err != nil {
		r.warn("scrollback file refused", e.Name, "path", e.ScrollbackFile, "error", err)
		return "", false
	}
	_, err = os.Stat(path)
	return path, !errors.Is(err, fs.ErrNotExist)
}
