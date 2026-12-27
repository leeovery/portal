package backendtest_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
)

// fakeSubject puts the Fake's sessions in each state the contract covers. The
// Fake has no daemon to stay silent, refuse, hang up or die: one that died is
// Crash, one that refuses TurnAway, and each other StopAnswering.
type fakeSubject struct{ f *backendtest.Fake }

func (s fakeSubject) Backend() backend.Backend { return s.f }

func (s fakeSubject) Hold(_ *testing.T, name string, state backendtest.State) backend.Session {
	held := backend.Session{
		Name:    name,
		Dir:     "/srv/" + name,
		PID:     4321,
		Created: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC),
		Command: "sleep 1000",
	}
	s.f.Add(held)
	held.Answered = true
	switch state {
	case backendtest.Answering:
		s.f.SetHistory(name, []byte("screen"))
	case backendtest.Historyless:
	case backendtest.Crashed:
		s.f.Crash(name)
		return backend.Session{}
	case backendtest.Refusing:
		s.f.TurnAway(name)
		return backend.Session{Name: name}
	default:
		s.f.StopAnswering(name)
		return backend.Session{Name: name}
	}
	return held
}

// HoldWorkingIn has the Fake report dir for the session's work, and a program
// in its foreground: it runs no process to work there.
func (s fakeSubject) HoldWorkingIn(t *testing.T, name, dir string) backend.Session {
	held := s.Hold(t, name, backendtest.Answering)
	s.f.SetWorkDir(name, dir)
	s.f.SetForeground(name, backend.Process{PID: 5001, Started: held.Created})
	s.f.SetHasTerminal(name, foreground.State{Program: "sleep", PID: 5001, Started: held.Created})
	s.f.SetJobs(name, foreground.Jobs{There: []foreground.Job{{Name: "sleep", PID: 5001, Started: held.Created}}})
	return held
}

// HoldRunningTogether has the Fake report two programs in the foreground.
func (s fakeSubject) HoldRunningTogether(t *testing.T, name string) {
	held := s.Hold(t, name, backendtest.Answering)
	s.f.SetForeground(name, backend.Process{PID: 5002, Started: held.Created}, backend.Process{PID: 5003, Started: held.Created})
	s.f.SetJobs(name, foreground.Jobs{There: []foreground.Job{
		{Name: "sleep", PID: 5002, Started: held.Created}, {Name: "sleep", PID: 5003, Started: held.Created},
	}})
}

func (s fakeSubject) HoldShell(t *testing.T, name string, shape backendtest.ShellShape) {
	held := s.Hold(t, name, backendtest.Answering)
	job, row := foreground.Job{Name: "sleep", PID: 5004, Started: held.Created}, foreground.AtPrompt()
	switch shape {
	case backendtest.StartupHelper:
		s.f.SetHasTerminal(name, row)
		return
	case backendtest.SuspendedJob:
		job.Suspended = true
	case backendtest.RunningScript:
		job.Name = backendtest.ScriptName
		row = foreground.Running(job.Name, job.PID, job.Started)
	}
	s.f.SetHasTerminal(name, row)
	s.f.SetJobs(name, foreground.Jobs{There: []foreground.Job{job}})
}

// HoldRecordingNone replaces the session held with one of no Dir.
func (s fakeSubject) HoldRecordingNone(t *testing.T, name, dir string) {
	held := s.HoldWorkingIn(t, name, dir)
	held.Dir = ""
	s.f.Add(held)
}

// RunIn has the Fake read dir for a pid of its own: it runs no process.
func (s fakeSubject) RunIn(_ *testing.T, dir string) int {
	const pid = 5000
	s.f.SetProgramDir(pid, dir)
	return pid
}

func (s fakeSubject) SetCurrent(name string) { s.f.SetCurrent(name) }

func (s fakeSubject) SetNow(now time.Time) { s.f.Now = func() time.Time { return now } }

func (s fakeSubject) HoldPrinting(t *testing.T, name string) func(string) {
	s.Hold(t, name, backendtest.Answering)
	return func(printed string) { s.f.Print(name, printed) }
}

// Ask is never asked: the Fake runs no program.
func (s fakeSubject) Ask(t *testing.T, session string) string {
	t.Fatalf("Ask(%s) asked of a Fake, which runs no program", session)
	return ""
}

// Lead has the Fake report the variable for the session's leader: it runs no
// client to mark.
func (s fakeSubject) Lead(_ *testing.T, session, variable, value string) {
	s.f.SetLeaderEnv(session, backend.ClientEnv{{Name: variable, Value: value}})
}

func (s fakeSubject) SpeakOtherProtocol(*testing.T) { s.f.SpeakOtherProtocol() }

// RunConnected is never asked: the Fake runs no zmx.
func (s fakeSubject) RunConnected(t *testing.T, session string) {
	t.Fatalf("RunConnected(%s) asked of a Fake, which runs no zmx", session)
}

// Program names the program of the command Create made the session holding
// pid with: the Fake runs no process, so a session's pid stands for its
// command's.
func (s fakeSubject) Program(_ *testing.T, pid int) string {
	for _, c := range s.f.CallsTo(backendtest.OpCreate) {
		if held, ok := s.f.Held(c.Name); ok && held.PID == pid && len(c.Command) > 0 {
			return filepath.Base(c.Command[0])
		}
	}
	return ""
}

func (s fakeSubject) Lacks(b backendtest.Behaviour) string {
	switch b {
	case backendtest.FoldsNormalisation:
		return "the Fake folds case only: folding Unicode normalisation would need golang.org/x/text"
	case backendtest.NameLengthLimit:
		return "the Fake has no directory to measure a name against"
	case backendtest.AttachEnvironment:
		return "the Fake's attach command runs no zmx, so carries no environment"
	case backendtest.RunClients:
		return "the Fake runs no zmx, so no zmx run"
	case backendtest.TerminalAnswers:
		return "the Fake runs no program to ask its terminal anything"
	}
	return ""
}

func TestFakeContract(t *testing.T) {
	backendtest.Contract(t, func(*testing.T) backendtest.Subject { return fakeSubject{backendtest.New()} })
}
