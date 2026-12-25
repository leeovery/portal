package main

import (
	"context"
	"errors"
	"fmt"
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
	var left []int
	var err error
	gone := poll(r.leaving, func() bool {
		r.endSessions()
		return poll(askAgain, func() bool {
			left, err = r.processesIn(r.dir.zmx())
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

// processesIn is the processes, but this one, whose environment names dir as
// their zmx directory: zmx's own and all a session runs. Their arguments say
// nothing, since any process may mention the directory there.
func processesIn(dir string) ([]int, error) {
	procs, err := proctable.List()
	if err != nil {
		return nil, err
	}
	var in []int
	for _, p := range procs {
		if p.Gone || p.PID == os.Getpid() {
			continue
		}
		args, err := proctable.ReadArgs(p.PID)
		switch {
		case errors.Is(err, proctable.ErrGone):
		case err != nil:
			return nil, err
		case slices.Contains(args.Env, "ZMX_DIR="+dir):
			in = append(in, p.PID)
		}
	}
	return in, nil
}
