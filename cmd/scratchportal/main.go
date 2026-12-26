// Command scratchportal is what scripts/scratch-portal builds and becomes: it
// builds this checkout's Portal and runs it, or a command, with everything
// Portal uses in one temporary directory, then ends the zmx sessions there and
// removes the directory. It is no part of the portal binary.
//
// The command runs as any program a script runs does, in the script's own
// process group. It alone is signalled, and only while it is unreaped, beside a
// zmx or an lsof of this program's own that never answers. Sessions end by
// asking zmx to end them, in the run's own directory. When something still uses
// the directory after that, it stays, and the run says where it is and what
// holds it.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/runner"
	"golang.org/x/sys/unix"
)

// patience is how long a signalled command is given to go before it is killed.
// It outlasts Portal's own longest teardown: an attach's, or a picker's wait
// for the bootstrap behind it. A picker that has closed may wait longer for a
// snooze whose session isn't answering, and is killed: what the snooze would
// save is removed next with the run's directory.
const patience = runner.TearDownWait + bootstrap.UnwindWait

func main() { os.Exit(run(os.Args[1:])) }

// run is scratchportal given the checkout's root and the command to run, the
// picker when there is none, and returns its exit code: the command's own, or
// 128 and the signal that stopped the run before the command began.
func run(args []string) int {
	if len(args) == 0 {
		complain(errors.New("run scripts/scratch-portal, which names the checkout"))
		return 2
	}
	// Go's module cache is read-only, so one a command filled in the run's home
	// couldn't be removed.
	if err := portalbintest.PinToolchainCaches(); err != nil {
		complain(err)
		return 1
	}
	// Caught before there is anything to leave behind, and for good: a signal
	// that comes while the run is ended changes nothing.
	stops := catchStops()
	dir, err := newScratchDir()
	if err != nil {
		complain(err)
		return 1
	}
	r := newScratchRun(args[0], dir, stops)
	code, ran := r.do(args[1:])
	// Said once all is done: a pager on stderr that has gone ends whoever writes
	// to it.
	for _, err := range []error{ran, r.end()} {
		if err != nil {
			complain(err)
			code = max(code, 1)
		}
	}
	return code
}

func complain(err error) { _, _ = fmt.Fprintf(os.Stderr, "scratch-portal: %v\n", err) }

// catchStops is the signals that end a run, but those this process was started
// ignoring, as nohup has it ignore HUP.
func catchStops() <-chan os.Signal {
	stops := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM} {
		if !signal.Ignored(sig) {
			signal.Notify(stops, sig)
		}
	}
	return stops
}

// queued is a signal caught and not yet acted on.
func queued(stops <-chan os.Signal) (sig syscall.Signal, ok bool) {
	select {
	case sig := <-stops:
		return sig.(syscall.Signal), true
	default:
		return 0, false
	}
}

// scratchRun is one run of the script.
type scratchRun struct {
	root  string
	dir   scratchDir
	stops <-chan os.Signal
	// zmx is the zmx binary the run uses, once it is known.
	zmx string
	// command is what the run is for, once it has been started.
	command *command
	// leaving bounds end's wait for what look finds to go, and each ask of zmx in
	// it; look is stillUsing but in tests.
	leaving time.Duration
	look    func() ([]int, error)
	// lsof is the lsof to run, and looking bounds each run of it.
	lsof    string
	looking time.Duration
}

func newScratchRun(root string, dir scratchDir, stops <-chan os.Signal) *scratchRun {
	r := &scratchRun{root: root, dir: dir, stops: stops, leaving: leaving, lsof: "/usr/sbin/lsof", looking: looking}
	r.look = r.stillUsing
	return r
}

// do builds Portal and runs argv, returning the exit code to leave with.
func (r *scratchRun) do(argv []string) (int, error) {
	if code, err := r.findZmx(); code != 0 || err != nil {
		return code, err
	}
	if code, err := r.build(); code != 0 || err != nil {
		return code, err
	}
	env, err := r.dir.environ(os.Environ(), r.zmx)
	if err != nil {
		return 1, err
	}
	if len(argv) == 0 {
		argv = []string{"portal", "open"}
	}
	program, err := lookPath(argv[0], env)
	if err != nil {
		return 127, err
	}
	cmd := &exec.Cmd{Path: program, Args: argv, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	t := openTerminal()
	defer t.restore()
	r.command = &command{cmd: cmd, stops: r.stops, typed: t != nil, patience: patience, signal: unix.Kill}
	return r.command.run()
}

// lookPath finds program on env's PATH, not on this process's own.
func lookPath(program string, env []string) (string, error) {
	if strings.ContainsRune(program, filepath.Separator) {
		return program, nil
	}
	for _, dir := range filepath.SplitList(value(env, "PATH")) {
		if found, err := exec.LookPath(filepath.Join(dir, program)); err == nil {
			return found, nil
		}
	}
	return "", fmt.Errorf("%s: %w", program, exec.ErrNotFound)
}

// zmxBinaryEnv names a zmx to use in place of the pinned one, as it does for
// the tests.
const zmxBinaryEnv = "PORTAL_TEST_ZMX_BINARY"

// findZmx finds the zmx to run, building the pinned one when it isn't there.
func (r *scratchRun) findZmx() (int, error) {
	if r.zmx = os.Getenv(zmxBinaryEnv); r.zmx != "" {
		return 0, nil
	}
	var path strings.Builder
	cmd := exec.Command(filepath.Join(r.root, "scripts", "zmx-build"))
	cmd.Stdout = &path
	code, err := r.prepare(cmd)
	r.zmx = strings.TrimSpace(path.String())
	return code, err
}

// build builds the checkout with the integration tag, whose sandboxes have the
// binary see no daemon but the run's own and open no window.
func (r *scratchRun) build() (int, error) {
	cmd := exec.Command("go", "build", "-tags", "integration", "-o", r.dir.portal(), ".")
	cmd.Dir = r.root
	// Where it would leave its work if it were killed.
	cmd.Env = append(os.Environ(), "GOTMPDIR="+r.dir.path)
	cmd.Stdout = os.Stderr
	return r.prepare(cmd)
}

// prepare runs cmd, a step before the command, to its end. It passes no signal
// on: one that stops the run takes effect as the step ends, before anything
// has started.
func (r *scratchRun) prepare(cmd *exec.Cmd) (int, error) {
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if sig, ok := queued(r.stops); ok {
		return signalled(sig), nil
	}
	// The step has said why it failed.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitCode(exit.Sys().(syscall.WaitStatus)), nil
	}
	return 0, err
}

// signalled is the status a shell reports for a process sig ended.
func signalled(sig syscall.Signal) int { return 128 + int(sig) }

// exitCode is the status a shell reports for a process that ended with status.
func exitCode(status syscall.WaitStatus) int {
	if status.Signaled() {
		return signalled(status.Signal())
	}
	return status.ExitStatus()
}
