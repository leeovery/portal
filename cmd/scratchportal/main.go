// Command scratchportal is what scripts/scratch-portal builds and becomes: it
// builds this checkout's Portal and runs it, or a command, with everything
// Portal uses in one temporary directory, then ends the zmx sessions there and
// removes the directory. It is no part of the portal binary.
//
// It signals no process but the commands it starts, and the process groups
// they lead. Sessions it ends by asking zmx to, in its own directory. When
// something of the directory's is still running after that, it signals nothing,
// leaves the directory and says so.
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
)

func main() { os.Exit(run(os.Args[1:])) }

// run is scratchportal given the checkout's root and the command to run, the
// picker when there is none, and returns its exit code: the command's own, or
// 128 and the signal that ended the run.
func run(args []string) int {
	if len(args) == 0 {
		complain(errors.New("run scripts/scratch-portal, which names the checkout"))
		return 2
	}
	// Caught before there is anything to leave behind, and for good: a signal
	// that comes while the run is ended changes nothing.
	stops := catchStops()
	dir, err := newScratchDir()
	if err != nil {
		complain(err)
		return 1
	}
	r := &scratchRun{root: args[0], dir: dir, stops: stops, leaving: leaving}
	code, err := r.do(args[1:])
	if err != nil {
		complain(err)
	}
	if err := r.end(); err != nil {
		complain(err)
		code = max(code, 1)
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

// scratchRun is one run of the script.
type scratchRun struct {
	root  string
	dir   scratchDir
	stops <-chan os.Signal
	// zmx is the zmx binary the run uses, once it is known.
	zmx string
	// group is the command's process group, once it has run.
	group int
	// leaving bounds end's wait for what look finds to go; look is remains's but
	// in tests.
	leaving time.Duration
	look    func() ([]int, error)
}

// do builds Portal and runs command, returning the exit code to leave with.
func (r *scratchRun) do(command []string) (int, error) {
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
	if len(command) == 0 {
		command = []string{"portal", "open"}
	}
	cmd := exec.Command(command[0], command[1:]...)
	if program, err := lookPath(command[0], env); err != nil {
		return 127, err
	} else {
		cmd.Path, cmd.Err = program, nil
	}
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	j := job{cmd: cmd, stops: r.stops, terminal: openTerminal()}
	code, err := j.run()
	if cmd.Process != nil {
		r.group = j.group()
	}
	return code, err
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
	out, err := os.Create(filepath.Join(r.dir.path, "zmx-path"))
	if err != nil {
		return 1, err
	}
	defer func() { _ = out.Close() }()
	cmd := exec.Command(filepath.Join(r.root, "scripts", "zmx-build"))
	cmd.Stdout = out
	if code, err := r.prepare(cmd); code != 0 || err != nil {
		return code, err
	}
	path, err := os.ReadFile(out.Name())
	r.zmx = strings.TrimSpace(string(path))
	return 0, err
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

// prepare runs cmd, a step before the command, which reads nothing. Whatever
// signal ends the run, the step gets a TERM: a Go program answers a QUIT with
// a dump of itself.
func (r *scratchRun) prepare(cmd *exec.Cmd) (int, error) {
	cmd.Stderr = os.Stderr
	j := job{cmd: cmd, stops: r.stops, stopWith: syscall.SIGTERM}
	return j.run()
}
