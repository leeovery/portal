package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/proctable"
)

const (
	// leaving is the wait a run gives its processes to go once zmx has been
	// asked to end its sessions. Portal's saver has about 5 s to save as it ends.
	leaving = 10 * time.Second
	// looking bounds one lsof, which reads every open file of every process.
	looking = 30 * time.Second
	// removing bounds the tries at removing the directory, which a shell may
	// still write its history to as it goes.
	removing = 2 * time.Second
)

// end ends the run's sessions, waits for what uses its directory to go and
// removes it. It signals nothing: with something still there, or no way to
// tell, the directory stays and the error says where it is and what holds it.
func (r *scratchRun) end() error {
	var using []int
	var err error
	unused := poll(r.leaving, func() bool {
		r.endSessions()
		using, err = r.look()
		return err == nil && len(using) == 0
	})
	switch {
	case unused:
	case err != nil:
		return fmt.Errorf("can't tell what still uses %s, so it is left there: %w", r.dir.path, err)
	default:
		return fmt.Errorf("still using %s, which is left there: %s", r.dir.path, processes(using))
	}
	if !poll(removing, func() bool { err = os.RemoveAll(r.dir.path); return err == nil }) {
		return fmt.Errorf("remove %s: %w", r.dir.path, err)
	}
	return nil
}

func processes(pids []int) string {
	words := make([]string, 0, len(pids))
	for _, pid := range pids {
		words = append(words, fmt.Sprintf("process %d", pid))
	}
	return strings.Join(words, ", ")
}

// poll asks done until it holds or within has passed, and reports whether it
// held.
func poll(within time.Duration, done func() bool) bool {
	for deadline := time.Now().Add(within); ; time.Sleep(100 * time.Millisecond) {
		if done() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// endSessions asks zmx to end every session in the run's own zmx directory.
// What it comes to is for look to say: it fails when there is none to end.
func (r *scratchRun) endSessions() {
	if r.zmx == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), leaving)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.zmx, "kill", "*")
	cmd.Env = []string{"ZMX_DIR=" + r.dir.zmx(), "HOME=" + r.dir.home(), "PATH=/usr/bin:/bin"}
	_ = cmd.Run()
}

// stillUsing is the pids of the processes that use the run's directory: the
// command when it was left running, each whose environment names the run's zmx
// directory, and each that has its working directory or an open file in the
// run's. Nothing else makes a process the run's business. Any may mention the
// directory in its arguments, and the caller's own programs share the process
// group. One the command left running with nothing of the run's open, whose
// environment macOS hides, is the person's to end, as after any command.
func (r *scratchRun) stillUsing() ([]int, error) {
	var using []int
	for _, look := range []func() ([]int, error){r.carrying, r.holding, r.leftRunning} {
		pids, err := look()
		if err != nil {
			return nil, err
		}
		using = append(using, pids...)
	}
	slices.Sort(using)
	return slices.Compact(using), nil
}

// carrying is the processes whose environment names the run's zmx directory.
func (r *scratchRun) carrying() ([]int, error) {
	procs, err := proctable.List()
	if err != nil {
		return nil, err
	}
	dir := zmx.CanonicalDir(r.dir.zmx())
	var pids []int
	for _, p := range procs {
		args, err := proctable.ReadArgs(p.PID)
		if errors.Is(err, proctable.ErrGone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if named := value(args.Env, "ZMX_DIR"); named != "" && zmx.CanonicalDir(named) == dir {
			pids = append(pids, p.PID)
		}
	}
	return pids, nil
}

// holding is the processes with their working directory or an open file in the
// run's directory.
func (r *scratchRun) holding() ([]int, error) {
	// lsof exits 1 whatever it finds, so it is shown to have looked by finding
	// this process, which holds the directory open.
	held, err := os.Open(r.dir.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = held.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), looking)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-t", "+D", r.dir.path)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	var pids []int
	for line := range strings.FieldsSeq(string(out)) {
		pid, err := strconv.Atoi(line)
		if err != nil {
			return nil, fmt.Errorf("lsof printed %q", line)
		}
		pids = append(pids, pid)
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("lsof: %w", err)
	}
	self := slices.Index(pids, os.Getpid())
	if self < 0 {
		return nil, errors.New("lsof missed this process, which holds it open")
	}
	return slices.Delete(pids, self, self+1), nil
}

// leftRunning is the command, when it couldn't be signalled and runs still.
func (r *scratchRun) leftRunning() ([]int, error) {
	if r.command == nil || r.command.cmd.Process == nil {
		return nil, nil
	}
	running, err := r.command.running()
	if err != nil || !running {
		return nil, err
	}
	return []int{r.command.cmd.Process.Pid}, nil
}
