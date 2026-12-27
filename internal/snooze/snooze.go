// Package snooze ends a live session and leaves it asleep: saved, and made
// again as it was when it is next opened. It is the one way Portal puts a
// session to sleep, whatever asks for it. The entry is marked before the
// session is ended, so a snooze cut short at any step loses nothing, and the
// mark comes back off a session the snooze couldn't end, so the user's close of
// it later is still a close.
package snooze

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

var logger = log.For("sessions")

var (
	// ErrUnsaved refuses a live session whose own entry the index doesn't hold,
	// as one the saver hasn't come to. Ended, it would have nothing to come back
	// from.
	ErrUnsaved = errors.New("Portal hasn't saved it yet") //nolint:staticcheck // shown to the user as it stands
	// ErrUnconfirmed is a session told to end that was still there after: it may
	// end yet, and is left marked to be asleep if it does.
	ErrUnconfirmed = errors.New("it was told to end and hasn't")
	// ErrUntold is a session that wasn't snoozed, and that by then didn't answer
	// to say whether it runs on: the error that matches it reads as why.
	ErrUntold = errors.New("nothing says whether it is still running")
	// ErrUnmarked is a session that ended with its entry's mark taken off, and
	// that couldn't be marked again: with nothing saying a snooze ended it, the
	// saver takes its end for the user's close.
	ErrUnmarked = errors.New("Portal couldn't record it as asleep") //nolint:staticcheck // shown to the user as it stands
	// ErrKilled is a session a kill ended while it was being snoozed: it is gone
	// for good.
	ErrKilled = errors.New("it was killed meanwhile")
)

// untold is an error that matches ErrUntold as well as why.
type untold struct{ error }

func (e untold) Unwrap() []error { return []error{ErrUntold, e.error} }

// Sessions is what a snooze asks of the backend.
type Sessions interface {
	Session(ctx context.Context, name string) (backend.Session, error)
	WorkDir(ctx context.Context, name string) (string, error)
	Kill(ctx context.Context, name string) error
}

// Capture is a session's last scrollback, saved to its files: Name has its
// entry in the index name them, and Landed, once that write has, removes what it
// left unnamed.
type Capture interface {
	Name(idx *sessionindex.Index)
	Landed()
}

// Index is the session index, written as sessionindex.UpdateThen writes it.
type Index interface {
	Read() (sessionindex.Index, error)
	UpdateThen(via string, fn func(*sessionindex.Index) error, landed func(sessionindex.Outcome) error) (sessionindex.Outcome, error)
}

// Hooks is what a snooze asks of the resume hooks.
type Hooks interface {
	Load(via hooks.Via) (hooks.Snapshot, error)
	RemoveLeft(event hooks.Event, shown map[string]hooks.Registration, via hooks.Via) ([]string, error)
}

// Config is what a Snoozer works on.
type Config struct {
	Backend Sessions
	// StateDir is the state directory, for the session's flags.
	StateDir string
	Index    Index
	Hooks    Hooks
	// Save saves what live shows, a last time, as the saver does. Nil saves
	// nothing, for a session whose screen isn't its own.
	Save func(ctx context.Context, live backend.Session) Capture
	// Left reports whether the program the session's resume command belongs to
	// has gone, which takes the command with it. Nil is one still there.
	Left func(ctx context.Context, session string) (bool, error)
	// WorkDir is the directory to reopen the session in while its resume
	// command stays, empty to keep the one recorded. Nil keeps it whether the
	// command stays or not, for a session that has done no work where it is.
	WorkDir func(ctx context.Context, session string) (string, error)
	// Lock takes the lock every take of the session holds, so nothing attaches
	// the session as it ends: zmx's attach would make a new one of its name.
	Lock func(ctx context.Context, session string) (release func(), err error)
	// Refuse is why live, as read under that lock, is to be left running, and nil
	// when it isn't: Snooze's error, as it stands. It takes no longer than
	// RefuseWait. Nil refuses none.
	Refuse func(live backend.Session) error
	// OtherSaver reports whether the saver in charge may be another build's. One
	// from before sessions slept repays the entry of a session it listed, marked
	// asleep since or not, and drops it once repaid, but for a session whose
	// hydrating flag is up. Nil is one that isn't.
	OtherSaver func() bool
	// By is what the entry records as having left the session asleep: a snooze,
	// or a stop where nobody asked for one.
	By sessionindex.AsleepBy
	// Marked is told of the index as the session is marked asleep in it, at at.
	// Nil hears nothing.
	Marked func(idx *sessionindex.Index, at time.Time)
	// Via is the surface the snooze came from: cli, tui or internal.
	Via string
	Now func() time.Time
}

// Snoozer snoozes sessions, one or several at once.
type Snoozer struct{ cfg Config }

// New is a Snoozer working on cfg, of which only Save, Left, WorkDir, Refuse,
// OtherSaver, Marked and Now may be nil.
func New(cfg Config) Snoozer {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return Snoozer{cfg: cfg}
}

// Snooze ends the live session name and leaves it asleep. One left asleep
// already is no failure, and Portal's own are no session found, as every
// listing hides them. An error says why alone, for the caller to say of which
// session. On any but ErrKilled and ErrUnmarked the session is as it was, but
// for a resume command whose program had gone, or, on ErrUnconfirmed, may yet
// end and be asleep, or, on ErrUntold, may have ended by itself. Nothing is
// marked once ctx has ended, but a session marked by then is settled all the
// same.
func (s Snoozer) Snooze(ctx context.Context, name string) error {
	if backend.IsPortalOwned(name) {
		return backend.ErrNoSuchSession
	}
	release, err := s.cfg.Lock(ctx, name)
	if err != nil {
		return err
	}
	defer release()

	live, err := s.cfg.Backend.Session(ctx, name)
	if errors.Is(err, backend.ErrNoSuchSession) && s.asleep(name) {
		return nil
	}
	if err == nil && s.cfg.Refuse != nil {
		err = s.cfg.Refuse(live)
	}
	if err != nil {
		return err
	}
	sn := &snooze{Config: s.cfg, live: live}
	if err := sn.run(ctx); err != nil {
		return err
	}
	op := "snoozed"
	if s.cfg.By == sessionindex.AsleepByStop {
		op = "stopped"
	}
	logger.Info(op, "op", op, "session", name, "via", s.cfg.Via)
	return nil
}

// asleep reports whether the named session was left asleep already.
func (s Snoozer) asleep(name string) bool {
	idx, err := s.cfg.Index.Read()
	if err != nil {
		return false
	}
	e, ok := idx.Lookup(name)
	return ok && e.LeftAsleep()
}

// snooze is one snooze of live, under its take lock.
type snooze struct {
	Config
	live backend.Session
	// another is an earlier snooze of the session that died, or whose kill was
	// never confirmed, less than its flag's life ago: that kill may land yet,
	// whatever becomes of this one's.
	another bool
	// marked is the entry marked asleep, the write landed.
	marked bool
	// flagged is a hydrating flag that is a snooze's, this one's or an earlier
	// one's, and unraised one this snooze has yet to raise.
	flagged, unraised bool
}

func (s *snooze) run(ctx context.Context) error {
	if err := s.raise(); err != nil {
		return err
	}
	last := s.save(ctx)
	if err := s.mark(ctx, last); err != nil {
		if !s.another {
			s.lower()
		}
		if s.marked {
			s.unmark()
		}
		return err
	}
	return s.settle(ctx, s.Backend.Kill(ctx, s.live.Name))
}

// raise raises the session's snoozing flag.
func (s *snooze) raise() error {
	s.another = state.Snoozing.Raised(s.StateDir, s.live.Name)
	return state.Snoozing.Set(s.StateDir, s.live.Name)
}

// lower lowers the flag. One that can't be lowered lapses.
func (s *snooze) lower() {
	if _, err := state.Snoozing.Clear(s.StateDir, s.live.Name); err != nil {
		s.warn("its snoozing flag stays up until it lapses", err)
	}
}

// planShield settles whether the session's hydrating flag is a snooze's, and
// whether this one is to raise it: it does where another build's saver may be in
// charge, unless the flag is up already.
func (s *snooze) planShield(idx *sessionindex.Index) error {
	e, _ := idx.Lookup(s.live.Name)
	s.flagged = e.Asleep.Flagged
	if s.OtherSaver == nil || !s.OtherSaver() {
		return nil
	}
	up, err := state.Hydrating.Exists(s.StateDir, s.live.Name)
	s.unraised = err == nil && !up
	s.flagged = s.flagged || s.unraised
	return err
}

// shield raises the flag planShield settled on, the mark having landed and the
// commit lock held still. That saver reads the flag under the lock, so no poll of
// its finds the mark without it, and a snooze that dies between the two leaves a
// live session marked, which any saver that knows of sleep takes back, never one
// flagged that nothing says a snooze flagged. The flag outlives the snooze, since
// a poll that listed the session may be some way from its commit, and is for the
// helper that brings the session back to lower, as any restore's is.
func (s *snooze) shield() error {
	if !s.unraised {
		return nil
	}
	return state.Hydrating.Set(s.StateDir, s.live.Name)
}

func (s *snooze) lowerHydrating() {
	if _, err := state.Hydrating.Clear(s.StateDir, s.live.Name); err != nil {
		s.warn("its hydrating flag stays up, so it isn't saved until it ends", err)
	}
}

func (s *snooze) save(ctx context.Context) Capture {
	if s.Save == nil {
		return unsaved{}
	}
	return s.Save(ctx, s.live)
}

// unsaved is the capture of a session whose screen isn't its own.
type unsaved struct{}

func (unsaved) Name(*sessionindex.Index) {}
func (unsaved) Landed()                  {}

// mark records the session as asleep, before it is ended, with its last
// scrollback and the directory to reopen it in. A resume command whose program
// has gone is removed ahead of that, since the directory follows whether it
// was. Cut short between the two, it leaves the session running with the
// command gone, as the saver leaves any whose program was left. The flag's life
// begins afresh with the mark, so the kill has all of it to land in. With no
// entry to mark, the capture's files go as a poll's do.
func (s *snooze) mark(ctx context.Context, last Capture) error {
	dir := s.workDir(ctx, s.removeLeft(ctx))
	marked := false
	_, err := s.Index.UpdateThen(s.Via, func(idx *sessionindex.Index) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err := state.Snoozing.Set(s.StateDir, s.live.Name); err != nil {
			return err
		}
		last.Name(idx)
		if err := s.planShield(idx); err != nil {
			return err
		}
		marked = s.markIn(idx)
		if marked && dir != "" {
			idx.RecordCwd(s.live.Name, dir)
		}
		return nil
	}, func(sessionindex.Outcome) error {
		last.Landed()
		s.marked = marked
		if !marked {
			return nil
		}
		return s.shield()
	})
	if err != nil || marked {
		return err
	}
	return s.unheld(ctx)
}

// unheld is why the index holds no entry of the session to mark, by the session
// asked again: a kill ends it before it removes its entry, so one still live was
// never saved. One that never answers may be either.
func (s *snooze) unheld(ctx context.Context) error {
	now, err := s.awaitAnswer(ctx)
	switch {
	case errors.Is(err, backend.ErrNoSuchSession), err == nil && !s.isLive(now):
		return ErrKilled
	case err != nil:
		return untold{err}
	}
	return ErrUnsaved
}

func (s *snooze) markIn(idx *sessionindex.Index) bool {
	at := s.Now()
	marked := idx.Sleep(s.live.Name, s.live.Created, s.live.PID, sessionindex.Asleep{At: at, By: s.By, Flagged: s.flagged})
	if marked && s.Marked != nil {
		s.Marked(idx, at)
	}
	return marked
}

// workDir is the directory to reopen the session in, empty to keep the one
// recorded, as when it can't be read. A resume command that stays runs where
// its program works, or worked last. With the one of a program left removed, it
// is where the session's work runs now, whoever left it having moved since.
func (s *snooze) workDir(ctx context.Context, removed bool) string {
	if s.WorkDir == nil {
		return ""
	}
	read := s.WorkDir
	if removed {
		read = s.Backend.WorkDir
	}
	dir, err := read(ctx, s.live.Name)
	if err != nil {
		s.warn("its last recorded directory stands", err)
		return ""
	}
	return dir
}

// removeLeft removes the session's resume command when its program has gone,
// and reports whether it did: not while the program runs, nor when nothing can
// tell, nor when the store, which logs it, can't. The command is read before it
// is judged and removed only as it was read, so one registered meanwhile stays.
func (s *snooze) removeLeft(ctx context.Context) bool {
	if s.Left == nil {
		return false
	}
	held, err := s.Hooks.Load(s.hookVia())
	if err != nil {
		s.warn("its resume command stays", err)
		return false
	}
	registered, ok := held[s.live.Name][hooks.EventOnResume.String()]
	if !ok {
		return false
	}
	left, err := s.Left(ctx, s.live.Name)
	if err != nil {
		s.warn("its resume command stays", err)
		return false
	}
	if !left {
		return false
	}
	removed, _ := s.Hooks.RemoveLeft(hooks.EventOnResume, map[string]hooks.Registration{s.live.Name: registered}, s.hookVia())
	return len(removed) > 0
}

func (s *snooze) hookVia() hooks.Via { return state.HookVia(s.Via) }

// settle settles the marked session by what is known of its kill, which failed
// with killed. One that failed is judged on the session read again, since it may
// have ended all the same: a kill never sent can't land later, so the mark comes
// off at once, and one sent may, so the mark and the flag stay, and the saver
// takes the mark off if the session is still there once the flag lapses. Either
// way the caller's context, which may be what stopped the kill, no longer
// counts.
func (s *snooze) settle(ctx context.Context, killed error) error {
	if killed == nil || errors.Is(killed, backend.ErrNoSuchSession) {
		return s.ended()
	}
	now, err := s.awaitAnswer(context.WithoutCancel(ctx))
	switch {
	case errors.Is(err, backend.ErrNoSuchSession), err == nil && !s.isLive(now):
		return s.ended()
	case s.another || !errors.Is(killed, backend.ErrKillUnsent):
		return fmt.Errorf("%w: %w", ErrUnconfirmed, killed)
	case err != nil:
		// It may have ended, so the mark is the saver's to take off, on finding
		// the session there.
		s.lower()
		return untold{killed}
	}
	s.lower()
	if s.flagged {
		s.lowerHydrating()
	}
	s.unmark()
	return killed
}

// awaitAnswer is the session read again, asked for up to AnswerWait while it
// doesn't answer: zmx closes a session's socket a moment before the session goes,
// and turns away or cuts off whoever asks between the two.
func (s *snooze) awaitAnswer(ctx context.Context) (backend.Session, error) {
	deadline := time.Now().Add(AnswerWait)
	for {
		now, err := s.Backend.Session(ctx, s.live.Name)
		if !errors.Is(err, backend.ErrTimeout) || !time.Now().Before(deadline) || backend.Pause(ctx, answerPoll) != nil {
			return now, err
		}
	}
}

func (s *snooze) isLive(now backend.Session) bool {
	return now.Created.Equal(s.live.Created) && now.PID == s.live.PID
}

// unmark takes the mark back off a session known to be live, and no kill of it
// on its way. One it can't take off, the saver does.
func (s *snooze) unmark() {
	_, err := s.Index.UpdateThen(s.Via, func(idx *sessionindex.Index) error {
		idx.Wake(s.live.Name, s.live.Created, s.live.PID, state.ClaimRule(s.StateDir, nil))
		return nil
	}, nil)
	if err != nil {
		s.warn("it stays marked asleep until the saver's next poll", err)
	}
}

// ended lowers the flag of the session, which has ended, and makes sure its
// entry says so. A snooze held up longer than its flag lasts, as by the machine
// sleeping, may have had its mark taken off by the saver, the session still
// live, and is marked again. An entry gone went to a kill.
func (s *snooze) ended() error {
	defer s.lower()
	idx, err := s.Index.Read()
	if err != nil {
		s.warn("its mark couldn't be checked", err)
		return nil
	}
	e, held := idx.Lookup(s.live.Name)
	switch {
	case !held:
		return ErrKilled
	case e.LeftAsleep() || !e.SameCreation(s.live.Created, s.live.PID):
		return nil
	}
	if _, err = s.Index.UpdateThen(s.Via, func(idx *sessionindex.Index) error {
		s.markIn(idx)
		return nil
	}, nil); err != nil {
		return fmt.Errorf("%w: %w", ErrUnmarked, err)
	}
	return nil
}

func (s *snooze) warn(detail string, err error) {
	logger.Warn("snooze incomplete", "op", "snooze", "session", s.live.Name, "detail", detail, "error", err, "via", s.Via)
}
