package zmx

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
)

// Jobs lists the processes once. The arguments it reads are bounded together by
// the probe ceiling.
func (b *Backend) Jobs(ctx context.Context, s backend.Session) (foreground.Jobs, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	jobs, err := b.processes.jobs()
	if err != nil {
		return foreground.Jobs{}, fmt.Errorf("read what session %q runs: %w", s.Name, err)
	}
	return jobs.endedWith(ctx, s.PID), nil
}

// endedWith is what ends with the session whose own process is pid.
func (j jobs) endedWith(ctx context.Context, pid int) foreground.Jobs {
	own, listed := j.byPID[pid]
	if !listed || own.Gone {
		return foreground.Jobs{Untold: true}
	}
	l := look{jobs: j, having: j.byPID.HavingTerminal(own)}
	for left, looks := []below{{Process: own}}, len(j.procs); len(left) > 0 && looks > 0; looks-- {
		left = append(left[1:], l.at(ctx, left[0])...)
	}
	return foreground.Jobs{There: append(l.front, l.suspended...), Untold: l.unread || !l.told}
}

// below is a process on the way down from a session's own.
type below struct {
	proctable.Process
	// parent is what the shell above it was exec'd with, and script the outermost
	// script above it. Each is empty for none.
	parent []string
	script string
}

// look finds what a session runs, one process on the way down at a time.
type look struct {
	jobs
	having           map[int]bool
	front, suspended []foreground.Job
	// told is that something known has the terminal, and unread that a process that
	// runs still can't be read.
	told, unread bool
}

// at takes in p, and is what is on the way on from it: what a shell runs, in the
// foreground or suspended. One that runs nothing there is a program itself, as a
// script between its commands is, unless it is at its prompt.
func (l *look) at(ctx context.Context, p below) []below {
	args, err := l.table.args(ctx, p.PID)
	if err != nil {
		l.unread = l.unread || !errors.Is(err, proctable.ErrGone)
		return nil
	}
	name, role := foreground.Program(args.Path, args.Argv), foreground.Script
	var under []below
	if p.Shell() {
		var script string
		role, script = foreground.Shell(p.Command, args.Argv)
		name = cmp.Or(script, name)
		p.script = cmp.Or(p.script, script)
		under = l.under(p, args.Argv, role)
	}
	atPrompt := role == foreground.Prompt
	if slices.ContainsFunc(under, l.inFront) || !atPrompt && len(under) > 0 {
		return under
	}
	front := l.inFront(p)
	l.told = l.told || front
	job := foreground.Job{Name: cmp.Or(p.script, name), PID: p.PID, Started: p.Started, Suspended: p.Stopped && !front}
	switch {
	case atPrompt, foreground.Own(args.Path, args.Argv):
	case front:
		l.front = append(l.front, job)
	case p.Stopped:
		l.suspended = append(l.suspended, job)
	}
	return under
}

// inFront reports whether p has the session's terminal, as a program with no shell
// above it is taken to, being all the session runs.
func (l *look) inFront(p below) bool { return l.having[p.PID] || !p.Shell() && !p.Stopped }

// under is what the shell p, exec'd with argv for role, runs in the foreground of
// the session's terminal or has suspended, the first started first.
func (l *look) under(p below, argv []string, role foreground.Role) []below {
	var under []below
	for _, c := range l.children[p.PID] {
		front := l.having[c.PID] && (role != foreground.Prompt || !startsWith(p, c, argv))
		if !c.Gone && (front || c.Stopped && c.Terminal) {
			under = append(under, below{c, argv, p.script})
		}
	}
	slices.SortFunc(under, func(a, b below) int { return firstStarted(a.Process, b.Process) })
	return under
}

// startsWith reports whether c is a helper the prompt's shell p, exec'd with argv,
// began as it started, and not something typed there. Those of a bash's startup
// files share its process group, so they seem to have the terminal for good, while
// what is typed has a group to itself. A shell forked from the one above it is no
// prompt's, whatever it was exec'd with: it is a job, and so is what it runs.
func startsWith(p below, c proctable.Process, argv []string) bool {
	forked := slices.Equal(argv, p.parent)
	return !forked && c.Group == p.Group && c.Started.Sub(p.Started) < startingFor
}
