package zmx_test

import (
	"encoding/binary"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/proctable"
)

// daemonSubject runs the driver over fake daemons: each answers as zmx does,
// stays silent, hangs up, or leaves a socket that refuses.
type daemonSubject struct {
	t       *testing.T
	dir     string
	info    []byte
	current string
	now     time.Time
	// broadcasts has the daemons send output as zmx to 1.0.1 does.
	broadcasts bool

	mu       sync.Mutex
	leaders  map[string][]byte
	cwds     map[string]string
	pids     map[string]int32
	refusing []zmx.Process
	working  []zmx.Process
	attached map[string]zmx.Process
}

// Backend reads a process table in which a daemon holds the socket of each
// session held refusing so far, and none holds a crashed one's, in which each
// session held working runs a process of its own, and in which a zmx attach is
// connected to each session led.
func (s *daemonSubject) Backend() backend.Backend {
	b := newBackend(s.t, s.dir, "PATH=/usr/bin:/bin", "ZMX_DIR="+s.dir, "ZMX_SESSION="+s.current)
	zmx.FakeProcessesFrom(b, func() ([]zmx.Process, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Concat(s.refusing, s.working, slices.Collect(maps.Values(s.attached))), nil
	})
	zmx.FakeNow(b, s.now)
	return b
}

// Hold takes the place of a socket left there, as zmx does a crashed session's.
func (s *daemonSubject) Hold(t *testing.T, name string, state backendtest.State) backend.Session {
	_ = os.Remove(filepath.Join(s.dir, name))
	switch state {
	case backendtest.Answering:
		s.HoldPrinting(t, name)
	case backendtest.Historyless:
		serve(t, s.dir, name, anyRequest(s.info, nil))
	case backendtest.Silent:
		serve(t, s.dir, name, silent)
		return backend.Session{Name: name}
	case backendtest.Refusing:
		refusing(t, s.dir, name)
		s.mu.Lock()
		s.refusing = append(s.refusing, daemonOf(100+len(s.refusing), s.dir, name))
		s.mu.Unlock()
		return backend.Session{Name: name}
	case backendtest.Crashed:
		refusing(t, s.dir, name)
		return backend.Session{}
	case backendtest.HangingUp:
		serve(t, s.dir, name, hangingUp())
		return backend.Session{Name: name}
	}
	return fixtureListing(s.info, name)
}

func (s *daemonSubject) HoldPrinting(t *testing.T, name string) func(string) {
	told := &clients{broadcasts: s.broadcasts}
	serve(t, s.dir, name, fakeSession{
		info:     func() []byte { return s.infoOf(name) },
		screen:   []byte("screen"),
		leader:   func() []byte { return s.leader(name) },
		detached: func() { s.unlead(name) },
		output:   func(p []byte) { s.output(name, p) },
		clients:  told,
	}.answer)
	return told.print
}

// Ask is never asked: a fake daemon's session runs no program.
func (s *daemonSubject) Ask(t *testing.T, session string) string {
	t.Fatalf("Ask(%s) asked of a subject with no program", session)
	return ""
}

// HoldWorkingIn has the process the fixture's Info names run in dir, a
// process of the fake process table, and its Info record another directory.
func (s *daemonSubject) HoldWorkingIn(t *testing.T, name, dir string) backend.Session {
	s.HoldRecordingNone(t, name, dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cwds[name] = recordedDir
	return fixtureListing(withCwd(s.info, recordedDir), name)
}

// HoldRecordingNone leaves the session the fixture's cwd, on another host.
func (s *daemonSubject) HoldRecordingNone(t *testing.T, name, dir string) {
	held := s.Hold(t, name, backendtest.Answering)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.working = append(s.working, zmx.Process{Process: proctable.Process{PID: held.PID, PPID: 1, Started: held.Created, Command: "sleep"}, Args: proctable.Args{Argv: []string{"/bin/sleep", "1000"}}, Cwd: dir})
}

// HoldRunningTogether has the process the session's Info names, one of its own,
// be a shell with a job of two programs in the foreground.
func (s *daemonSubject) HoldRunningTogether(t *testing.T, name string) {
	const shell = 6000
	s.Hold(t, name, backendtest.Answering)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pids[name] = shell
	started := time.Now().Add(-time.Minute)
	s.working = append(s.working, leading(shell, shell+1, "zsh", ""))
	for _, pid := range []int{shell + 1, shell + 2} {
		p := child(pid, shell, shell+1, "sleep", "")
		p.Started, p.Args.Argv = started, []string{"sleep"}
		s.working = append(s.working, p)
	}
}

// HoldShell has the process the session's Info names be a bash, with a sleep under it.
func (s *daemonSubject) HoldShell(t *testing.T, name string, shape backendtest.ShellShape) {
	shell := 6100 + 10*int(shape)
	s.Hold(t, name, backendtest.Answering)
	bash, sleep := leading(shell, shell, "bash", ""), child(shell+1, shell, shell+1, "sleep", "")
	bash.Args.Argv, sleep.Args.Argv = []string{"-bash"}, []string{"sleep", "1000"}
	switch shape {
	case backendtest.SuspendedJob:
		sleep.Stopped = true
	case backendtest.StartupHelper:
		sleep.Group, sleep.ReadsTerminal = shell, false
	case backendtest.RunningScript:
		bash.Args.Argv, sleep.Group = []string{"bash", "./" + backendtest.ScriptName}, shell
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pids[name] = int32(shell)
	s.working = append(s.working, bash, sleep)
}

// RunIn has a process of the fake process table run in dir.
func (s *daemonSubject) RunIn(_ *testing.T, dir string) int {
	const pid = 5000
	s.mu.Lock()
	defer s.mu.Unlock()
	s.working = append(s.working, zmx.Process{Process: proctable.Process{PID: pid, PPID: 1, Command: "agent"}, Cwd: dir})
	return pid
}

func (s *daemonSubject) SetCurrent(name string) { s.current = name }

func (s *daemonSubject) SetNow(now time.Time) { s.now = now }

// infoOf is the fixture's Info frame, with the cwd the session last took from
// an OSC 7 in its output, and the process it was given if any.
func (s *daemonSubject) infoOf(session string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := s.info
	if cwd, ok := s.cwds[session]; ok {
		info = withCwd(info, cwd)
	}
	if pid, ok := s.pids[session]; ok {
		info = withPID(info, pid)
	}
	return info
}

// output records, verbatim, the cwd an OSC 7 that is the whole of an output
// carries, as zmx keeps a cwd its terminal reads in one.
func (s *daemonSubject) output(session string, p []byte) {
	osc, ok := strings.CutPrefix(string(p), "\x1b]7;")
	if cwd, ended := strings.CutSuffix(osc, "\x1b\\"); ok && ended {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cwds[session] = cwd
	}
}

// Lead has the session's daemon answer EnvGet as zmx does for a client that
// tracks the variable alongside one its environment lacks, and that client's
// zmx attach connected to it.
func (s *daemonSubject) Lead(_ *testing.T, session, variable, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leaders[session] = []byte("-DISPLAY\n" + variable + "=" + value + "\n")
	attached := attachedTo(6000+len(s.attached), filepath.Join(s.dir, session), session)
	attached.Args.Env = append(attached.Args.Env, variable+"="+value)
	s.attached[session] = attached
}

// unlead has the session's daemon answer EnvGet as zmx does once its
// clients are detached: with no environment. None is connected to it either.
func (s *daemonSubject) unlead(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.leaders, session)
	delete(s.attached, session)
}

// attachedTo is a zmx attach on a terminal, started on the session name and
// connected to socket now, "" for none.
func attachedTo(pid int, socket, name string) zmx.Process {
	p := zmx.Process{
		Process: proctable.Process{PID: pid, PPID: 1, Terminal: true, Command: "zmx"},
		Args:    proctable.Args{Argv: []string{"/opt/bin/zmx", "attach", name}, Env: []string{"TERM=xterm"}},
		// As a person's and Portal's runner's do.
		ReadsTerminal: true,
	}
	if socket != "" {
		p.Connected = []string{socket}
	}
	return p
}

func (s *daemonSubject) leader(session string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leaders[session]
}

// Program is never asked: the subject lacks Creating, and a fake daemon's
// session runs no process of its own.
func (s *daemonSubject) Program(t *testing.T, pid int) string {
	t.Fatalf("Program(%d) asked of a subject with no session processes", pid)
	return ""
}

// SpeakOtherProtocol is never asked: the subject lacks OtherProtocols.
// TestCreateRefusesASessionOfAnotherProtocol shows the driver's.
func (s *daemonSubject) SpeakOtherProtocol(t *testing.T) {
	t.Fatal("SpeakOtherProtocol asked of a subject with no zmx to create a session with")
}

func (s *daemonSubject) Lacks(b backendtest.Behaviour) string {
	switch b {
	case backendtest.Creating, backendtest.OtherProtocols:
		return "the daemon run has no zmx to create a session with"
	case backendtest.RunClients:
		return "the daemon run has no zmx to run a command with"
	case backendtest.TerminalAnswers:
		return "the daemon run has no program to ask its terminal anything"
	}
	return lacks(s.t, s.dir, b)
}

// RunConnected is never asked: the subject lacks RunClients.
func (s *daemonSubject) RunConnected(t *testing.T, session string) {
	t.Fatalf("RunConnected(%s) asked of a subject with no zmx", session)
}

// fixtureListing is how List reports a session answering Info with the
// fixture frame, its cwd replaced by a plain path or not: the fixture's own is
// on another host, so gives no Dir.
func fixtureListing(frame []byte, name string) backend.Session {
	record := frame[8:]
	cwd := string(record[272 : 272+binary.NativeEndian.Uint16(record[14:])])
	if !filepath.IsAbs(cwd) {
		cwd = ""
	}
	return backend.Session{
		Name:     name,
		Answered: true,
		PID:      int(int32(binary.NativeEndian.Uint32(record[8:]))),
		Created:  time.Unix(int64(binary.NativeEndian.Uint64(record[528:])), 0),
		Dir:      cwd,
		Command:  fixtureCommand,
	}
}

// lacks says why the filesystem holding dir cannot show a behaviour of names,
// found by making one name and looking for another; "" for any other.
func lacks(t *testing.T, dir string, b backendtest.Behaviour) string {
	t.Helper()
	switch b {
	case backendtest.FoldsCase:
		return folds(t, dir, "fold-probe", "FOLD-PROBE", "the filesystem does not fold case")
	case backendtest.FoldsNormalisation:
		return folds(t, dir, "fold-probe-é", "fold-probe-é", "the filesystem does not fold Unicode normalisation")
	case backendtest.NonUTF8Names:
		path := filepath.Join(dir, "probe-\xff")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			return "the filesystem refuses a name that is not UTF-8"
		}
		_ = os.Remove(path)
	}
	return ""
}

func folds(t *testing.T, dir, made, other, why string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, made), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(filepath.Join(dir, made)) }()
	if _, err := os.Stat(filepath.Join(dir, other)); err != nil {
		return why
	}
	return ""
}

func TestContract(t *testing.T) {
	for _, zmxes := range []struct {
		name       string
		broadcasts bool
	}{
		{"zmx from 1.0.2, which sends output to the clients that ask", false},
		{"zmx to 1.0.1, which knows no Tail and sends output to every client", true},
	} {
		t.Run(zmxes.name, func(t *testing.T) {
			backendtest.Contract(t, func(t *testing.T) backendtest.Subject {
				return &daemonSubject{
					t: t, dir: socketDir(t), info: infoFrame(t), broadcasts: zmxes.broadcasts,
					leaders: map[string][]byte{}, cwds: map[string]string{}, pids: map[string]int32{}, attached: map[string]zmx.Process{}, now: time.Now(),
				}
			})
		})
	}
}
