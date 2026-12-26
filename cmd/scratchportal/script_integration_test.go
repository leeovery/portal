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

// slow bounds each wait for a run, a build of Portal on a loaded machine among
// them.
const slow = 3 * time.Minute

// script is scripts/scratch-portal running argv, from an environment that
// stands in for a person's: every path in it is the test's own, so a script
// that passed one on would reach nothing real. It has no terminal, whatever the
// tests were run from, and leads its process group.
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// quick is script, but its build of Portal is a copy of the one the tests
// share, for a test of anything but that build.
func quick(t *testing.T, argv ...string) *exec.Cmd {
	t.Helper()
	cmd := script(t, argv...)
	asked := withGo(t, cmd, builds["Portal's build"], fmt.Sprintf(`while [ "$1" != -o ]; do shift; done; exec /bin/cp '%s' "$2"`, portalbintest.Build(t)))
	t.Cleanup(func() {
		if bin, ok := builtInto(asked); ok {
			sweep(t, filepath.Dir(bin))
		}
	})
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
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the run said on stderr: %s", read(t, r.stderr))
		}
	})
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

// gate is a file a process waits for. One left waiting ends once the test's
// directory goes, and in time whatever becomes of the test.
type gate struct{ dir string }

func newGate(t *testing.T) gate {
	t.Helper()
	return gate{dir: t.TempDir()}
}

func (g gate) file() string { return filepath.Join(g.dir, "gate") }

// shell is the shell code that waits.
func (g gate) shell() string {
	return fmt.Sprintf(`n=0; while [ -d '%s' ] && [ ! -e '%s' ] && [ $((n += 1)) -lt 6000 ]; do /bin/sleep 0.1; done`, g.dir, g.file())
}

func (g gate) open(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(g.file(), nil, 0o600); err != nil {
		t.Error(err)
	}
}

// await waits for a process to open the gate.
func (g gate) await(t *testing.T) {
	t.Helper()
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		_, err := os.Stat(g.file())
		return err == nil
	}) {
		t.Fatal("the gate was never opened")
	}
}

// ownDir is the directory a run is in, given its zmx directory. The test sweeps
// it.
func ownDir(t *testing.T, zmxDir string) string {
	t.Helper()
	dir := filepath.Dir(zmxDir)
	t.Cleanup(func() { sweep(t, dir) })
	return dir
}

// sweep ends the sessions of a run in dir and removes it, should the run have
// left it, as one a failed test kills does. dir must be one the script makes.
func sweep(t *testing.T, dir string) {
	t.Helper()
	if made, err := filepath.Match("/tmp/scratch-portal.*", dir); err != nil || !made {
		t.Errorf("the run is in %q, want a directory of the script's own", dir)
		return
	}
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return
	}
	kill := exec.Command(zmxtest.Binary(t), "kill", "*")
	kill.Env = []string{"ZMX_DIR=" + filepath.Join(dir, "zmx"), "HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
	out, err := kill.CombinedOutput()
	t.Logf("end what the run left in %s: %v\n%s", dir, err, out)
	harnesstest.PollUntil(t, 10*time.Second, 50*time.Millisecond, func() bool { return len(carrying(t, dir)) == 0 })
	if err := os.RemoveAll(dir); err != nil {
		t.Error(err)
	}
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

// process is the pid a run printed, read as the kernel has it now.
func process(t *testing.T, what, pid string) proctable.Process {
	t.Helper()
	n, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatalf("%s's pid = %q", what, pid)
	}
	p, err := proctable.Read(n)
	if err != nil {
		t.Fatalf("%s: %v, want it running", what, err)
	}
	return p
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
	held := newGate(t)
	r := start(t, script(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; env; echo; echo end; `+held.shell()))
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

	held.open(t)
	r.code(t)
	assertGone(t, dir)
}

// One go filled in the run's own home would be read-only, and so would keep the
// directory from being removed.
func TestScriptsCommandUsesTheCallersGoCachesAgainstZmx(t *testing.T) {
	caches := []string{"GOMODCACHE", "GOCACHE"}
	cmd := quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; go env `+strings.Join(caches, " "))
	// The caller's go finds them by its home alone, as most do.
	cmd.Env = slices.DeleteFunc(cmd.Env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(caches, name)
	})
	config := filepath.Join(xdg.EnvSlice(cmd.Env)("HOME"), "Library", "Application Support", "go")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	var env strings.Builder
	want := make([]string, 0, len(caches))
	for _, name := range caches {
		want = append(want, os.Getenv(name))
		_, _ = fmt.Fprintf(&env, "%s=%s\n", name, os.Getenv(name))
	}
	if err := os.WriteFile(filepath.Join(config, "env"), []byte(env.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	r := start(t, cmd)
	dir := ownDir(t, r.lines(t, 1)[0])

	if code := r.code(t); code != 0 {
		t.Errorf("exit code = %d, want 0\nstderr: %s", code, read(t, r.stderr))
	}
	if got := r.lines(t, 3)[1:]; !slices.Equal(got, want) {
		t.Errorf("a go command in the run has the caches %q, want the caller's, %q", got, want)
	}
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

// bystander is a process of the test's own, leading a process group, with extra
// in its environment and args beside its script.
func bystander(t *testing.T, extra string, args ...string) *proctest.Held {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestBystanderProcess$"}, args...)...)
	cmd.Env = append(os.Environ(), "PORTAL_TEST_BYSTANDER=1", extra)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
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

// strangers is what a run in dir has beside it that is none of its business:
// processes that mention the directory, as an agent given it in its prompt
// does, and one in the script's own process group, as a pipeline has.
func strangers(t *testing.T, dir string, neighbour *proctest.Held) map[string]*proctest.Held {
	t.Helper()
	zmxDir := "ZMX_DIR=" + filepath.Join(dir, "zmx")
	return map[string]*proctest.Held{
		"a process with the directory in its arguments":          bystander(t, "NOTE=nothing", "look in", zmxDir, dir),
		"a process that quotes the directory in its environment": bystander(t, "PROMPT=look in "+zmxDir+" for it"),
		"a process in the script's own process group":            neighbour,
	}
}

// beside has cmd run in neighbour's process group.
func beside(cmd *exec.Cmd, neighbour *proctest.Held) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: neighbour.PID()}
	return cmd
}

func TestScriptLeavesAStrangerAloneAgainstZmx(t *testing.T) {
	_, stateDir := portaltest.IsolateStateForTest(t)
	portaltest.RegisterStateDirTeardownGuard(t, stateDir)
	others := zmxtest.New(t)
	if _, err := others.Create(t.Context(), "elsewhere", t.TempDir(), []string{"/bin/sleep", "1000"}); err != nil {
		t.Fatal(err)
	}
	held := newGate(t)
	neighbour := bystander(t, "NOTE=nothing")
	r := start(t, beside(quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; `+held.shell()), neighbour))
	dir := ownDir(t, r.lines(t, 1)[0])
	strangers := strangers(t, dir, neighbour)

	held.open(t)
	if code := r.code(t); code != 0 {
		t.Errorf("exit code = %d, want 0: none of them is the run's\nstderr: %s", code, read(t, r.stderr))
	}

	assertGone(t, dir)
	for what, p := range strangers {
		assertRunning(t, what, p)
	}
	if s, err := others.Session(t.Context(), "elsewhere"); err != nil || !s.Answered {
		t.Errorf("the session in another zmx directory = %+v, %v; want it running", s, err)
	}
}

// Whatever zmx can't end is somebody's to look at.
func TestScriptKeepsTheDirectoryForAProcessOfItsZmxDirectoryAgainstZmx(t *testing.T) {
	held := newGate(t)
	neighbour := bystander(t, "NOTE=nothing")
	r := start(t, beside(quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; `+held.shell()), neighbour))
	zmxDir := r.lines(t, 1)[0]
	dir := ownDir(t, zmxDir)
	strangers := strangers(t, dir, neighbour)
	// The directory by its other name, for /tmp is a link.
	stays := bystander(t, "ZMX_DIR=/private"+zmxDir)
	t.Cleanup(func() { _ = stays.Signal(stays.PID(), syscall.SIGKILL) })

	held.open(t)
	if code := r.code(t); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}

	assertRunning(t, "a process of the directory's", stays)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("stat the directory = %v, want it kept", err)
	}
	said := read(t, r.stderr)
	if want := fmt.Sprintf("still using %s, which is left there: process %d\n", dir, stays.PID()); !strings.HasSuffix(said, want) {
		t.Errorf("stderr = %q, want it to end %q", said, want)
	}
	for what, p := range strangers {
		assertRunning(t, what, p)
	}
}

func TestScriptRunsApartFromAnotherAgainstZmx(t *testing.T) {
	const command = `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; portal list --short; `
	endFirst := newGate(t)
	endSecond := newGate(t)
	first := start(t, quick(t, "/bin/sh", "-c", command+endFirst.shell()))
	second := start(t, quick(t, "/bin/sh", "-c", command+endSecond.shell()+"; portal list --short"))
	firstDir, secondDir := ownDir(t, first.lines(t, 1)[0]), ownDir(t, second.lines(t, 1)[0])
	if firstDir == secondDir {
		t.Fatalf("both runs are in %s", firstDir)
	}
	first.lines(t, 2)
	session := second.lines(t, 2)[1]

	endFirst.open(t)
	if code := first.code(t); code != 0 {
		t.Errorf("the first run's exit code = %d, want 0\nstderr: %s", code, read(t, first.stderr))
	}
	assertGone(t, firstDir)

	endSecond.open(t)
	if code := second.code(t); code != 0 {
		t.Errorf("the second run's exit code = %d, want 0\nstderr: %s", code, read(t, second.stderr))
	}
	if got := second.lines(t, 3)[2]; got != session {
		t.Errorf("the second run listed %q once the first had ended, want its session, %q", got, session)
	}
	assertGone(t, secondDir)
}
