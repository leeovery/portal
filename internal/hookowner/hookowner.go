// Package hookowner judges, from the process table, which program a resume
// command belongs to: the one whose start hook handed it over, whether it was
// started by the one a session already holds a command of, and whether it has
// been left. It knows a process by whether it runs a shell and by where it
// stands under its session, never by what program it is.
//
// Every doubt keeps the command stored: one kept needlessly costs a resume
// nobody asked for, and one lost costs somebody's conversation.
package hookowner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/proctable"
)

var (
	// ErrOutsideSession is a hook whose processes don't lead to its session's
	// own, as one whose environment names a session it doesn't run in.
	ErrOutsideSession = errors.New("the hook doesn't run under its session")
	// ErrNoProgram is a hook with nothing but shells between it and its
	// session, as one a person runs by hand.
	ErrNoProgram = errors.New("no program stands between the hook and its session")
	// ErrOwnerRunning is a hook of another program than the one the session's
	// command belongs to, which still runs.
	ErrOwnerRunning = errors.New("the program the session's command belongs to is still running")
	// ErrUnproved is a hook with several programs above it, where nothing says
	// which of them the session's command belongs to.
	ErrUnproved = errors.New("nothing says which program the session's command belongs to, and more than one stands above the hook")
)

// deepest is the most processes a walk passes before it gives up on reaching
// the session's own: reads taken one by one could go round for ever on reused
// pids.
const deepest = 1000

// Judge reads processes through Read, proctable's own but in a test.
type Judge struct {
	Read func(pid int) (proctable.Process, error)
}

// Lineage is the processes above a hook, nearest first, up to its session's
// own, shells left out. It is never empty.
type Lineage []hooks.Process

// Lineage walks up from hook, the process a hook runs, to program, the one its
// session runs, which counts when it is no shell itself.
func (j Judge) Lineage(hook, program int) (Lineage, error) {
	at, err := j.Read(hook)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOutsideSession, err)
	}
	var lineage Lineage
	for range deepest {
		if at.PPID <= 1 {
			return nil, fmt.Errorf("%w: its processes end at pid %d", ErrOutsideSession, at.PID)
		}
		if at, err = j.Read(at.PPID); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrOutsideSession, err)
		}
		if !at.Shell() {
			lineage = append(lineage, hooks.Process{PID: at.PID, Started: at.Started.UTC()})
		}
		if at.PID != program {
			continue
		}
		if len(lineage) == 0 {
			return nil, ErrNoProgram
		}
		return lineage, nil
	}
	return nil, fmt.Errorf("%w: no end to its processes", ErrOutsideSession)
}

// Owner is the owner a command handed over from l is stored with.
func (l Lineage) Owner() *hooks.Owner {
	return &hooks.Owner{Nearest: l[0], Outermost: l[len(l)-1]}
}

// Replace is why by, a registration a program's hook handed over with its
// owner, may not replace held in a session created at created, nil when it
// may. A command belongs to the program that registered it for as long as that
// program runs, wherever in the session it stands: another may be one it
// started, or one beside it while it is suspended.
//
// Of a command that belongs to no program in this life of the session, one set
// by hand or from before it was made again, nothing says whose it is. So only a
// program alone above its hook replaces it, or one handing over that very
// command, as a wrapped one brought back does. With none held there is nothing
// to lose, though a wrapper and a program that started another look the same.
func (j Judge) Replace(held, by hooks.Registration, created time.Time) error {
	switch {
	case held.Command == "":
		return nil
	case !belongs(held.Owner, created):
		if by.Owner.Nearest.Same(by.Owner.Outermost) || by.Command == held.Command {
			return nil
		}
		return ErrUnproved
	case by.Owner.Nearest.Same(held.Owner.Nearest):
		return nil
	}
	gone, err := j.gone(held.Owner.Nearest)
	if err != nil {
		return fmt.Errorf("tell whether the program the session's command belongs to still runs: %w", err)
	}
	if !gone {
		return ErrOwnerRunning
	}
	return nil
}

// Left reports whether the program owner names has gone from its session,
// created at created. One of an earlier life of the session, which was put to
// sleep or stopped by a restart, says nothing by its going: the command is
// there to bring it back. Nor does the going of the outermost process alone,
// while the nearest runs on without it.
func (j Judge) Left(owner *hooks.Owner, created time.Time) (bool, error) {
	if !belongs(owner, created) {
		return false, nil
	}
	return j.Gone(owner)
}

// belongs reports whether owner started in the life of a session created at
// created.
func belongs(owner *hooks.Owner, created time.Time) bool {
	return owner != nil && !created.IsZero() && !owner.Outermost.Started.Before(created)
}

// Gone reports whether both of owner's processes have exited, whatever became
// of its session.
func (j Judge) Gone(owner *hooks.Owner) (bool, error) {
	for _, p := range []hooks.Process{owner.Outermost, owner.Nearest} {
		if gone, err := j.gone(p); err != nil || !gone {
			return false, err
		}
	}
	return true, nil
}

// LeftIn is Left for the program of a session's resume command, by the
// session's name: false for a session with no command, or whose command no
// program handed over or is kept. A session that doesn't answer is an error,
// since which life of it is running can't be told.
func (j Judge) LeftIn(b backend.Backend, store *hooks.Store) func(ctx context.Context, session string) (bool, error) {
	return func(ctx context.Context, session string) (bool, error) {
		held, s, err := read(ctx, b, store, session)
		if err != nil {
			return false, fmt.Errorf("tell whether the program of session %q was left: %w", session, err)
		}
		owner := ownerIn(held, session)
		if owner == nil || owner.Kept {
			return false, nil
		}
		return j.Left(owner, s.Created)
	}
}

// EndedIn reports whether the program of a session's resume command has ended in
// this life of the session, by the session's name. It is LeftIn but for a command
// marked kept, which says only that its going removes nothing: its program has
// ended all the same.
func (j Judge) EndedIn(b backend.Backend, store *hooks.Store) func(ctx context.Context, session string) (bool, error) {
	return func(ctx context.Context, session string) (bool, error) {
		held, s, err := read(ctx, b, store, session)
		if err != nil {
			return false, fmt.Errorf("tell whether the program of session %q has ended: %w", session, err)
		}
		return j.Left(ownerIn(held, session), s.Created)
	}
}

// FindWork is the directory to reopen each of sessions in, as b listed them,
// and what has its terminal, by name.
//
// For the directory, the program a session's command in held belongs to is asked
// for its own, since the terminal's foreground can be a wrapper that never moved,
// or the shell the program is suspended under. Once whatever ran its hook is all
// that has gone, or with no owner, it is where b finds the session's work. In a
// session just made no program is asked: it is where the session was started, or
// left out when it records no directory.
//
// One left out keeps the directory it has: none could be told, or the program has
// gone while its command stands, leaving a shell in the directory the program was
// started in. So that is asked last: a program gone by then may have been gone as
// its session's directory was read. What has the terminal is as b finds it.
func (j Judge) FindWork(ctx context.Context, b backend.Backend, held hooks.Snapshot, sessions []backend.Session) (backend.Found, error) {
	works := make([]backend.Work, 0, len(sessions))
	for _, s := range sessions {
		works = append(works, backend.Work{Session: s, Program: j.working(ownerIn(held, s.Name), s.Created)})
	}
	found, err := b.FindWork(ctx, works)
	if err != nil {
		return backend.Found{}, err
	}
	for _, s := range sessions {
		if left, err := j.Left(ownerIn(held, s.Name), s.Created); err != nil || left {
			delete(found.Dirs, s.Name)
		}
	}
	return found, nil
}

// working is the pid of the program owner names, 0 for none in this life of
// its session or once it has gone. One that can't be read may be running, so
// it is asked for a directory that can't be read either.
func (j Judge) working(owner *hooks.Owner, created time.Time) int {
	if !belongs(owner, created) {
		return 0
	}
	if gone, err := j.gone(owner.Nearest); err == nil && gone {
		return 0
	}
	return owner.Nearest.PID
}

// WorkDirIn is the directory FindWork gives one session, by its name: the one to
// reopen it in, "" to keep the one it has. A session that doesn't answer is an
// error.
func (j Judge) WorkDirIn(b backend.Backend, store *hooks.Store) func(ctx context.Context, session string) (string, error) {
	return func(ctx context.Context, session string) (string, error) {
		held, s, err := read(ctx, b, store, session)
		if err != nil {
			return "", fmt.Errorf("find the directory to reopen session %q in: %w", session, err)
		}
		found, err := j.FindWork(ctx, b, held, []backend.Session{s})
		return found.Dirs[session], err
	}
}

// read reads the resume commands stored, and session as b holds it.
func read(ctx context.Context, b backend.Backend, store *hooks.Store, session string) (hooks.Snapshot, backend.Session, error) {
	held, err := store.Load(hooks.ViaInternal)
	if err != nil {
		return nil, backend.Session{}, err
	}
	s, err := b.Session(ctx, session)
	return held, s, err
}

func ownerIn(held hooks.Snapshot, session string) *hooks.Owner {
	return held[session][hooks.EventOnResume.String()].Owner
}

// gone reports whether p has exited, another process holding its pid since
// among the ways it can have.
func (j Judge) gone(p hooks.Process) (bool, error) {
	running, err := j.Read(p.PID)
	switch {
	case errors.Is(err, proctable.ErrGone):
		return true, nil
	case err != nil:
		return false, err
	}
	return !running.Started.Equal(p.Started), nil
}
