//go:build integration

package main_test

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/xdg"
	"github.com/leeovery/portal/internal/zmxtest"
)

// slow bounds each wait for a run, a build of Portal among them.
const slow = 90 * time.Second

// script is scripts/scratch-portal running argv, from an environment that
// stands in for a person's: every path in it is the test's own, so a script
// that passed one on would reach nothing real.
func script(t *testing.T, argv ...string) *exec.Cmd {
	t.Helper()
	root, err := portalbintest.ProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	env, _ := portaltest.IsolateStateForTest(t)
	cmd := exec.Command(filepath.Join(root, "scripts", "scratch-portal"), argv...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(env,
		zmxtest.BinaryEnv+"="+zmxtest.Binary(t),
		"ZMX_SESSION=a-persons-session",
		"ZMX_SESSION_PREFIX=dev-",
		"TMUX=/nonexistent/tmux,1,0",
		"TMUX_PANE=%0",
		"PORTAL_LOG_LEVEL=debug",
	)
	return cmd
}

// scratchRun is a run of the script under way, its output in files, which
// nothing it leaves behind can hold open against the test.
type scratchRun struct {
	*proctest.Held
	stdout, stderr string
}

func start(t *testing.T, cmd *exec.Cmd) *scratchRun {
	t.Helper()
	dir := t.TempDir()
	r := &scratchRun{stdout: filepath.Join(dir, "stdout"), stderr: filepath.Join(dir, "stderr")}
	for path, to := range map[string]func(*os.File){
		r.stdout: func(f *os.File) { cmd.Stdout = f },
		r.stderr: func(f *os.File) { cmd.Stderr = f },
	} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		to(f)
	}
	r.Held = proctest.Start(t, cmd, "")
	return r
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// lines waits for the run to print n lines, and returns them.
func (r *scratchRun) lines(t *testing.T, n int) []string {
	t.Helper()
	var got []string
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		got = strings.Split(read(t, r.stdout), "\n")
		return len(got) > n
	}) {
		t.Fatalf("the run printed %q, want %d lines\nstderr: %s", got, n, read(t, r.stderr))
	}
	return got[:n]
}

// code waits for the run to end and returns its exit code.
func (r *scratchRun) code(t *testing.T) int {
	t.Helper()
	select {
	case <-r.Exited():
	case <-time.After(slow):
		t.Fatalf("the run never ended\nstdout: %s\nstderr: %s", read(t, r.stdout), read(t, r.stderr))
	}
	status := r.Status(t)
	if !status.Exited() {
		t.Fatalf("the run was ended by %v, want it to exit\nstderr: %s", status.Signal(), read(t, r.stderr))
	}
	return status.ExitStatus()
}

// gate is a file a command waits for: the shell code that waits, and what
// makes the file.
func gate(t *testing.T) (wait string, open func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gate")
	return fmt.Sprintf("while [ ! -e '%s' ]; do sleep 0.05; done", path), func() {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Error(err)
		}
	}
}

// ownDir is the directory a run is in, given its zmx directory, which must be
// one the script makes. The test ends and removes it, should the run have left
// it.
func ownDir(t *testing.T, zmxDir string) string {
	t.Helper()
	dir := filepath.Dir(zmxDir)
	if made, err := filepath.Match("/tmp/scratch-portal.*", dir); err != nil || !made {
		t.Fatalf("ZMX_DIR = %q, want it in a directory of the script's own", zmxDir)
	}
	t.Cleanup(func() {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			return
		}
		kill := exec.Command(zmxtest.Binary(t), "kill", "*")
		kill.Env = []string{"ZMX_DIR=" + zmxDir, "HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		out, err := kill.CombinedOutput()
		t.Logf("end what the run left in %s: %v\n%s", dir, err, out)
		harnesstest.PollUntil(t, 10*time.Second, 50*time.Millisecond, func() bool { return len(carrying(t, dir)) == 0 })
		_ = os.RemoveAll(dir)
	})
	return dir
}

// carrying is the processes whose environment names dir's zmx directory.
func carrying(t *testing.T, dir string) []int {
	t.Helper()
	procs, err := proctable.List()
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, p := range procs {
		if args, err := proctable.ReadArgs(p.PID); err == nil && slices.Contains(args.Env, "ZMX_DIR="+filepath.Join(dir, "zmx")) {
			pids = append(pids, p.PID)
		}
	}
	return pids
}

// assertGone fails t if dir, a run's, or a process of its is still there.
func assertGone(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat %s once the run ended = %v, want it removed", dir, err)
	}
	if left := carrying(t, dir); len(left) != 0 {
		t.Errorf("processes %v of %s outlived the run", left, dir)
	}
}

func assertExited(t *testing.T, what, pid string) {
	t.Helper()
	n, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatalf("%s's pid = %q", what, pid)
	}
	if exited, err := proctable.Exited(n); err != nil || !exited {
		t.Errorf("%s, process %d, outlived the run: %v", what, n, err)
	}
}

func TestScriptGivesARunOneDirectoryForEverythingAgainstZmx(t *testing.T) {
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; env; exit 7`))
	dir := ownDir(t, r.lines(t, 1)[0])

	if code := r.code(t); code != 7 {
		t.Errorf("exit code = %d, want the command's, 7", code)
	}

	env := strings.Split(read(t, r.stdout), "\n")[1:]
	value := xdg.EnvSlice(env)
	for _, name := range append(xdg.Variables(), "ZMX_DIR", "HOME", "ZDOTDIR") {
		if !strings.HasPrefix(value(name), dir+"/") {
			t.Errorf("%s = %q, want it in %s", name, value(name), dir)
		}
	}
	for _, name := range []string{"ZMX_SESSION", "ZMX_SESSION_PREFIX", "TMUX", "TMUX_PANE", "PORTAL_LOG_LEVEL"} {
		if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") }) {
			t.Errorf("%s = %q passes to the run, want it gone", name, value(name))
		}
	}
	if want := filepath.Join(dir, "bin") + ":" + filepath.Dir(zmxtest.Binary(t)) + ":"; !strings.HasPrefix(value("PATH"), want) {
		t.Errorf("PATH = %q, want the build and its zmx first: %s", value("PATH"), want)
	}
	assertGone(t, dir)
}

// The integration tag compiles in the sandboxes: with the registry naming the
// run's state directory alone, the build sees no daemon but its own, and with
// no directory named for adapters it opens no window.
func TestScriptsBuildSeesNoDaemonButItsOwnAndOpensNoWindowAgainstZmx(t *testing.T) {
	wait, open := gate(t)
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; env; echo; echo end; `+wait))
	dir := ownDir(t, r.lines(t, 1)[0])

	info, err := buildinfo.ReadFile(filepath.Join(dir, "bin", "portal"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (debug.BuildSetting{Key: "-tags", Value: "integration"}); !slices.Contains(info.Settings, want) {
		t.Errorf("the build's settings = %v, want %v among them", info.Settings, want)
	}
	var env []string
	harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		env = strings.Split(read(t, r.stdout), "\n")
		return slices.Contains(env, "end")
	})
	value := xdg.EnvSlice(env)
	if got, want := read(t, value(state.SandboxRegistryEnv)), value("PORTAL_STATE_DIR")+"\n"; got != want {
		t.Errorf("the daemons' registry holds %q, want the run's state directory alone, %q", got, want)
	}
	if got := value(spawn.AdapterSandboxEnv); got != "" {
		t.Errorf("%s = %q, want no adapter allowed", spawn.AdapterSandboxEnv, got)
	}

	open()
	r.code(t)
	assertGone(t, dir)
}

func TestScriptRunsTheBuildAndEndsItsSessionsAgainstZmx(t *testing.T) {
	r := start(t, script(t, "/bin/sh", "-c", strings.Join([]string{
		"set -e",
		`echo "$ZMX_DIR"`,
		`mkdir "$HOME/myproj"`,
		`portal open -p "$HOME/myproj" >&2`,
		"portal list --short",
		// zmx writes a file from its start, whatever is in it.
		"zmx list --short | cat",
		"/bin/sh -lc 'command -v portal'",
	}, "\n")))
	dir := ownDir(t, r.lines(t, 1)[0])

	if code := r.code(t); code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, read(t, r.stderr))
	}
	got := r.lines(t, 5)
	if !strings.HasPrefix(got[1], "myproj-") {
		t.Errorf("portal list = %q, want the session portal open made", got[1])
	}
	if running := got[2:4]; !slices.Contains(running, "_portal-saver") || !slices.Contains(running, got[1]) {
		t.Errorf("zmx list = %q, want the session and Portal's saver", running)
	}
	if want := filepath.Join(dir, "bin", "portal"); got[4] != want {
		t.Errorf("a login shell's portal = %q, want the build, %s", got[4], want)
	}
	assertGone(t, dir)
}

// bystander is a process of the test's own with extra in its environment and
// args beside its script.
func bystander(t *testing.T, extra string, args ...string) *proctest.Held {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestBystanderProcess$"}, args...)...)
	cmd.Env = append(os.Environ(), "PORTAL_TEST_BYSTANDER=1", extra)
	return proctest.Start(t, cmd, "")
}

// TestBystanderProcess is not a test: it is the body of a bystander.
func TestBystanderProcess(t *testing.T) {
	if os.Getenv("PORTAL_TEST_BYSTANDER") == "" {
		return
	}
	time.Sleep(10 * time.Minute)
}

func assertRunning(t *testing.T, what string, h *proctest.Held) {
	t.Helper()
	select {
	case <-h.Exited():
		t.Errorf("%s was ended, by %v", what, h.Status(t).Signal())
	default:
	}
}

// Any process may mention the directory: an agent given it in its prompt, or
// a shell run with a command about it.
func TestScriptLeavesABystanderAloneAgainstZmx(t *testing.T) {
	_, stateDir := portaltest.IsolateStateForTest(t)
	portaltest.RegisterStateDirTeardownGuard(t, stateDir)
	others := zmxtest.New(t)
	if _, err := others.Create(t.Context(), "elsewhere", t.TempDir(), []string{"/bin/sleep", "1000"}); err != nil {
		t.Fatal(err)
	}
	wait, open := gate(t)
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; `+wait))
	zmxDir := r.lines(t, 1)[0]
	dir := ownDir(t, zmxDir)
	mentions := bystander(t, "NOTE=nothing", "look in", "ZMX_DIR="+zmxDir, "for it")
	quotes := bystander(t, "PROMPT=look in ZMX_DIR="+zmxDir+" for it")

	open()
	if code := r.code(t); code != 0 {
		t.Errorf("exit code = %d, want 0: neither process is the run's\nstderr: %s", code, read(t, r.stderr))
	}

	assertGone(t, dir)
	assertRunning(t, "a process with the directory in its arguments", mentions)
	assertRunning(t, "a process that quotes the directory in another variable", quotes)
	if s, err := others.Session(t.Context(), "elsewhere"); err != nil || !s.Answered {
		t.Errorf("the session in another zmx directory = %+v, %v; want it running", s, err)
	}
}

// Whatever a run can't end by asking zmx is somebody's to look at.
func TestScriptLeavesWhatWontEndAndSaysSoAgainstZmx(t *testing.T) {
	wait, open := gate(t)
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; `+wait))
	zmxDir := r.lines(t, 1)[0]
	dir := ownDir(t, zmxDir)
	stays := bystander(t, "ZMX_DIR="+zmxDir)
	t.Cleanup(func() { _ = stays.Signal(stays.PID(), syscall.SIGKILL) })

	open()
	if code := r.code(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}

	assertRunning(t, "a process of the directory's", stays)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
	for _, want := range []string{dir, fmt.Sprintf("process %d", stays.PID())} {
		if got := read(t, r.stderr); !strings.Contains(got, want) {
			t.Errorf("stderr = %q, want it to name %q", got, want)
		}
	}
}

// macOS hides the environment of its own programs, /bin/sh among them, so one
// the command left behind says nothing of whose it is.
func TestScriptNamesAShellItsCommandLeftBehindAgainstZmx(t *testing.T) {
	wait, open := gate(t)
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; (trap '' HUP; `+wait+`) >/dev/null 2>&1 & echo $!`))
	t.Cleanup(open)
	printed := r.lines(t, 2)
	dir := ownDir(t, printed[0])

	if code := r.code(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}

	if _, err := os.Stat(dir); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
	for _, want := range []string{dir, "process " + printed[1]} {
		if got := read(t, r.stderr); !strings.Contains(got, want) {
			t.Errorf("printed %q, want it to name %q", got, want)
		}
	}
}

func TestScriptRunsApartFromAnotherAgainstZmx(t *testing.T) {
	const command = `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; portal list --short; `
	waitFirst, endFirst := gate(t)
	waitSecond, endSecond := gate(t)
	first := start(t, script(t, "/bin/sh", "-c", command+waitFirst))
	second := start(t, script(t, "/bin/sh", "-c", command+waitSecond+"; portal list --short"))
	firstDir, secondDir := ownDir(t, first.lines(t, 1)[0]), ownDir(t, second.lines(t, 1)[0])
	if firstDir == secondDir {
		t.Fatalf("both runs are in %s", firstDir)
	}
	first.lines(t, 2)
	session := second.lines(t, 2)[1]

	endFirst()
	if code := first.code(t); code != 0 {
		t.Errorf("the first run's exit code = %d, want 0\nstderr: %s", code, read(t, first.stderr))
	}
	assertGone(t, firstDir)

	endSecond()
	if code := second.code(t); code != 0 {
		t.Errorf("the second run's exit code = %d, want 0\nstderr: %s", code, read(t, second.stderr))
	}
	if got := second.lines(t, 3)[2]; got != session {
		t.Errorf("the second run listed %q once the first had ended, want its session, %q", got, session)
	}
	assertGone(t, secondDir)
}

// Each step of a run a build may be in: the program the script becomes, then
// Portal.
var builds = map[string]string{
	"the script's own build": "./cmd/scratchportal",
	"Portal's build":         "-tags integration",
}

// withGo has cmd's go run body, shell code, in place of the build holding
// naming in its arguments. The file returned gets that build's pid, then its
// arguments.
func withGo(t *testing.T, cmd *exec.Cmd, naming, body string) (asked string) {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	asked = filepath.Join(t.TempDir(), "asked")
	fake := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in\n*' %s '*)\n\tprintf '%%s\\n' \"$$\" \"$*\" >'%s.new'\n\tmv '%[2]s.new' '%[2]s'\n\t%s\n\t;;\nesac\nexec '%s' \"$@\"\n", naming, asked, body, real)
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	return asked
}

// builtInto is the directory the build withGo wrote asked of was to make its
// binary in, and its pid.
func builtInto(t *testing.T, asked string) (dir, pid string) {
	t.Helper()
	var lines []string
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		data, err := os.ReadFile(asked)
		lines = strings.Split(string(data), "\n")
		return err == nil
	}) {
		t.Fatal("the build was never asked for")
	}
	words := strings.Fields(lines[1])
	return filepath.Dir(words[slices.Index(words, "-o")+1]), lines[0]
}

func TestScriptLeavesNothingOfABuildThatFailsAgainstZmx(t *testing.T) {
	for name, naming := range builds {
		t.Run(name, func(t *testing.T) {
			cmd := script(t, "/bin/sh", "-c", "echo ran")
			asked := withGo(t, cmd, naming, "echo it does not compile >&2; exit 1")
			r := start(t, cmd)

			if code := r.code(t); code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}

			if out, errs := read(t, r.stdout), read(t, r.stderr); out != "" || !strings.Contains(errs, "it does not compile") {
				t.Errorf("printed %q, and %q on stderr; want the build's error there and the command never run", out, errs)
			}
			dir, _ := builtInto(t, asked)
			if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("stat %s = %v, want it removed", dir, err)
			}
		})
	}
}

var stops = []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM}

// stop signals the script alone, as an agent's timeout does.
func (r *scratchRun) stop(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := r.Signal(r.PID(), sig); err != nil {
		t.Fatal(err)
	}
	if code := r.code(t); code != 128+int(sig) {
		t.Errorf("exit code = %d, want %d\nstderr: %s", code, 128+int(sig), read(t, r.stderr))
	}
}

func TestScriptStoppedDuringABuildLeavesNothingAgainstZmx(t *testing.T) {
	for name, naming := range builds {
		for _, sig := range stops {
			t.Run(name+" "+sig.String(), func(t *testing.T) {
				cmd := script(t, "/bin/sh", "-c", "echo ran")
				// It takes an INT as the go command does, which a shell's
				// background command is started ignoring.
				asked := withGo(t, cmd, naming, `exec /usr/bin/perl -e '$SIG{INT} = "DEFAULT"; sleep 300'`)
				r := start(t, cmd)
				dir, pid := builtInto(t, asked)

				r.stop(t, sig)

				if out := read(t, r.stdout); out != "" {
					t.Errorf("printed %q, want the command never run", out)
				}
				if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("stat %s = %v, want it removed", dir, err)
				}
				assertExited(t, "the build", pid)
			})
		}
	}
}

func TestScriptStoppedDuringTheCommandLeavesNothingAgainstZmx(t *testing.T) {
	const live = `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; `
	commands := map[string]string{
		"":                            live + `sleep 300 & echo $!; wait`,
		" and the command ignores it": live + `trap "" INT QUIT TERM; sleep 300 & echo $!; while :; do wait; done`,
	}
	for name, command := range commands {
		for _, sig := range stops {
			t.Run(sig.String()+name, func(t *testing.T) {
				r := start(t, script(t, "/bin/sh", "-c", command))
				lines := r.lines(t, 2)
				dir := ownDir(t, lines[0])

				r.stop(t, sig)

				assertGone(t, dir)
				assertExited(t, "what the command ran", lines[1])
			})
		}
	}
}
