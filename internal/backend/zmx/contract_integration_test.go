//go:build integration

package zmx_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/shellquote"
	"github.com/leeovery/portal/internal/zmxtest"
)

// contractCeiling bounds every call in the contract over real zmx, which
// answers in milliseconds, so the cases on sessions that do not answer cost
// little.
const contractCeiling = 500 * time.Millisecond

// scanCeiling bounds every call beside a crashed session, whose socket is proved
// to have no daemon by a read of every process on the machine: a busy one takes
// longer over that than a zmx over its answer.
const scanCeiling = 5 * time.Second

// zmxSubject runs the driver over the pinned zmx build. It makes sessions
// with zmx run, which takes names zmx attach reads as flags; a stopped daemon
// is silent, and a SIGKILLed one leaves a socket that refuses.
type zmxSubject struct {
	t *testing.T
	b *zmx.Backend
	// crashed is set once a crashed session is held.
	crashed bool
	current string
	now     time.Time
	// printing is what each session HoldPrinting holds prints and reads.
	printing map[string]printing
}

// printing is a session whose program prints what is written to a pipe, and
// keeps what its terminal sends it in a file.
type printing struct {
	pipe *os.File
	read string
}

func (s *zmxSubject) Backend() backend.Backend {
	ceiling := contractCeiling
	if s.crashed {
		ceiling = scanCeiling
	}
	zmx.ShortenCeilings(s.b, ceiling)
	if s.current == "" {
		return s.b
	}
	b := mustNew(s.t, zmx.Config{
		Binary: zmxtest.Binary(s.t),
		Dir:    s.b.Dir(),
		Environ: func() []string {
			return []string{"PATH=/usr/bin:/bin", "ZMX_DIR=" + s.b.Dir(), "ZMX_SESSION=" + s.current}
		},
	})
	zmx.ShortenCeilings(b, ceiling)
	zmx.FakeNow(b, s.now)
	return b
}

func (s *zmxSubject) Hold(t *testing.T, name string, state backendtest.State) backend.Session {
	t.Helper()
	dir := t.TempDir()
	s.run(t, name, dir, "sleep", "1000")
	switch state {
	case backendtest.Silent:
		zmxtest.StopDaemon(t, s.b, name)
		return backend.Session{Name: name}
	case backendtest.Refusing:
		zmxtest.StopDaemon(t, s.b, name)
		fillBacklog(t, filepath.Join(s.b.Dir(), name))
		return backend.Session{Name: name}
	case backendtest.Crashed:
		crash(t, s.b, name)
		s.crashed = true
		return backend.Session{}
	}
	// A login shell still starting runs programs of its own, in other directories.
	s.awaitSleep(t, name)
	return backend.Session{Name: name, Answered: true, Dir: realDir(t, dir)}
}

// run makes the session name with zmx run in dir, typing command into its
// shell.
func (s *zmxSubject) run(t *testing.T, name, dir string, command ...string) {
	t.Helper()
	cmd := exec.Command(zmxtest.Binary(t), append([]string{"run", name, "-d"}, command...)...)
	cmd.Env = []string{"ZMX_DIR=" + s.b.Dir(), "HOME=" + t.TempDir(), "PATH=/usr/bin:/bin", "SHELL=/bin/sh"}
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("zmx run %q = %q, %v", name, out, err)
	}
}

// HoldPrinting makes a session whose shell, once its terminal sends what it
// reads as it is and echoes none of it, runs one cat from a pipe to the terminal
// and one from the terminal to a file.
func (s *zmxSubject) HoldPrinting(t *testing.T, name string) func(string) {
	t.Helper()
	dir := t.TempDir()
	pipe, read := filepath.Join(dir, "print"), filepath.Join(dir, "read")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	// Open for reading too, so neither this open nor a write waits for the cat,
	// and the cat never reads an end.
	f, err := os.OpenFile(pipe, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	script := "stty raw -echo; cat <print & exec cat >>read"
	if _, err := s.b.Create(t.Context(), name, dir, []string{"/bin/sh", "-c", script}, "PATH=/usr/bin:/bin"); err != nil {
		t.Fatalf("Create = %v", err)
	}
	if !harnesstest.PollUntil(t, settle, 10*time.Millisecond, func() bool {
		_, err := os.Stat(read)
		return err == nil
	}) {
		t.Fatalf("session %s's shell never came to read its terminal", name)
	}
	s.printing[name] = printing{pipe: f, read: read}
	return func(printed string) {
		if _, err := f.WriteString(printed); err != nil {
			t.Errorf("print in session %s: %v", name, err)
		}
	}
}

// Ask waits a second for the answer, which zmx gives at once.
func (s *zmxSubject) Ask(t *testing.T, session string) string {
	t.Helper()
	p := s.printing[session]
	if err := os.Truncate(p.read, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.pipe.WriteString("\x1b[c"); err != nil {
		t.Fatal(err)
	}
	var answer []byte
	harnesstest.PollUntil(t, time.Second, 10*time.Millisecond, func() bool {
		read, err := os.ReadFile(p.read)
		answer = bytes.Trim(read, "\x00")
		return err == nil && bytes.HasSuffix(answer, []byte("c"))
	})
	return string(answer)
}

// HoldWorkingIn makes the session in a directory of its own and types into
// its shell a sh that moves to dir and execs sleep, and returns once the
// shell's child runs sleep: the shell, which sends no OSC 7, leaves the
// session recording the directory it was made in.
func (s *zmxSubject) HoldWorkingIn(t *testing.T, name, dir string) backend.Session {
	t.Helper()
	made := t.TempDir()
	s.run(t, name, made, "/bin/sh", "-c", "cd "+shellquote.Single(dir)+" && exec /bin/sleep 1000")
	s.awaitSleep(t, name)
	return backend.Session{Name: name, Answered: true, Dir: realDir(t, made)}
}

// awaitSleep returns once the session's shell runs the sleep typed into it.
func (s *zmxSubject) awaitSleep(t *testing.T, name string) {
	t.Helper()
	session, err := s.b.Session(t.Context(), name)
	if err != nil {
		t.Fatalf("Session(%q) = %v", name, err)
	}
	if !harnesstest.PollUntil(t, settle, 20*time.Millisecond, func() bool {
		procs, err := proctable.List()
		return err == nil && slices.ContainsFunc(procs, func(p proctable.Process) bool {
			return p.PPID == session.PID && p.Command == "sleep"
		})
	}) {
		t.Fatalf("session %s's shell, process %d, never ran sleep", name, session.PID)
	}
}

// HoldRunningTogether types a pipeline of two sleeps into the session's shell.
func (s *zmxSubject) HoldRunningTogether(t *testing.T, name string) {
	t.Helper()
	s.run(t, name, t.TempDir(), "/bin/sh", "-c", "/bin/sleep 1000 | /bin/sleep 1000")
	session, err := s.b.Session(t.Context(), name)
	if err != nil {
		t.Fatalf("Session(%q) = %v", name, err)
	}
	if !harnesstest.PollUntil(t, settle, 20*time.Millisecond, func() bool {
		there, err := s.b.Foreground([]backend.Session{session})
		return err == nil && len(there[name]) == 2
	}) {
		t.Fatalf("session %s never ran two programs together", name)
	}
}

// HoldShell types a bash into the session's shell, with startup files of its own or a
// script to run.
func (s *zmxSubject) HoldShell(t *testing.T, name string, shape backendtest.ShellShape) {
	t.Helper()
	bash := []string{"/bin/bash", "--rcfile"}
	var lines string
	switch shape {
	case backendtest.SuspendedJob:
		// Stopped once it is a sleep, which it is only a moment after it is begun.
		lines = "set -m\n/bin/sleep 1000 &\nuntil [ \"$(ps -o comm= -p $!)\" = /bin/sleep ]; do :; done\nkill -STOP $!\n"
	case backendtest.StartupHelper:
		lines = "/bin/sleep 1000 &\n"
	case backendtest.RunningScript:
		bash, lines = bash[:1], "/bin/sleep 1000\n:\n"
	}
	file := filepath.Join(t.TempDir(), backendtest.ScriptName)
	if err := os.WriteFile(file, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	s.run(t, name, t.TempDir(), append(bash, file)...)
	session, err := s.b.Session(t.Context(), name)
	if err != nil {
		t.Fatalf("Session(%q) = %v", name, err)
	}
	if !harnesstest.PollUntil(t, settle, 20*time.Millisecond, func() bool {
		return slices.ContainsFunc(under(t, session.PID), func(p proctable.Process) bool {
			return p.Command == "sleep" && p.Stopped == (shape == backendtest.SuspendedJob)
		})
	}) {
		t.Fatalf("session %s's bash never ran its sleep", name)
	}
}

// HoldRecordingNone has the session told a path too long for zmx's record.
func (s *zmxSubject) HoldRecordingNone(t *testing.T, name, dir string) {
	t.Helper()
	s.HoldWorkingIn(t, name, dir)
	if err := s.b.ReportDir(t.Context(), name, "/srv/"+strings.Repeat("deep/", 60)); err != nil {
		t.Fatalf("ReportDir = %v", err)
	}
}

// RunIn runs a sleep in dir, which starts there.
func (s *zmxSubject) RunIn(t *testing.T, dir string) int {
	t.Helper()
	cmd := exec.Command("/bin/sleep", "1000")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd.Process.Pid
}

func (s *zmxSubject) SetCurrent(name string) { s.current = name }

func (s *zmxSubject) SetNow(now time.Time) {
	s.now = now
	zmx.FakeNow(s.b, now)
}

// Lead attaches a client by the Backend's attach command, which Track marks,
// to the session no client leads, which makes it the leader.
func (s *zmxSubject) Lead(t *testing.T, session, variable, value string) {
	t.Helper()
	attach, err := s.b.AttachCommand(t.Context(), session)
	if err != nil {
		t.Fatalf("AttachCommand(%q) = %v", session, err)
	}
	zmxtest.Run(t, s.b.Track(attach, variable, value))
	awaitLeader(t, s.b, session)
}

// runTyped is in the command RunConnected's run types into the session.
const runTyped = "run-typed"

// RunConnected starts a zmx run on the session, whose program, the sleep
// Hold typed, never reads the command, so the run stays connected waiting on
// its end. zmx handles a client's messages in order, and a run sends the
// Resize that makes it the leader of a session no client leads before its
// command; so once the session's screen shows the command typed, the run
// leads.
func (s *zmxSubject) RunConnected(t *testing.T, session string) {
	t.Helper()
	zmxtest.Run(t, backend.Command{
		Argv: []string{zmxtest.Binary(t), "run", session, "true", runTyped},
		Env:  []string{"ZMX_DIR=" + s.b.Dir(), "HOME=" + t.TempDir(), "PATH=/usr/bin:/bin", "SHELL=/bin/sh"},
	})
	// The run reads no stdin, so it ends only as its connection does: a
	// detach of every client, before zmxtest.Run's cleanup waits for it.
	t.Cleanup(func() { _ = s.b.Detach(context.Background(), session) })
	if !harnesstest.PollUntil(t, settle, 20*time.Millisecond, func() bool {
		screen, err := s.b.History(t.Context(), session, 0)
		return err == nil && bytes.Contains(screen, []byte(runTyped))
	}) {
		t.Fatalf("session %s never showed the run's command", session)
	}
}

// Program names the file pid exec'd as the kernel keeps it: zmx for the
// daemon's own child until it execs the session's command.
func (s *zmxSubject) Program(t *testing.T, pid int) string {
	t.Helper()
	procs, err := proctable.List()
	if err != nil {
		t.Fatalf("list processes: %v", err)
	}
	for _, p := range procs {
		if p.PID == pid {
			return p.Command
		}
	}
	return ""
}

// SpeakOtherProtocol is never asked: the subject lacks OtherProtocols.
func (s *zmxSubject) SpeakOtherProtocol(t *testing.T) {
	t.Fatal("SpeakOtherProtocol asked of a subject whose zmx speaks Portal's protocol")
}

func (s *zmxSubject) Lacks(b backendtest.Behaviour) string {
	switch b {
	case backendtest.OtherProtocols:
		return "the pinned zmx speaks Portal's protocol, and no zmx a test can run speaks another; TestCreateRefusesASessionOfAnotherProtocol shows the driver's refusal"
	case backendtest.HangingUpSessions:
		return "zmx answers every well-formed request it reads, so no real daemon hangs up without answering"
	case backendtest.HistorylessSessions:
		return "a live zmx session always has a screen to give"
	}
	return lacks(s.t, s.b.Dir(), b)
}

func TestContractAgainstZmx(t *testing.T) {
	backendtest.Contract(t, func(t *testing.T) backendtest.Subject {
		b := zmxtest.New(t)
		zmx.ShortenCeilings(b, contractCeiling)
		return &zmxSubject{t: t, b: b, now: time.Now(), printing: map[string]printing{}}
	})
}
