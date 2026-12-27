// Package saver is one poll of the saver's cycle: it keeps sessions.json in
// step with the backend's live sessions, dropping the entries of sessions that
// ended and the resume commands of programs that were left, and saves each
// session's scrollback, or the last screen of the full-screen program it runs,
// beside its entry. Nothing here runs a poll; `portal state daemon` does, on a
// tick, and flushes once as it shuts down.
package saver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// via is the surface every index write a poll makes records.
const via = "internal"

var logger = log.For("sessions")

// SessionName is the session `portal state daemon` runs in, one of Portal's
// own.
const SessionName = "_portal-saver"

// PollEvery is how far apart the daemon's polls are.
const PollEvery = 5 * time.Second

// PollEveryEnv names how far apart, as state.SandboxDuration reads it, an
// integration build's daemon polls in place of PollEvery, so a test of what a
// poll does need not wait for one. It polls on its tick, a second apart, and a
// tick that polls does nothing else: named no longer than a tick, it leaves
// none for the project cleanup or the hook sweep, and named between one and
// two, polls and those alternate. Nothing in a production build reads it.
const PollEveryEnv = "PORTAL_TEST_POLL_EVERY"

// ErrRestoring is the stand-down of a poll or a flush that found a bootstrap
// restoring sessions.
var ErrRestoring = errors.New("a restore is in progress")

// Result is what a poll or a flush did, once its write to the index landed:
// the entries it claimed, making, adopting, replacing or filling one in; the
// entries of ended sessions it dropped; the sessions whose scrollback or screen
// it saved and named; and the files in the scrollback directory no entry names
// it removed.
type Result struct {
	Claimed, Dropped, Captured, Removed int
}

// Quiet reports whether it did nothing.
func (r Result) Quiet() bool { return r == Result{} }

// Config is what a Saver works over.
type Config struct {
	// Backend holds the sessions the saver keeps.
	Backend backend.Backend
	// StateDir is the state directory holding sessions.json and what Portal
	// keeps beside each entry.
	StateDir string
	// Hooks is the store whose resume hooks go with the entries a poll drops
	// or replaces, and with the programs left that handed them over; nil keeps
	// every hook.
	Hooks *hooks.Store
	// Owners judges the programs the resume commands belong to: whether one was
	// left, and where one works.
	Owners hookowner.Judge
	// Now is the saver's clock, which the drop timing, every throttle and the
	// captures' budget are measured on; nil is time.Now.
	Now func() time.Time
}

// Saver runs the saver's polls. Between them it remembers, for its own run
// alone, when each entry went missing, what the last poll found with each
// session's terminal, and what each session's scrollback held
// when last saved. It is not safe for concurrent use.
type Saver struct {
	backend    backend.Backend
	dir        string
	hooks      *hooks.Store
	owners     hookowner.Judge
	now        func() time.Time
	drops      *drops
	leavers    *leavers
	looks      *looks
	scrollback *scrollback
}

// New returns a Saver over cfg that remembers nothing yet, so its first poll
// takes every entry missing as newly missing and writes every session's
// scrollback once.
func New(cfg Config) *Saver {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	s := &Saver{
		backend:    cfg.Backend,
		dir:        cfg.StateDir,
		hooks:      cfg.Hooks,
		owners:     cfg.Owners,
		now:        now,
		drops:      newDrops(),
		looks:      newLooks(),
		scrollback: &scrollback{backend: cfg.Backend, dir: cfg.StateDir, now: now, creations: map[string]creation{}},
	}
	s.leavers = newLeavers(cfg.Hooks, cfg.Owners, s.entries)
	return s
}

// Poll runs one poll. It does nothing while the restoring flag is raised,
// returning ErrRestoring, or can't be read, nor when the listing fails.
// Otherwise it removes the resume command of each program that was left, and
// saves the listed sessions' scrollback, outside the commit lock, then under it
// claims each session that answers, records where it works and what has its
// terminal, drops the entries of sessions that ended, marking owed a restore
// those of a mass vanish instead, names what was saved, and names no screen for a
// session found back on its main one.
// What a drop or a replace dropped is forgotten before the lock goes. It
// returns what it did, nothing when it fails. One ctx's end cuts short names
// what it had saved, removes what that leaves unnamed and does nothing more,
// since the session may have gone by the time a flush asks for it again. It
// returns ctx's cause with what it did, or why it couldn't.
func (s *Saver) Poll(ctx context.Context) (Result, error) {
	l, err := s.begin(ctx)
	if err != nil {
		return Result{}, err
	}
	s.drops.seen(l)
	if ctx.Err() == nil {
		l.found = s.lookAt(ctx, l)
	}
	began := s.entries()
	captures := s.scrollback.capture(ctx, l, began)
	if ctx.Err() != nil && !slices.ContainsFunc(captures, func(c capture) bool { return c.file != "" }) {
		return Result{}, context.Cause(ctx)
	}
	return s.commit(ctx, l, began, captures)
}

// entries is the index's entries by session, as a poll's captures begin or once
// it has found programs gone: none when it can't be read, which fails the poll's
// commit. Nothing is decided by it but which sessions a snooze withholds from
// the captures, which programs one ended, and whether an entry gone by the
// commit was there to go.
func (s *Saver) entries() map[string]sessionindex.Entry {
	idx, err := sessionindex.Read(s.dir)
	if err != nil {
		return nil
	}
	return bySession(idx.Entries())
}

func bySession(entries []sessionindex.Entry) map[string]sessionindex.Entry {
	by := make(map[string]sessionindex.Entry, len(entries))
	for _, e := range entries {
		by[e.Name] = e
	}
	return by
}

// Flush saves, once, the scrollback or screen of each session of the index
// that answers and differs from the one its entry last named, for a daemon
// shutting down, which may be killed at any moment: it names each file in the
// index as it writes it, under the rules a poll names by, so what it saved
// before then is kept. It asks them a few at a time, with no limit but ctx's
// and none of a poll's spacing, so one that doesn't answer holds up only
// itself, and names what it saved whatever ctx says by then. It claims and drops
// nothing, clears no saved screen, and removes only a file its naming leaves
// with no entry naming it. It stands down as a poll does, and returns what it
// named, with the first failure to name one.
func (s *Saver) Flush(ctx context.Context) (Result, error) {
	if err := s.standDown(); err != nil {
		return Result{}, err
	}
	s.saw(s.now())
	idx, err := sessionindex.Read(s.dir)
	if err != nil {
		return Result{}, fmt.Errorf("read the session index: %w", err)
	}
	entries := slices.DeleteFunc(idx.Entries(), func(e sessionindex.Entry) bool { return !s.keeps(e.Name) })
	began := bySession(entries)
	var named []capture
	var failed error
	s.scrollback.flush(ctx, entries, func(c capture) {
		done, err := s.name(c, began)
		if done {
			named = append(named, c)
		}
		if failed == nil {
			failed = err
		}
	})
	s.scrollback.saved(named)
	return Result{Captured: len(named)}, failed
}

// begin lists the sessions for a poll, unless it stands down.
func (s *Saver) begin(ctx context.Context) (listing, error) {
	if err := s.standDown(); err != nil {
		return listing{}, err
	}
	return s.list(ctx)
}

// standDown is why a poll or a flush does nothing: the restoring flag is
// raised or can't be read.
func (s *Saver) standDown() error {
	switch restoring, err := state.Restoring.Exists(s.dir); {
	case err != nil:
		return fmt.Errorf("read the restoring flag: %w", err)
	case restoring:
		return ErrRestoring
	}
	return nil
}

// keeps reports whether the saver keeps the session named name: none of
// Portal's own, nor one made outside Portal under a name Create refuses, which
// could never be restored.
func (s *Saver) keeps(name string) bool {
	return !backend.IsPortalOwned(name) && s.backend.ValidateName(name) == nil
}

// listing is one successful List, taken between at and ended: every name it
// shows, and the sessions among them a poll claims and captures, those the
// saver keeps that answered.
type listing struct {
	at, ended time.Time
	names     map[string]bool
	answered  []backend.Session
	// found is where each of answered works and what has its terminal, to record:
	// none of either where what is recorded stands.
	found backend.Found
}

func (s *Saver) list(ctx context.Context) (listing, error) {
	l := listing{at: s.now()}
	sessions, err := s.backend.List(ctx)
	if err != nil {
		return listing{}, fmt.Errorf("list sessions: %w", err)
	}
	l.ended = s.now()
	s.saw(l.ended)
	l.names = make(map[string]bool, len(sessions))
	for _, live := range sessions {
		l.names[live.Name] = true
		if live.Answered && s.keeps(live.Name) {
			l.answered = append(l.answered, live)
		}
	}
	return l, nil
}

// saw records that the saver, running, saw the sessions at at.
func (s *Saver) saw(at time.Time) {
	if err := state.SaverSaw(s.dir, state.Sighting{At: at, Boot: state.BootID()}); err != nil {
		logger.Debug("saw-unrecorded", "op", "saw-unrecorded", "error", err, "via", via)
	}
}

// lookAt removes the resume command of each program that was left, and returns
// the directory to reopen each of l's sessions in, and what has its terminal,
// read from the processes, since a program can move and tell nobody. One left
// out keeps what is recorded: every directory is while the resume commands can't
// be read, which say whose to read and which programs were left.
func (s *Saver) lookAt(ctx context.Context, l listing) backend.Found {
	held := hooks.Snapshot{}
	var unread error
	if s.hooks != nil {
		held, unread = s.hooks.Load(hooks.ViaInternal)
	}
	found, err := s.owners.FindWork(ctx, s.backend, held, l.answered)
	if err != nil {
		logger.Debug("dirs-skipped", "op", "dirs-skipped", "detail", "what the sessions run can't be read", "error", err, "via", via)
	}
	s.nameReporters(l.answered, found)
	if unread != nil {
		logger.Debug("left-skipped", "op", "left-skipped", "detail", "the resume commands can't be read", "error", unread, "via", via)
		found.Dirs = nil
		return found
	}
	s.leavers.look(l, held, s.now)
	return found
}

// nameReporters gives what found has with each session's terminal the program
// there that reports what it is doing. With what they report unread, none does.
func (s *Saver) nameReporters(sessions []backend.Session, found backend.Found) {
	records, err := agents.Load(s.dir)
	if err != nil {
		logger.Debug("reporters-skipped", "op", "reporters-skipped", "error", err, "via", via)
	}
	for _, live := range sessions {
		if has := found.Foregrounds[live.Name]; has.Program != "" {
			has.Reporter = records.Reporter(live.Name, live.Created, live.PID, found.Programs[live.Name])
			found.Foregrounds[live.Name] = has
		}
	}
}

// commit makes every decision on the index as read under the commit lock: the
// listing, taken outside it, may be stale by then, as a kill, rename, mint or
// restore can have landed since. What goes with an entry dropped, and the
// files no entry names, are removed before the lock goes, against the index as
// written.
//
// A commit whose ctx has ended by the time it holds the lock names captures,
// removes what that leaves unnamed and does nothing more, returning ctx's
// cause: the daemon's shutdown bound could otherwise end the process between a
// drop's write and the forgetting that goes with it, and a program the shutdown
// ended looks like one that left its screen by itself. One that held the lock
// first finishes, within the bound.
func (s *Saver) commit(ctx context.Context, l listing, began map[string]sessionindex.Entry, captures []capture) (Result, error) {
	rule := state.ClaimRule(s.dir, s.backend.ValidateName)
	var result Result
	var written naming
	var judged verdict[string]
	var named, back []capture
	var cut error
	_, err := sessionindex.UpdateThen(s.dir, via, func(idx *sessionindex.Index) error {
		written = namingIn(idx, began)
		if cut = context.Cause(ctx); cut != nil {
			named = s.scrollback.name(idx, captures)
			return nil
		}
		result.Claimed = s.claim(ctx, idx, l, rule)
		judged = s.drops.judge(idx, l, rule)
		owe(idx, judged.vanished, l.at)
		drop(idx, judged.due)
		s.scrollback.nameAgain(written, l.answered)
		named, back = s.scrollback.name(idx, captures), s.scrollback.clearScreens(idx, captures)
		return nil
	}, func(outcome sessionindex.Outcome) error {
		if dropped := outcome.Dropped(); len(dropped) > 0 {
			state.Forget(s.dir, s.hooks, via, dropped...)
		}
		s.scrollback.saved(named)
		s.scrollback.screensCleared(back)
		result.Dropped, result.Captured = len(outcome.Removed), len(named)
		result.Removed = s.scrollback.discard(written, captures)
		if cut == nil {
			s.drops.landed(judged, outcome.Removed, l)
			result.Removed += s.scrollback.clean(written.idx, l.at)
		}
		return nil
	})
	if err != nil {
		return Result{}, fmt.Errorf("update the session index: %w", err)
	}
	return result, cut
}

// name names, under the commit lock, the file of a flush's capture, reporting
// false when its session's entry no longer records the creation captured or
// Portal is restoring it. A file that leaves with no entry naming it, as the
// capture of a session killed since the flush began, with the entries began, is
// removed before the lock goes.
func (s *Saver) name(c capture, began map[string]sessionindex.Entry) (bool, error) {
	captures := []capture{c}
	var written naming
	named := false
	_, err := sessionindex.UpdateThen(s.dir, via, func(idx *sessionindex.Index) error {
		written = namingIn(idx, began)
		named = len(s.scrollback.name(idx, captures)) > 0
		return nil
	}, func(sessionindex.Outcome) error {
		s.scrollback.discard(written, captures)
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("update the session index: %w", err)
	}
	return named, nil
}
