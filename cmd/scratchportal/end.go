package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/leeovery/portal/internal/proctable"
)

const (
	// leaving is the wait a run gives its processes to go once zmx has been
	// asked to end its sessions. Portal's saver has about 5 s to save as it ends.
	leaving = 10 * time.Second
	// askAgain is how long zmx is given before it is asked again, for a session
	// made while it was being asked.
	askAgain = time.Second
	// removing bounds the tries at removing the directory, which a shell may
	// still write its history to as it goes.
	removing = 2 * time.Second
)

// end ends the run's sessions, waits for its processes to go and removes its
// directory. It signals nothing: with a process still there, or none to be
// read, the directory stays and the error says where it is and what holds it.
func (r *scratchRun) end() error {
	look := r.look
	if look == nil {
		look = (&remains{zmxDir: r.dir.zmx(), group: r.group, found: map[process]bool{}}).look
	}
	// Before a session ends, while what started each process is there to say so.
	left, err := look()
	gone := poll(r.leaving, func() bool {
		r.endSessions()
		return poll(askAgain, func() bool {
			left, err = look()
			return err == nil && len(left) == 0
		})
	})
	switch {
	case gone:
	case err != nil:
		return fmt.Errorf("can't tell what is still running in %s, so it is left there: %w", r.dir.path, err)
	default:
		return fmt.Errorf("still running in %s, which is left there: %s. Nothing was signalled", r.dir.path, pids(left))
	}
	if !poll(removing, func() bool { err = os.RemoveAll(r.dir.path); return err == nil }) {
		return fmt.Errorf("remove %s: %w", r.dir.path, err)
	}
	return nil
}

func pids(left []int) string {
	words := make([]string, 0, len(left))
	for _, pid := range left {
		words = append(words, fmt.Sprintf("process %d", pid))
	}
	return strings.Join(words, ", ")
}

// endSessions asks zmx to end every session in the run's own zmx directory.
// What it comes to is for the processes left to say: it fails when there is
// none to end.
func (r *scratchRun) endSessions() {
	if r.zmx == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), leaving)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.zmx, "kill", "*")
	cmd.Env = []string{"ZMX_DIR=" + r.dir.zmx(), "HOME=" + r.dir.home(), "PATH=/usr/bin:/bin"}
	// Out of the terminal's reach, or a Ctrl-C would end it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	_ = cmd.Run()
}

// remains finds what is still running of a run: each process whose environment
// names zmxDir as its zmx directory, each left in the command's process group,
// and all that either started. Their arguments say nothing, since any process
// may mention the directory there.
type remains struct {
	zmxDir string
	// group is the command's process group, 0 for none. It is read once, the
	// first time: a later process may be given its number.
	group int
	// found is every process found so far. macOS hides the environment of its
	// own programs, a session's shell among them, so once what started one has
	// gone only this says it is the run's.
	found map[process]bool
}

// process is one process, told from a later one given its pid.
type process struct {
	pid     int
	started time.Time
}

// look is the pids of the processes still running.
func (r *remains) look() ([]int, error) {
	procs, err := proctable.List()
	if err != nil {
		return nil, err
	}
	children, ours := map[int][]proctable.Process{}, []proctable.Process{}
	for _, p := range procs {
		if p.Gone || p.PID == os.Getpid() {
			continue
		}
		children[p.PPID] = append(children[p.PPID], p)
		is, err := r.isOurs(p)
		if err != nil {
			return nil, err
		}
		if is {
			ours = append(ours, p)
		}
	}
	r.group = 0
	left := map[int]bool{}
	for len(ours) > 0 {
		p := ours[0]
		ours = ours[1:]
		if !left[p.PID] {
			left[p.PID] = true
			r.found[process{p.PID, p.Started}] = true
			ours = append(ours, children[p.PID]...)
		}
	}
	return slices.Sorted(maps.Keys(left)), nil
}

func (r *remains) isOurs(p proctable.Process) (bool, error) {
	if r.found[process{p.PID, p.Started}] || r.group != 0 && p.Group == r.group {
		return true, nil
	}
	args, err := proctable.ReadArgs(p.PID)
	if errors.Is(err, proctable.ErrGone) {
		return false, nil
	}
	return slices.Contains(args.Env, "ZMX_DIR="+r.zmxDir), err
}
