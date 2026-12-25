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
	"slices"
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
	return &hooks.Owner{Nearest: l[0], Outermost: l[len(l)-1], Depth: len(l)}
}

func (l Lineage) holds(p hooks.Process) bool { return slices.ContainsFunc(l, p.Same) }

// Nested reports whether the hook of l was run by a program that recorded, the
// owner of the command its session holds, started. The nearest process
// recorded then stands above l's own nearest. When that one has gone, as
// whatever a program runs its hooks through does once it has run one, only how
// deep the hook stands is left to tell: a program registering again stands
// where it did, and one it started stands deeper, both under the outermost
// recorded.
func (j Judge) Nested(l Lineage, recorded *hooks.Owner) (bool, error) {
	switch {
	case recorded == nil, l[0].Same(recorded.Nearest):
		return false, nil
	case l.holds(recorded.Nearest):
		return true, nil
	case len(l) <= recorded.Depth || !l.holds(recorded.Outermost):
		return false, nil
	}
	return j.gone(recorded.Nearest)
}

// Left reports whether the program owner names has gone from its session,
// created at created. An owner that started before then belonged to an earlier
// life of the session, which was put to sleep or stopped by a restart, and its
// going says nothing: the command is there to bring it back. Nor does the going
// of the outermost process alone, while the nearest runs on without it.
func (j Judge) Left(owner *hooks.Owner, created time.Time) (bool, error) {
	if owner == nil || created.IsZero() || owner.Outermost.Started.Before(created) {
		return false, nil
	}
	for _, p := range []hooks.Process{owner.Outermost, owner.Nearest} {
		if gone, err := j.gone(p); err != nil || !gone {
			return false, err
		}
	}
	return true, nil
}

// LeftIn is Left for the program of a session's resume command, by the
// session's name: false for a session with no command, or whose command no
// program handed over or is kept. A session that doesn't answer is an error, since which life of
// it is running can't be told.
func (j Judge) LeftIn(b backend.Backend, store *hooks.Store) func(ctx context.Context, session string) (bool, error) {
	return func(ctx context.Context, session string) (bool, error) {
		held, err := store.Load(hooks.ViaInternal)
		if err != nil {
			return false, fmt.Errorf("read the resume command of session %q: %w", session, err)
		}
		owner := held[session][hooks.EventOnResume.String()].Owner
		if owner == nil || owner.Kept {
			return false, nil
		}
		s, err := b.Session(ctx, session)
		if err != nil {
			return false, fmt.Errorf("tell whether the program of session %q was left: %w", session, err)
		}
		return j.Left(owner, s.Created)
	}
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
