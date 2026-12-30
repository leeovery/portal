// Package snooze ends a live session and leaves it asleep: saved, and made
// again as it was when it is next opened. It is the one way Portal puts a
// session to sleep, whatever asks for it. The entry is marked before the
// session is ended, so a snooze cut short at any step loses nothing, and the
// mark comes back off a session the snooze couldn't end, so the user's close of
// it later is still a close.
//
// A kill is a snooze with one step more: known to have ended, the session goes
// from the entries to the killed, still under its take lock, where nothing but
// its user opening it brings it back. Cut short before that, it is running or
// asleep, as a snooze leaves it.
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
	// ErrKilled is a session killed while it was being snoozed, or before a kill of
	// it began.
	ErrKilled = errors.New("it was killed meanwhile")
	// ErrUnkept is a session a kill ended that couldn't be moved to the killed: it
	// is asleep, where a snooze would have left it.
	ErrUnkept = errors.New("Portal couldn't put it under Killed") //nolint:staticcheck // shown to the user as it stands
	// ErrReopened is a session somebody opened again the moment a kill ended it.
	ErrReopened = errors.New("it was opened again meanwhile")
	// ErrNothingSaved is a session a kill ended with nothing saved of it to keep:
	// one that didn't answer, and that the saver had never come to.
	ErrNothingSaved = errors.New("nothing was saved of it")
)

// untold is an error that matches ErrUntold as well as why.
type untold struct{ error }

func (e untold) Unwrap() []error { return []error{ErrUntold, e.error} }

// Sessions is what a snooze asks of the backend.
type Sessions interface {
	Session(ctx context.Context, name string) (backend.Session, error)
	WorkDir(ctx context.Context, name string) (string, error)
	Kill(ctx context.Context, name string) error
	ValidateName(name string) error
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
	// Save saves what live shows, a last time, as the saver does.
	Save func(ctx context.Context, live backend.Session) Capture
	// Left reports whether the program the session's resume command belongs to
	// has gone, which takes the command with it. Nil is one still there.
	Left func(ctx context.Context, session string) (bool, error)
	// WorkDir is the directory to reopen the session in while its resume
	// command stays, empty to keep the one recorded.
	WorkDir func(ctx context.Context, session string) (string, error)
	// Lock takes the lock every take of the session holds, so nothing attaches
	// the session as it ends: zmx's attach would make a new one of its name.
	Lock func(ctx context.Context, session string) (release func(), err error)
	// Refuse is why live, as read under that lock, is to be left running, and nil
	// when it isn't: Snooze's error or Kill's, as it stands. It takes no longer than
	// RefuseWait. A Kill hands it one that doesn't answer by its name alone. Nil
	// refuses none.
	Refuse func(live backend.Session) error
	// Forget removes what Portal keeps beside entries a write of a Kill's dropped,
	// before the lock on the index goes.
	Forget func(dropped ...sessionindex.Entry)
	// Via is the surface the snooze or the kill came from: cli or tui.
	Via string
	Now func() time.Time
}

// Snoozer snoozes sessions and kills them, one or several at once.
type Snoozer struct{ cfg Config }

// New is a Snoozer working on cfg, of which only Left, Refuse and Now may be nil,
// and Forget where nothing is to be killed.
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
	logger.Info("snoozed", "op", "snoozed", "session", name, "via", s.cfg.Via)
	return nil
}

// Kill ends the running session name as Snooze does, and has it kept with the
// killed. One no entry is kept of yet gets its own first, so that it can be
// opened again; where none can be, as with the index unwritable or a name Portal
// could never restore, the session is left running and the error says why. One
// that doesn't answer is told to end all the same, and is kept only once it is
// known to have ended. Of the errors, on ErrReopened and ErrNothingSaved it has
// ended and isn't kept, on ErrUnkept it is asleep, on ErrUnconfirmed it may yet
// end and be asleep, or be gone where that matches ErrNothingSaved too, on
// ErrUntold it may have ended, asleep then too, and on any other it runs as it
// did. A session not running is ErrNoSuchSession, asleep or not: see KillAsleep.
func (s Snoozer) Kill(ctx context.Context, name string) error {
	if backend.IsPortalOwned(name) {
		return backend.ErrNoSuchSession
	}
	release, err := s.cfg.Lock(ctx, name)
	if err != nil {
		return err
	}
	defer release()

	k, err := s.toKill(ctx, name)
	if err != nil {
		return err
	}
	if err := k.run(ctx); err != nil {
		return err
	}
	k.killed()
	return nil
}

// toKill is the kill of the running session name, or why it is to be left
// running, with nothing of its changed yet. One is silent only once it has been
// asked twice: nothing can be saved of it then but what is saved already.
func (s Snoozer) toKill(ctx context.Context, name string) (*snooze, error) {
	live, err := backend.AskTwice(ctx, s.cfg.Backend.Session, name)
	silent := errors.Is(err, backend.ErrTimeout)
	switch {
	case silent:
		live = backend.Session{Name: name}
	case err != nil:
		return nil, err
	default:
		if err := state.ClaimRule(s.cfg.StateDir, s.cfg.Backend.ValidateName).Refusal(name, live.Created); err != nil {
			return nil, err
		}
	}
	if _, err := s.cfg.Index.Read(); err != nil {
		return nil, err
	}
	if s.cfg.Refuse != nil {
		if err := s.cfg.Refuse(live); err != nil {
			return nil, err
		}
	}
	return &snooze{Config: s.cfg, live: live, kill: true, silent: silent}, nil
}

// KillAsleep has the asleep session name kept with the killed. Its caller holds
// bootstrap.lock, under which nothing brings one back, and has found it not
// running since. One among them already is ErrKilled, and one nothing is saved of
// ErrNoSuchSession. A snoozing flag that is up is another's, which may be at work
// still, and stays up.
func (s Snoozer) KillAsleep(ctx context.Context, name string) error {
	if backend.IsPortalOwned(name) {
		return backend.ErrNoSuchSession
	}
	idx, err := s.cfg.Index.Read()
	if err != nil {
		return err
	}
	e, held := idx.Lookup(name)
	if _, killed := idx.LookupKilled(name); killed {
		return ErrKilled
	}
	if !held {
		return backend.ErrNoSuchSession
	}
	k := &snooze{Config: s.cfg, live: backend.Session{Name: name, Created: e.CreatedAt, PID: e.PID}, kill: true}
	if err := k.keep(ctx); err != nil {
		return err
	}
	k.killed()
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

// snooze is one snooze of live, under its take lock, or one kill.
type snooze struct {
	Config
	live backend.Session
	// kill is that the session is to be kept with the killed once it has ended.
	kill bool
	// silent is a kill of a session that doesn't answer, so that nothing can be
	// asked of it, its creation included: live has the one its entry records as the
	// mark is made, which may be an earlier session's.
	silent bool
	// unsaved is a silent session the index holds no entry of, so that nothing is
	// left of it once it ends.
	unsaved bool
	// another is an earlier snooze of the session that died, or whose kill was
	// never confirmed, less than its flag's life ago: that kill may land yet,
	// whatever becomes of this one's.
	another bool
}

func (s *snooze) run(ctx context.Context) error {
	if err := s.raise(); err != nil {
		return err
	}
	if err := s.mark(ctx, s.capture(ctx)); err != nil {
		if !s.another {
			s.lower()
		}
		return err
	}
	return s.settle(ctx, s.Backend.Kill(ctx, s.live.Name))
}

// capture is the session's last scrollback, saved, and none of one that doesn't
// answer.
func (s *snooze) capture(ctx context.Context) Capture {
	if s.silent {
		return noCapture{}
	}
	return s.Save(ctx, s.live)
}

type noCapture struct{}

func (noCapture) Name(*sessionindex.Index) {}
func (noCapture) Landed()                  {}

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

// mark records the session as asleep, before it is ended, with its last
// scrollback and the directory to reopen it in. A resume command whose program
// has gone is removed ahead of that, since the directory follows whether it
// was. Cut short between the two, it leaves the session running with the
// command gone, as the saver leaves any whose program was left. The flag's life
// begins afresh with the mark, so the kill has all of it to land in. With no
// entry to mark, the capture's files go as a poll's do. A kill makes the entry
// it needs, but for a session that doesn't answer, told to end with whatever
// entry there is.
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
		if err := s.claimIn(idx); err != nil {
			return err
		}
		last.Name(idx)
		marked = s.markIn(idx)
		if dir := s.startIn(idx, dir); marked && dir != "" {
			idx.RecordCwd(s.live.Name, dir)
		}
		return nil
	}, func(outcome sessionindex.Outcome) error {
		last.Landed()
		return s.forget(outcome.Dropped())
	})
	if err != nil || marked || s.kill {
		return err
	}
	return s.unheld(ctx)
}

// forget forgets what a kill's claim dropped: an earlier session's entry, or one
// killed, under the name. The snoozing flag goes with it, as a flag of that
// session's, and is raised again, being this one's.
func (s *snooze) forget(dropped []sessionindex.Entry) error {
	if len(dropped) == 0 {
		return nil
	}
	s.Forget(dropped...)
	return state.Snoozing.Set(s.StateDir, s.live.Name)
}

// claimIn makes the session being killed an entry of its own, where the saver is
// yet to, for there to be something to keep, or takes a silent one for whichever
// its entry records. A snooze makes none. A kill may: a session can be without one
// because a kill has just moved it to the killed, but every kill of a running
// session holds the take lock this one does, and the claim is refused for one that
// is there already, which stays so.
func (s *snooze) claimIn(idx *sessionindex.Index) error {
	switch {
	case !s.kill:
		return nil
	case s.silent:
		e, held := idx.Lookup(s.live.Name)
		s.live.Created, s.live.PID, s.unsaved = e.CreatedAt, e.PID, !held
		return nil
	}
	_, err := idx.Claim(s.live.Name, "", s.live.Created, s.live.PID, state.ClaimRule(s.StateDir, s.Backend.ValidateName))
	if errors.Is(err, sessionindex.ErrKilled) {
		return nil
	}
	return err
}

// startIn is dir, the directory found to reopen the session in, or, for a kill
// with none found and none recorded, as of a session no poll has come to, where the
// session says it is.
func (s *snooze) startIn(idx *sessionindex.Index, dir string) string {
	if e, _ := idx.Lookup(s.live.Name); s.kill && dir == "" && e.Cwd == "" {
		return s.live.Dir
	}
	return dir
}

// unheld is why the index holds no entry of the session to mark, by the session
// asked again: a kill moves the entry only once the session has ended, so one
// still live was never saved. One that never answers may be either.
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
	return idx.Sleep(s.live.Name, s.live.Created, s.live.PID, s.Now())
}

// workDir is the directory to reopen the session in, empty to keep the one
// recorded, as when it can't be read. A resume command that stays runs where
// its program works, or worked last. With the one of a program left removed, it
// is where the session's work runs now, whoever left it having moved since.
func (s *snooze) workDir(ctx context.Context, removed bool) string {
	if s.silent {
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
	if s.Left == nil || s.silent {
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
	ctx = context.WithoutCancel(ctx)
	if killed == nil || errors.Is(killed, backend.ErrNoSuchSession) {
		return s.ended(ctx)
	}
	now, err := s.awaitAnswer(ctx)
	switch {
	case errors.Is(err, backend.ErrNoSuchSession), err == nil && !s.isLive(now):
		return s.ended(ctx)
	case s.another || !errors.Is(killed, backend.ErrKillUnsent):
		if s.unsaved {
			killed = fmt.Errorf("%w: %w", ErrNothingSaved, killed)
		}
		return fmt.Errorf("%w: %w", ErrUnconfirmed, killed)
	case err != nil:
		// It may have ended, so the mark is the saver's to take off, on finding
		// the session there.
		s.lower()
		return untold{killed}
	}
	s.lower()
	s.unmark(now)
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

// isLive reports whether now, which answers, is the session. Nothing tells it of
// one that didn't answer before, so any that does is taken for it.
func (s *snooze) isLive(now backend.Session) bool {
	return s.silent || now.Created.Equal(s.live.Created) && now.PID == s.live.PID
}

// unmark takes the mark back off the session, live as now, and no kill of it on its
// way. One it can't take off, the saver does, as it does that of a session which had
// not answered and whose entry records another creation: taken off that, the entry
// would be an earlier session's, for the next claim to replace.
func (s *snooze) unmark(now backend.Session) {
	_, err := s.Index.UpdateThen(s.Via, func(idx *sessionindex.Index) error {
		idx.Wake(now.Name, now.Created, now.PID, state.ClaimRule(s.StateDir, nil))
		return nil
	}, nil)
	if err != nil {
		s.warn("it stays marked asleep until the saver's next poll", err)
	}
}

// ended lowers the flag of the session, which has ended, and makes sure its
// entry says so, or, for a kill, moves it to the killed. A snooze held up longer
// than its flag lasts, as by the machine sleeping, may have had its mark taken
// off by the saver, the session still live, and is marked again. An entry gone
// went to a kill.
func (s *snooze) ended(ctx context.Context) error {
	defer s.lower()
	if s.kill {
		return s.keep(ctx)
	}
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

// keep moves the entry of the session, which a kill has ended, to the killed. One
// that records another creation by now is of a session opened again since, where
// one of its name is there, and otherwise of the session killed: a silent one is
// marked by what its entry recorded, and may have been claimed for what it was
// before the kill landed.
func (s *snooze) keep(ctx context.Context) error {
	kept, other, err := s.moveToKilled(sessionindex.Entry{Name: s.live.Name, CreatedAt: s.live.Created, PID: s.live.PID})
	if err == nil && other != nil {
		switch _, asked := s.awaitAnswer(ctx); {
		case asked == nil:
			return ErrReopened
		case !errors.Is(asked, backend.ErrNoSuchSession):
			return untold{asked}
		}
		kept, other, err = s.moveToKilled(*other)
	}
	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrUnkept, err)
	case kept:
		return nil
	case other != nil:
		return ErrReopened
	}
	return ErrNothingSaved
}

// moveToKilled moves the entry of the creation of records to the killed, and
// reports whether it is there, or else the entry its name has instead. The restore
// it was in, if any, ended with its session.
func (s *snooze) moveToKilled(of sessionindex.Entry) (kept bool, other *sessionindex.Entry, err error) {
	_, err = s.Index.UpdateThen(s.Via, func(idx *sessionindex.Index) error {
		kept = idx.Kill(of, s.Now())
		if e, held := idx.Lookup(of.Name); held && !kept {
			other = &e
		}
		return nil
	}, func(sessionindex.Outcome) error {
		if !kept {
			return nil
		}
		if _, err := state.Hydrating.Clear(s.StateDir, of.Name); err != nil {
			s.warn("its hydrating flag stays up until the next bootstrap", err)
		}
		return nil
	})
	return kept, other, err
}

// killed logs the kill, done.
func (s *snooze) killed() {
	logger.Info("killed", "op", "killed", "session", s.live.Name, "via", s.Via)
}

func (s *snooze) warn(detail string, err error) {
	op := "snooze"
	if s.kill {
		op = "kill"
	}
	logger.Warn(op+" incomplete", "op", op, "session", s.live.Name, "detail", detail, "error", err, "via", s.Via)
}
