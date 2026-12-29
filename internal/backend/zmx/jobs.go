package zmx

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
)

// Jobs lists the processes once for all of sessions. The arguments it reads are
// bounded together by the probe ceiling.
func (b *Backend) Jobs(ctx context.Context, sessions ...backend.Session) ([]foreground.Jobs, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	jobs, err := b.processes.jobs()
	if err != nil {
		return nil, fmt.Errorf("read what would end with the sessions: %w", err)
	}
	ends := make([]foreground.Jobs, len(sessions))
	for i, s := range sessions {
		ends[i] = jobs.look(ctx, s.PID).endsWith()
	}
	return ends, nil
}

// look is what a session runs, found one process at a time from its own down
// through its shells. What the row names and what a snooze asks about are both read
// off the one look, so neither misses what the other shows.
type look struct {
	jobs
	having map[int]bool
	// front is each program with the terminal, what a script runs in the script's
	// place, and commands each shell there given a command, with nothing under it.
	front, commands, suspended []found
	// prompt and own are that a shell at its prompt has the terminal, or Portal's own
	// program, which is nothing of the user's: what a session waits under, or whoever
	// looks, typed at a prompt to snooze the session it runs in. Under any other shell
	// there may be more to run.
	prompt, own bool
	// lost is that what has the terminal couldn't be read, ending that something
	// there is on its way out, and unread that a process running still couldn't be.
	lost, ending, unread bool
}

// found is one program, and as what the row names it: a script, for all it runs.
type found struct {
	foreground.Job
	as foreground.State
}

// below is a process on the way down, the outermost script above it, if any, and
// whether only shells that prompt are.
type below struct {
	proctable.Process
	script foreground.State
	typed  bool
}

// look looks at what the session whose own process is pid runs. The kernel lists the
// processes one after another, so a pid used again meanwhile could close a ring of
// parents: the look takes at most a step per process.
func (j jobs) look(ctx context.Context, pid int) *look {
	own, listed := j.byPID[pid]
	l := &look{jobs: j, having: j.byPID.HavingTerminal(own), lost: !listed || own.Gone}
	l.ending = slices.ContainsFunc(j.procs, func(p proctable.Process) bool { return p.Gone && p.Group == own.ForegroundGroup })
	if !l.lost {
		l.down(ctx, []below{{Process: own, typed: true}})
	}
	return l
}

func (l *look) down(ctx context.Context, left []below) {
	for looks := len(l.procs); len(left) > 0 && looks > 0; looks-- {
		p := left[0]
		left = append(left[1:], l.at(ctx, p)...)
	}
}

// hasTerminal is what has the session's terminal, false while that is ending or can't
// be read: the outermost program there, or else a shell. It is not known where the
// listing doesn't show it, as it doesn't another user's program, top or one under sudo say.
func (l *look) hasTerminal() (foreground.State, bool) {
	switch {
	case l.lost:
		return foreground.State{}, false
	case len(l.front) > 0:
		return l.front[0].as, true
	case l.prompt && len(l.commands) == 0:
		return foreground.AtPrompt(), true
	case l.ending || len(l.commands) == 0:
		return foreground.State{}, !l.ending
	}
	return l.commands[0].as, true
}

// endsWith is what ends with the session.
func (l *look) endsWith() foreground.Jobs {
	told := len(l.front) > 0 || len(l.commands) > 0 || l.prompt || l.own
	ends := foreground.Jobs{Untold: l.unread || !told}
	for _, f := range slices.Concat(l.front, l.commands, l.suspended) {
		ends.There = append(ends.There, f.Job)
	}
	return ends
}

// at takes in p, and is what to look at under it. A shell counts for what it runs,
// and with nothing there is a program itself, unless it is at its prompt.
func (l *look) at(ctx context.Context, p below) []below {
	away := p.Stopped && !l.having[p.PID]
	is, err := l.read(ctx, p.Process)
	if err != nil {
		l.unread = l.unread || !errors.Is(err, proctable.ErrGone)
		l.lost = l.lost || !away && len(l.front) == 0
		return nil
	}
	outermost := p.Shell() && is.role == foreground.Script && p.script == (foreground.State{})
	if outermost {
		p.script = foreground.Running(is.name, p.PID, p.Started)
	}
	var under []below
	runs := false
	for _, c := range is.under {
		under = append(under, below{c, p.script, p.typed && is.prompts})
		runs = runs || away || l.having[c.PID]
	}
	switch {
	case !runs:
		l.add(p, is, away)
	case outermost:
		l.down(ctx, under) // Now, so that it comes before what runs beside the script.
		return nil
	}
	return under
}

// add takes in p, which runs nothing that has the terminal.
func (l *look) add(p below, is what, away bool) {
	as, scripted := foreground.Running(is.name, p.PID, p.Started), p.script != (foreground.State{})
	if scripted {
		as = p.script
	}
	f := found{foreground.Job{Name: as.Program, PID: p.PID, Started: p.Started, Suspended: away}, as}
	switch {
	case !scripted && is.role == foreground.Prompt:
		l.prompt = l.prompt || l.having[p.PID]
	case !scripted && is.own, p.typed && p.PID == os.Getpid():
		l.own = true
	case away:
		l.suspended = append(l.suspended, f)
	case scripted || is.role == foreground.Script:
		l.front = append(l.front, f)
	case l.having[p.PID]:
		l.commands = append(l.commands, f)
	}
}

// what a process is: its name, a script's its file's, whether it is Portal's own, and
// what a shell was started for and runs. Any other program has a script's role.
type what struct {
	name  string
	own   bool
	role  foreground.Role
	under []proctable.Process
	// prompts is that it is a shell which prompts, and no part of one.
	prompts bool
}

// read reads what p is. A shell forked from another, as a subshell is, has no prompt.
func (l *look) read(ctx context.Context, p proctable.Process) (what, error) {
	args, err := l.table.args(ctx, p.PID)
	is := what{name: foreground.Program(args.Path, args.Argv), own: foreground.Own(args.Argv), role: foreground.Script}
	if err != nil || !p.Shell() {
		return is, err
	}
	role, script, err := foreground.Shell(p.Command, args.Argv, func() (bool, error) { return p.TypedAt(l.table.readsTerminal) })
	if err != nil {
		return is, err
	}
	is.role, is.name, is.prompts = role, cmp.Or(script, is.name), role == foreground.Prompt && !p.Forked
	is.under, err = l.under(p, is.prompts)
	return is, err
}

// under is what the shell p has in the foreground of the session's terminal, or
// suspended there, the first started first. At its prompt it gives what is typed a
// process group of its own, so what shares the shell's was begun by its startup files,
// or for a substitution. Only what reads the terminal of those is there: bash, which
// has no job control as it starts, gives what it puts in the background /dev/null to
// read. Not all of it: a pipeline's first program there, or a <(…)'s, keeps the
// terminal, so it counts for as long as it runs. Nor does a zsh's $(cmd </dev/null)
// count, which looks just as a helper does.
func (l *look) under(p proctable.Process, atPrompt bool) ([]proctable.Process, error) {
	var under []proctable.Process
	for _, c := range l.children[p.PID] {
		if c.Gone || !l.having[c.PID] && (!c.Stopped || !c.Terminal) {
			continue
		}
		if atPrompt && c.Group == p.Group {
			reads, err := l.table.readsTerminal(c.PID)
			if err != nil && !errors.Is(err, proctable.ErrGone) {
				return nil, err
			}
			if !reads || err != nil {
				continue
			}
		}
		under = append(under, c)
	}
	slices.SortFunc(under, firstStarted)
	return under, nil
}
