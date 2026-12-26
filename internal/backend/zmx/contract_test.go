package zmx_test

import (
	"encoding/binary"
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

	mu       sync.Mutex
	leaders  map[string][]byte
	cwds     map[string]string
	refusing []zmx.Process
	working  []zmx.Process
}

// Backend reads a process table in which a daemon holds the socket of each
// session held refusing so far, and none holds a crashed one's, and in which
// each session held working runs a process of its own.
func (s *daemonSubject) Backend() backend.Backend {
	b := newBackend(s.t, s.dir, "PATH=/usr/bin:/bin", "ZMX_DIR="+s.dir, "ZMX_SESSION="+s.current)
	zmx.FakeProcessesFrom(b, func() ([]zmx.Process, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Concat(s.refusing, s.working), nil
	})
	zmx.FakeNow(b, s.now)
	return b
}

func (s *daemonSubject) Hold(t *testing.T, name string, state backendtest.State) backend.Session {
	switch state {
	case backendtest.Answering:
		serve(t, s.dir, name, fakeSession{
			info:     func() []byte { return s.infoOf(name) },
			screen:   []byte("screen"),
			leader:   func() []byte { return s.leader(name) },
			detached: func() { s.unlead(name) },
			output:   func(p []byte) { s.output(name, p) },
		}.answer)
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
	s.working = append(s.working, zmx.Process{Process: proctable.Process{PID: held.PID, PPID: 1, Command: "sleep"}, Cwd: dir})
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
// an OSC 7 in its output.
func (s *daemonSubject) infoOf(session string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cwd, ok := s.cwds[session]; ok {
		return withCwd(s.info, cwd)
	}
	return s.info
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
// tracks the variable alongside one its environment lacks.
func (s *daemonSubject) Lead(_ *testing.T, session, variable, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leaders[session] = []byte("-DISPLAY\n" + variable + "=" + value + "\n")
}

// unlead has the session's daemon answer EnvGet as zmx does once its
// clients are detached: with no environment.
func (s *daemonSubject) unlead(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.leaders, session)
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
		Clients:  int(binary.NativeEndian.Uint64(record[0:])),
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
	backendtest.Contract(t, func(t *testing.T) backendtest.Subject {
		return &daemonSubject{t: t, dir: socketDir(t), info: infoFrame(t), leaders: map[string][]byte{}, cwds: map[string]string{}, now: time.Now()}
	})
}
