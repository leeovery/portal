//go:build integration

package main_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/zmxtest"
)

// Each step of a run a build may be in: the program the script becomes, then
// Portal.
var builds = map[string]string{
	"the script's own build": "./cmd/scratchportal",
	"Portal's build":         "-tags integration",
}

// withGo has cmd's go run body, shell code, in place of the build holding
// naming in its arguments. The file returned gets that build's arguments.
func withGo(t *testing.T, cmd *exec.Cmd, naming, body string) (asked string) {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	asked = filepath.Join(t.TempDir(), "asked")
	fake := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in\n*' %s '*)\n\tprintf '%%s\\n' \"$*\" >'%s.new'\n\tmv '%[2]s.new' '%[2]s'\n\t%s\n\t;;\nesac\nexec '%s' \"$@\"\n", naming, asked, body, real)
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	return asked
}

// builtInto is the directory the build withGo wrote asked of was to make its
// binary in, once it has been asked for.
func builtInto(asked string) (dir string, ok bool) {
	data, err := os.ReadFile(asked)
	if err != nil {
		return "", false
	}
	words := strings.Fields(string(data))
	return filepath.Dir(words[slices.Index(words, "-o")+1]), true
}

func awaitBuild(t *testing.T, asked string) (dir string) {
	t.Helper()
	var ok bool
	if !harnesstest.PollUntil(t, slow, 20*time.Millisecond, func() bool {
		dir, ok = builtInto(asked)
		return ok
	}) {
		t.Fatal("the build was never asked for")
	}
	return dir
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
			dir := awaitBuild(t, asked)
			if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("stat %s = %v, want it removed", dir, err)
			}
		})
	}
}

var stops = []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM}

const alone = "the script alone"

// sends is whom a stop is sent to: the script alone, as kill does, or its
// process group, as a terminal does.
var sends = map[string]func(r *scratchRun, sig syscall.Signal) error{
	alone:       func(r *scratchRun, sig syscall.Signal) error { return r.Signal(r.PID(), sig) },
	"its group": func(r *scratchRun, sig syscall.Signal) error { return r.SignalGroup(sig) },
}

// ended waits for the run to end as want says.
func (r *scratchRun) ended(t *testing.T, want int) {
	t.Helper()
	if code := r.code(t); code != want {
		t.Errorf("exit code = %d, want %d\nstderr: %s", code, want, read(t, r.stderr))
	}
}

// signalled is a program that opens ready once it can be signalled, and says by
// its exit code which signal ended it. None ends it outright, since macOS
// writes a crash report for a program a QUIT ends.
func signalled(ready gate) string {
	return fmt.Sprintf(`/usr/bin/perl -e 'my %%n = (HUP => 1, INT => 2, QUIT => 3, TERM => 15); for my $s (keys %%n) { $SIG{$s} = sub { exit 128 + $n{$s} } } open my $f, ">", "%s"; sleep 300'`, ready.file())
}

// A build is sent nothing, so what a signal to the script alone stops is what
// would have come after it. A terminal's signals reach the build too.
func TestScriptStoppedDuringABuildStartsNothingAndLeavesNothingAgainstZmx(t *testing.T) {
	for name, naming := range builds {
		for whom, send := range sends {
			for _, sig := range stops {
				t.Run(fmt.Sprintf("%s, %s to %s", name, sig, whom), func(t *testing.T) {
					ready, built := newGate(t), newGate(t)
					body := "exec " + signalled(ready)
					if whom == alone {
						body = `trap 'echo "the build was signalled" >&2' HUP INT QUIT TERM; : >'` + ready.file() + "'; " + built.shell() + "; /bin/sleep 1; exit 0"
					}
					cmd := script(t, "/bin/sh", "-c", "echo ran")
					asked := withGo(t, cmd, naming, body)
					r := start(t, cmd)
					dir := awaitBuild(t, asked)
					ready.await(t)

					if err := send(r, sig); err != nil {
						t.Fatal(err)
					}
					built.open(t)

					r.ended(t, 128+int(sig))
					if out, errs := read(t, r.stdout), read(t, r.stderr); out != "" || strings.Contains(errs, "signalled") {
						t.Errorf("printed %q, and %q on stderr; want the command never run and the build left alone", out, errs)
					}
					if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
						t.Errorf("stat %s = %v, want it removed", dir, err)
					}
				})
			}
		}
	}
}

func TestScriptStoppedDuringTheCommandStopsItAndLeavesNothingAgainstZmx(t *testing.T) {
	for whom, send := range sends {
		for _, sig := range stops {
			t.Run(fmt.Sprintf("%s to %s", sig, whom), func(t *testing.T) {
				ready := newGate(t)
				r := start(t, quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; mkdir "$HOME/p"; portal open -p "$HOME/p" >&2; exec `+signalled(ready)))
				dir := ownDir(t, r.lines(t, 1)[0])
				ready.await(t)

				if err := send(r, sig); err != nil {
					t.Fatal(err)
				}

				r.ended(t, 128+int(sig))
				assertGone(t, dir)
			})
		}
	}
}

// Portal ends an attach by itself, however its client and its terminal stall,
// if it is given the time to.
func TestScriptGivesItsCommandAsLongToEndAsPortalMayTakeAgainstZmx(t *testing.T) {
	r := start(t, quick(t, "/usr/bin/perl", "-e", fmt.Sprintf(
		`$| = 1; $SIG{TERM} = sub { select undef, undef, undef, %g; print "ended by itself\n"; exit 7 }; print "$ENV{ZMX_DIR}\n"; sleep 300`, runner.TearDownWait.Seconds())))
	dir := ownDir(t, r.lines(t, 1)[0])

	if err := r.Signal(r.PID(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	r.ended(t, 7)
	if got := r.lines(t, 2)[1]; got != "ended by itself" {
		t.Errorf("the command said %q, want it left to end by itself", got)
	}
	assertGone(t, dir)
}

func TestScriptKillsACommandThatIgnoresItsSignalAndNothingItRanAgainstZmx(t *testing.T) {
	left := newGate(t)
	t.Cleanup(func() { left.open(t) })
	cmd := quick(t, "/bin/sh", "-c", `trap '' TERM; echo "$ZMX_DIR"; /bin/sh -c "$WAIT" & echo $!; wait; exit 0`)
	cmd.Env = append(cmd.Env, "WAIT="+left.shell())
	r := start(t, cmd)
	printed := r.lines(t, 2)
	dir := ownDir(t, printed[0])

	if err := r.Signal(r.PID(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	// Alive still, with nothing of the run's open, it holds nothing up.
	r.ended(t, 128+int(syscall.SIGKILL))
	process(t, "what the command ran", printed[1])
	assertGone(t, dir)
}

func TestScriptEndsAsItWouldHaveWhateverSignalsItMeanwhileAgainstZmx(t *testing.T) {
	for whom, send := range sends {
		for _, sig := range stops {
			t.Run(fmt.Sprintf("%s to %s", sig, whom), func(t *testing.T) {
				ending, sent := newGate(t), newGate(t)
				log := filepath.Join(t.TempDir(), "log")
				// Like the real one it fails, for want of a session to end.
				zmx := filepath.Join(t.TempDir(), "zmx")
				body := fmt.Sprintf("#!/bin/sh\necho asked >>'%s'; : >'%s'; %s; echo answered >>'%[1]s'; exit 1\n", log, ending.file(), sent.shell())
				if err := os.WriteFile(zmx, []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
				cmd := quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; exit 7`)
				cmd.Env = append(cmd.Env, zmxtest.BinaryEnv+"="+zmx)
				r := start(t, cmd)
				dir := ownDir(t, r.lines(t, 1)[0])
				ending.await(t)

				if err := send(r, sig); err != nil {
					t.Fatal(err)
				}
				sent.open(t)

				r.ended(t, 7)
				assertGone(t, dir)
				if got := read(t, log); !strings.HasPrefix(got, "asked\nanswered\n") {
					t.Errorf("zmx was %q, want its first ask left to be answered", got)
				}
			})
		}
	}
}

func TestScriptIgnoresAHangupItWasStartedIgnoringAgainstZmx(t *testing.T) {
	held := newGate(t)
	cmd := quick(t, "/bin/sh", "-c", `echo "$ZMX_DIR"; `+held.shell()+"; exit 7")
	// As nohup starts it.
	cmd.Path, cmd.Args = "/bin/sh", append([]string{"sh", "-c", `trap '' HUP; exec "$@"`, "sh"}, cmd.Args...)
	r := start(t, cmd)
	dir := ownDir(t, r.lines(t, 1)[0])

	for whom, send := range sends {
		if err := send(r, syscall.SIGHUP); err != nil {
			t.Fatalf("to %s: %v", whom, err)
		}
	}
	held.open(t)

	r.ended(t, 7)
	assertGone(t, dir)
}
