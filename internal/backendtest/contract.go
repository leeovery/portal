package backendtest

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/runnertoken"
)

// ShellShape is what the shell of a session HoldShell holds has.
type ShellShape int

const (
	// SuspendedJob is a sleep suspended at its prompt.
	SuspendedJob ShellShape = iota
	// StartupHelper is a sleep its startup files left in the background, which it runs
	// beside its prompt, in its own process group.
	StartupHelper
	// RunningScript is a script of the name ScriptName, running a sleep.
	RunningScript
)

// ScriptName is the file of the script a RunningScript runs.
const ScriptName = "deploy.sh"

// Subject is one backend under Contract, with the means to put sessions in
// each state the contract covers. Contract makes a fresh one for every case.
type Subject interface {
	// Backend is the backend under test, as the latest SetCurrent and SetNow
	// left it.
	Backend() backend.Backend
	// Hold holds a session in state under name, which may be any name a
	// session can have, whatever Create would make of it, and returns the
	// session as List should report it. A zero PID there stands for any
	// positive one, and a zero Created for any time up to now: the backend
	// chooses those.
	Hold(t *testing.T, name string, state State) backend.Session
	// HoldWorkingIn holds an answering session under name, as Hold does,
	// whose work runs in dir, an existing directory with its symlinks
	// resolved, while the session records another, and returns, once the work
	// runs there, the session as List should report it. The work is a sleep.
	HoldWorkingIn(t *testing.T, name, dir string) backend.Session
	// HoldRecordingNone holds a session as HoldWorkingIn does, but recording
	// no directory.
	HoldRecordingNone(t *testing.T, name, dir string)
	// HoldRunningTogether holds an answering session under name, as Hold does,
	// whose shell runs two programs as one job, and returns once both have the
	// terminal.
	HoldRunningTogether(t *testing.T, name string)
	// HoldShell holds an answering session under name, as Hold does, a shell in which
	// has shape, and returns once it does.
	HoldShell(t *testing.T, name string, shape ShellShape)
	// RunIn runs a process outside any session in dir, an existing directory
	// with its symlinks resolved, and returns its pid once it runs there.
	RunIn(t *testing.T, dir string) int
	// SetCurrent makes the backend run inside the named session, "" outside
	// any.
	SetCurrent(name string)
	// SetNow makes the backend take now for the time as it tells how long ago
	// a session was made.
	SetNow(now time.Time)
	// HoldPrinting holds an answering session under name, as Hold does, and
	// returns what has its program print what it is given, and nothing else.
	HoldPrinting(t *testing.T, name string) func(printed string)
	// Ask has the program of a session HoldPrinting holds ask its terminal for
	// its device attributes, and returns the answer it reads, "" for none.
	// Contract asks it only of a subject that can show TerminalAnswers.
	Ask(t *testing.T, session string) string
	// Lead makes a client attached by an attach command that Track marked
	// with variable=value lead the held session, answering, and returns once
	// it does.
	Lead(t *testing.T, session, variable, value string)
	// RunConnected starts a zmx run on the held session that stays
	// connected, so zmx makes it the leader of a session no client leads,
	// and returns once zmx has taken its command. Contract asks it only of a
	// subject that can show RunClients.
	RunConnected(t *testing.T, session string)
	// Program names the program the process pid runs, read without the
	// backend, "" for no such process. Contract asks it only of a subject
	// that can show Creating, for the pid of a session Create made.
	Program(t *testing.T, pid int) string
	// SpeakOtherProtocol makes every later Create bring its session up
	// speaking a protocol the backend doesn't. Contract asks it only of a
	// subject that can show OtherProtocols.
	SpeakOtherProtocol(t *testing.T)
	// Lacks says why the backend cannot show a behaviour, "" when it can, so
	// Contract skips that case by name instead of leaving it out.
	Lacks(b Behaviour) string
}

// State is how a held session meets the calls made on it.
type State int

const (
	// Answering answers every call.
	Answering State = iota
	// Silent takes every call and never answers, as a stopped or wedged
	// daemon does.
	Silent
	// Refusing turns every call away, as a daemon with a full listen backlog
	// does.
	Refusing
	// Crashed is no session, only what its daemon left behind as it died: on
	// macOS a socket that refuses, as Refusing's does.
	Crashed
	// HangingUp takes every call and hangs up on it without a well-formed
	// answer.
	HangingUp
	// Historyless answers every call but History, which it answers with no
	// screen.
	Historyless
)

// Behaviour is one that a backend may be unable to show.
type Behaviour int

const (
	// FoldsCase is holding a name under another case of it.
	FoldsCase Behaviour = iota
	// FoldsNormalisation is holding a name under another Unicode
	// normalisation of it.
	FoldsNormalisation
	// NonUTF8Names is holding a session under a name that is not UTF-8.
	NonUTF8Names
	// NameLengthLimit is refusing a name too long for the backend to hold.
	NameLengthLimit
	// Creating is making a session with Create.
	Creating
	// AttachEnvironment is an attach command that carries the environment it
	// runs in.
	AttachEnvironment
	// HangingUpSessions is holding a session in the HangingUp state.
	HangingUpSessions
	// HistorylessSessions is holding a session in the Historyless state.
	HistorylessSessions
	// RunClients is a zmx run connected to a session.
	RunClients
	// OtherProtocols is a Create that brings its session up speaking a
	// protocol the backend doesn't.
	OtherProtocols
	// TerminalAnswers is answering what a program asks its terminal, while none
	// is attached.
	TerminalAnswers
)

// perSession is each call but Exists that acts on one held session, Kill last
// since it ends the session.
var perSession = []struct {
	name string
	call func(context.Context, backend.Backend, string) error
}{
	{"Session", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.Session(ctx, name)
		return err
	}},
	{"AttachCommand", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.AttachCommand(ctx, name)
		return err
	}},
	{"UnseenAttach", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.UnseenAttach(ctx, name)
		return err
	}},
	{"History", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.History(ctx, name, 0)
		return err
	}},
	{"LeaderEnv", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.LeaderEnv(ctx, name)
		return err
	}},
	{"WorkDir", func(ctx context.Context, b backend.Backend, name string) error {
		_, err := b.WorkDir(ctx, name)
		return err
	}},
	{"ReportDir", func(ctx context.Context, b backend.Backend, name string) error {
		return b.ReportDir(ctx, name, "/")
	}},
	{"Detach", func(ctx context.Context, b backend.Backend, name string) error { return b.Detach(ctx, name) }},
	{"Kill", func(ctx context.Context, b backend.Backend, name string) error { return b.Kill(ctx, name) }},
}

// Contract checks the behaviours every backend.Backend shares, the driver's
// and the Fake's alike, against fresh subjects from newSubject.
func Contract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("a session that answers", func(t *testing.T) { answeringContract(t, newSubject) })
	t.Run("a session that does not answer", func(t *testing.T) { notAnsweringContract(t, newSubject) })
	t.Run("a session with no screen to give", func(t *testing.T) { historylessContract(t, newSubject) })
	t.Run("a session that is gone", func(t *testing.T) { goneContract(t, newSubject) })
	t.Run("a name held only under another spelling", func(t *testing.T) { spellingContract(t, newSubject) })
	t.Run("the name rules", func(t *testing.T) { nameContract(t, newSubject) })
	t.Run("a session made by Create", func(t *testing.T) { creatingContract(t, newSubject) })
	t.Run("a caller context that has ended", func(t *testing.T) { endedContract(t, newSubject) })
	t.Run("an attach from inside a session", func(t *testing.T) { switchContract(t, newSubject) })
	t.Run("the client leading a session", func(t *testing.T) { leaderContract(t, newSubject) })
	t.Run("a session's directory", func(t *testing.T) { dirContract(t, newSubject) })
	t.Run("the terminals attached to a session", func(t *testing.T) { attachedContract(t, newSubject) })
	t.Run("a listener", func(t *testing.T) { listenContract(t, newSubject) })
}

func answeringContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("it is listed with its details and reached by every call", func(t *testing.T) {
		s := newSubject(t)
		want := s.Hold(t, "work", Answering)
		b, ctx := s.Backend(), t.Context()

		assertListing(t, listed(t, b, "work"), want)
		assertSession(t, ctx, b, "work")
		if exists, err := b.Exists(ctx, "work"); err != nil || !exists {
			t.Errorf("Exists = %v, %v; want true", exists, err)
		}
		if cmd, err := b.AttachCommand(ctx, "work"); err != nil || len(cmd.Argv) == 0 || cmd.Switches {
			t.Errorf("AttachCommand outside any session = %+v, %v; want an attach", cmd, err)
		}
		for _, rows := range []int{0, 10} {
			if vt, err := b.History(ctx, "work", rows); err != nil || len(vt) == 0 {
				t.Errorf("History(%d rows) = %q, %v; want the screen", rows, vt, err)
			}
		}
		if err := b.Detach(ctx, "work"); err != nil {
			t.Errorf("Detach = %v", err)
		}
	})

	t.Run("it is refused to Create, which names it", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)

		_, err := s.Backend().Create(t.Context(), "work", t.TempDir(), nil)
		assertExists(t, err, "work")
	})

	t.Run("it ends on Kill, freeing its name", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		b, ctx := s.Backend(), t.Context()

		if err := b.Kill(ctx, "work"); err != nil {
			t.Fatalf("Kill = %v", err)
		}
		if exists, err := b.Exists(ctx, "work"); err != nil || exists {
			t.Errorf("Exists after Kill = %v, %v; want false", exists, err)
		}
		if err := b.Kill(ctx, "work"); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("a second Kill = %v, want ErrNoSuchSession", err)
		}
		if got := names(t, b); len(got) != 0 {
			t.Errorf("List after Kill = %v, want none", got)
		}
	})
}

func notAnsweringContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	for _, state := range []struct {
		name  string
		state State
	}{
		{"silent", Silent},
		{"refusing", Refusing},
		{"hanging up", HangingUp},
	} {
		t.Run(state.name+": it is listed by name only, fails every call with ErrTimeout, and keeps its name from Create", func(t *testing.T) {
			s := newSubject(t)
			if why := s.Lacks(HangingUpSessions); state.state == HangingUp && why != "" {
				t.Skip(why)
			}
			s.Hold(t, "wedged", state.state)
			b, ctx := s.Backend(), t.Context()

			if got := listed(t, b, "wedged"); got != (backend.Session{Name: "wedged"}) {
				t.Errorf("wedged listed as %+v, want only its name", got)
			}
			if _, err := b.Exists(ctx, "wedged"); !errors.Is(err, backend.ErrTimeout) {
				t.Errorf("Exists = %v, want ErrTimeout", err)
			}
			for _, op := range perSession {
				// Detach cannot tell a hangup on DetachAll from one that
				// ignored it.
				if op.name == "Detach" && state.state == HangingUp {
					continue
				}
				if err := op.call(ctx, b, "wedged"); !errors.Is(err, backend.ErrTimeout) || errors.Is(err, backend.ErrNoSuchSession) {
					t.Errorf("%s = %v, want ErrTimeout and not ErrNoSuchSession", op.name, err)
				}
			}
			if err, unsent := b.Kill(ctx, "wedged"), state.state == Refusing; errors.Is(err, backend.ErrKillUnsent) != unsent {
				t.Errorf("Kill = %v, want ErrKillUnsent = %v: only a session that turns the call away can't be ended by it later", err, unsent)
			}
			_, err := b.Create(ctx, "wedged", t.TempDir(), nil)
			assertExists(t, err, "wedged")
			if got := listed(t, b, "wedged"); got.Answered {
				t.Errorf("wedged after the calls = %+v, want it still held, not answering", got)
			}
		})
	}
}

func historylessContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("it answers every call but History, which is ErrHistoryUnavailable, never empty", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(HistorylessSessions); why != "" {
			t.Skip(why)
		}
		want := s.Hold(t, "blank", Historyless)
		b, ctx := s.Backend(), t.Context()

		assertListing(t, listed(t, b, "blank"), want)
		assertSession(t, ctx, b, "blank")
		if exists, err := b.Exists(ctx, "blank"); err != nil || !exists {
			t.Errorf("Exists = %v, %v; want true", exists, err)
		}
		for _, rows := range []int{0, 10} {
			if vt, err := b.History(ctx, "blank", rows); !errors.Is(err, backend.ErrHistoryUnavailable) {
				t.Errorf("History(%d rows) = %q, %v; want ErrHistoryUnavailable", rows, vt, err)
			}
		}
	})
}

func goneContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("it is not listed, does not exist, and every call on it is ErrNoSuchSession", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "other", Answering)
		b, ctx := s.Backend(), t.Context()

		if got := names(t, b); !slices.Equal(got, []string{"other"}) {
			t.Errorf("List = %v, want only other", got)
		}
		assertGone(t, ctx, b, "gone")
	})

	t.Run("one listing tells every session whose daemon died from those not answering", func(t *testing.T) {
		s := newSubject(t)
		for _, held := range []struct {
			name  string
			state State
		}{
			{"a-crashed", Crashed}, {"b-refusing", Refusing}, {"c-crashed", Crashed},
			{"d-silent", Silent}, {"e-refusing", Refusing}, {"f-working", Answering}, {"g-crashed", Crashed},
		} {
			s.Hold(t, held.name, held.state)
		}
		b, ctx := s.Backend(), t.Context()

		if got, want := names(t, b), []string{"b-refusing", "d-silent", "e-refusing", "f-working"}; !slices.Equal(got, want) {
			t.Errorf("List = %v, want %v", got, want)
		}
		for _, name := range []string{"a-crashed", "c-crashed", "g-crashed"} {
			assertGone(t, ctx, b, name)
		}
	})
}

func spellingContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	for _, spelling := range spellings {
		t.Run(spelling.name+": no call reaches it under the other spelling, and Create is refused naming it", func(t *testing.T) {
			s := newSubject(t)
			if why := s.Lacks(spelling.behaviour); why != "" {
				t.Skip(why)
			}
			s.Hold(t, spelling.held, Answering)
			b, ctx := s.Backend(), t.Context()

			assertGone(t, ctx, b, spelling.asked)
			assertHeldAs(t, ctx, b, spelling.asked, spelling.held)
			_, err := b.Create(ctx, spelling.asked, t.TempDir(), nil)
			assertExists(t, err, spelling.held)
			if exists, err := b.Exists(ctx, spelling.held); err != nil || !exists {
				t.Errorf("Exists(%q) after the calls = %v, %v; want it still answering", spelling.held, exists, err)
			}
		})
	}
}

// spellings are the ways a filesystem can hold one name under another.
var spellings = []struct {
	name        string
	behaviour   Behaviour
	held, asked string
}{
	{"case", FoldsCase, "work", "WORK"},
	{"normalisation", FoldsNormalisation, "café", "café"},
}

func nameContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("lookup: every call refuses a name no session can have", func(t *testing.T) {
		assertInvalid(t, t.Context(), newSubject(t).Backend(), "", ".", "..", "a/b", "a\x00b")
	})

	t.Run("length: every call refuses a name too long to hold", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(NameLengthLimit); why != "" {
			t.Skip(why)
		}
		b := s.Backend()
		long := strings.Repeat("n", 300)

		assertInvalid(t, t.Context(), b, long)
		if err := b.ValidateName(long); !errors.Is(err, backend.ErrInvalidName) || !errors.Is(err, backend.ErrNameTooLong) {
			t.Errorf("ValidateName of %d bytes = %v, want ErrInvalidName, as ErrNameTooLong", len(long), err)
		}
	})

	t.Run("attach: a session named as zmx attach's own flag is reached by every call but the two that attach it", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "--labels", Answering)
		b, ctx := s.Backend(), t.Context()

		if exists, err := b.Exists(ctx, "--labels"); err != nil || !exists {
			t.Errorf("Exists = %v, %v; want true", exists, err)
		}
		for _, op := range perSession {
			err := op.call(ctx, b, "--labels")
			if refused := errors.Is(err, backend.ErrInvalidName); refused != (op.name == "AttachCommand" || op.name == "UnseenAttach") || (!refused && err != nil) {
				t.Errorf("%s = %v; want ErrInvalidName from AttachCommand and UnseenAttach alone", op.name, err)
			}
		}
	})

	t.Run("creation: a session made elsewhere under a name Create refuses is reached by every call", func(t *testing.T) {
		for _, name := range []string{"-x", "--vt", "x*", "a\nb"} {
			s := newSubject(t)
			s.Hold(t, name, Answering)

			assertReached(t, t.Context(), s.Backend(), name)
		}
	})

	t.Run("lookup: a session under a name that is not UTF-8 is reached by every call", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(NonUTF8Names); why != "" {
			t.Skip(why)
		}
		s.Hold(t, "bad\xffname", Answering)

		assertReached(t, t.Context(), s.Backend(), "bad\xffname")
	})

	t.Run("creation: Create and ValidateName refuse what zmx misreads or cannot list", func(t *testing.T) {
		b := newSubject(t).Backend()
		for _, name := range []string{"logs", "-x", "x*", "a\nb", "bad\xffname"} {
			if err := b.ValidateName(name); !errors.Is(err, backend.ErrInvalidName) || errors.Is(err, backend.ErrNameTooLong) {
				t.Errorf("ValidateName(%q) = %v, want ErrInvalidName, not as too long", name, err)
			}
			if _, err := b.Create(t.Context(), name, t.TempDir(), nil); !errors.Is(err, backend.ErrInvalidName) {
				t.Errorf("Create(%q) = %v, want ErrInvalidName", name, err)
			}
		}
		for _, name := range []string{"work", "_portal-saver", "a.b", "x*y"} {
			if err := b.ValidateName(name); err != nil {
				t.Errorf("ValidateName(%q) = %v, want nil", name, err)
			}
		}
	})
}

func creatingContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("it refuses a session that comes up speaking another protocol, ending it and holding nothing", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(OtherProtocols); why != "" {
			t.Skip(why)
		}
		s.SpeakOtherProtocol(t)
		b, ctx := s.Backend(), t.Context()

		made, err := b.Create(ctx, "made", t.TempDir(), []string{"sleep", "1000"})

		if !errors.Is(err, backend.ErrUnsupportedProtocol) || made != (backend.Session{}) {
			t.Fatalf("Create = %+v, %v; want no session and ErrUnsupportedProtocol", made, err)
		}
		if exists, err := b.Exists(ctx, "made"); err != nil || exists {
			t.Errorf("Exists after the refusal = %v, %v; want false: the session it made was ended", exists, err)
		}
		if got := names(t, b); len(got) != 0 {
			t.Errorf("List after the refusal = %v, want none", got)
		}
	})

	t.Run("it makes a session that answers, running the command in the directory", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b, ctx, dir := s.Backend(), t.Context(), t.TempDir()

		made, err := b.Create(ctx, "made", dir, []string{"sleep", "1000"})
		if err != nil {
			t.Fatalf("Create = %v", err)
		}

		got := listed(t, b, "made")
		assertListing(t, got, backend.Session{Name: "made", Answered: true, Dir: realDir(t, dir), Command: "sleep 1000"})
		if made != got {
			t.Errorf("Create returned %+v, want the session as List reports it, %+v", made, got)
		}
		if exists, err := b.Exists(ctx, "made"); err != nil || !exists {
			t.Errorf("Exists = %v, %v; want true", exists, err)
		}
	})

	for name, through := range map[string]func(b backend.Backend) backend.Backend{
		"KeepingEnv, keeping nothing": func(b backend.Backend) backend.Backend { return b.KeepingEnv(func(string) bool { return false }) },
		"AwayFromTerminal":            backend.Backend.AwayFromTerminal,
	} {
		t.Run("made through "+name+", it is a session of the same backend", func(t *testing.T) {
			s := newSubject(t)
			if why := s.Lacks(Creating); why != "" {
				t.Skip(why)
			}
			b, ctx := s.Backend(), t.Context()
			other := through(b)

			made, err := other.Create(ctx, "made", t.TempDir(), []string{"/bin/sleep", "1000"})
			if err != nil {
				t.Fatalf("Create = %v", err)
			}

			if got := listed(t, b, "made"); !got.Answered || got != made {
				t.Errorf("the backend it came from lists %+v, want the session made, %+v", got, made)
			}
			if _, err := other.Create(ctx, "made", t.TempDir(), nil); !errors.Is(err, backend.ErrSessionExists) {
				t.Errorf("a second Create = %v, want ErrSessionExists", err)
			}
		})
	}

	t.Run("it reports the command it made a session running, each argument the shell would split quoted", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b, ctx := s.Backend(), t.Context()
		command := []string{"/bin/sh", "-c", "exec sleep 1000"}

		made, err := b.Create(ctx, "made", t.TempDir(), command)
		if err != nil {
			t.Fatalf("Create = %v", err)
		}

		const want = "/bin/sh -c 'exec sleep 1000'"
		if !b.CommandBegins(want, command) {
			t.Errorf("CommandBegins(%q, %q) = false, want the command it made judged its own", want, command)
		}
		looked, err := b.Session(ctx, "made")
		if err != nil {
			t.Fatalf("Session = %v", err)
		}
		if got := listed(t, b, "made").Command; made.Command != want || got != want || looked.Command != want {
			t.Errorf("Create reported %q, List %q and Session %q, want each %q", made.Command, got, looked.Command, want)
		}
	})

	// The command runs past zmx's 256 bytes, so its report is cut after
	// "-x", within the arguments sh takes as its own and ignores.
	t.Run("it judges a cut report begun by each start it shows, and by no other", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b := s.Backend()
		script := []string{"/bin/sh", "-c", "exec sleep 1000"}
		command := slices.Concat(script, []string{"-x", strings.Repeat("p", 250)})
		if _, err := b.Create(t.Context(), "made", t.TempDir(), command); err != nil {
			t.Fatalf("Create = %v", err)
		}
		shown := listed(t, b, "made").Command

		for _, tc := range []struct {
			name   string
			start  []string
			begins bool
		}{
			{"the whole command", command, true},
			{"its program alone", script[:1], true},
			{"its script, the next argument shown after it", script, true},
			{"its script and the last argument shown, the cut after them", command[:4], true},
			{"the command and an argument more, cut where the command is", slices.Concat(command, []string{"q"}), true},
			{"a script it doesn't run, its own a prefix of it", []string{"/bin/sh", "-c", "exec sleep 100"}, false},
			{"a start ending in part of an argument shown", slices.Concat(script, []string{"-"}), false},
			{"a start whose argument after the last shown isn't the one cut", slices.Concat(command[:4], []string{"q"}), false},
			{"another program", []string{"/bin/bash"}, false},
		} {
			if got := b.CommandBegins(shown, tc.start); got != tc.begins {
				t.Errorf("CommandBegins(%q, %s) = %v, want %v", shown, tc.name, got, tc.begins)
			}
		}
	})

	t.Run("its PID is its command's own, kept as the command is exec'd", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b := s.Backend()

		// By path: a session's PATH can find sleep as a link to another
		// program, such as GNU coreutils' gsleep.
		made, err := b.Create(t.Context(), "made", t.TempDir(), []string{"/bin/sleep", "1000"})
		if err != nil {
			t.Fatalf("Create = %v", err)
		}

		pid := listed(t, b, "made").PID
		if pid <= 0 || made.PID != pid {
			t.Fatalf("Create reported PID %d and List %d, want one positive pid", made.PID, pid)
		}
		var program string
		if !harnesstest.PollUntil(t, commandStart, 10*time.Millisecond, func() bool {
			program = s.Program(t, pid)
			return program == "sleep"
		}) {
			t.Errorf("process %d runs %q, want the command's program, sleep", pid, program)
		}
		if again := listed(t, b, "made").PID; again != pid {
			t.Errorf("List's PID went from %d to %d as the command started, want it kept", pid, again)
		}
	})

	t.Run("its creation is recorded to the whole second", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b := s.Backend()

		before := time.Now()
		made, err := b.Create(t.Context(), "made", t.TempDir(), []string{"sleep", "1000"})
		after := time.Now()
		if err != nil {
			t.Fatalf("Create = %v", err)
		}

		for what, at := range map[string]time.Time{"Create": made.Created, "List": listed(t, b, "made").Created} {
			if at.IsZero() || !at.Equal(at.Truncate(time.Second)) || at.Before(before.Truncate(time.Second)) || at.After(after) {
				t.Errorf("%s reports the creation as %v, want a whole second from %v to %v", what, at, before, after)
			}
		}
	})
}

// commandStart bounds the wait for a session's command to be exec'd.
const commandStart = 5 * time.Second

func endedContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	ended := func(t *testing.T) (context.Context, error) {
		cause := errors.New("caller gave up")
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		return ctx, cause
	}

	t.Run("every call that must reach the session fails with the caller's cause, changing nothing", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		b := s.Backend()
		ctx, cause := ended(t)

		if _, err := b.List(ctx); !errors.Is(err, cause) {
			t.Errorf("List = %v, want the cause", err)
		}
		if _, err := b.Create(ctx, "new", t.TempDir(), nil); !errors.Is(err, cause) {
			t.Errorf("Create = %v, want the cause", err)
		}
		if _, err := b.Exists(ctx, "work"); !errors.Is(err, cause) {
			t.Errorf("Exists = %v, want the cause", err)
		}
		for _, op := range perSession {
			if err := op.call(ctx, b, "work"); !errors.Is(err, cause) {
				t.Errorf("%s = %v, want the cause", op.name, err)
			}
		}
		if got := names(t, b); !slices.Equal(got, []string{"work"}) {
			t.Errorf("List after the calls = %v, want work alone, still held", got)
		}
	})

	t.Run("checks that need no session come first, so their answers stand", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		b := s.Backend()
		ctx, _ := ended(t)

		assertGone(t, ctx, b, "gone")
		assertInvalid(t, ctx, b, "a/b")
		if _, err := b.AttachCommand(ctx, "--labels"); !errors.Is(err, backend.ErrInvalidName) {
			t.Errorf("AttachCommand(--labels) = %v, want ErrInvalidName", err)
		}
		if _, err := b.Create(ctx, "-x", t.TempDir(), nil); !errors.Is(err, backend.ErrInvalidName) {
			t.Errorf("Create(-x) = %v, want ErrInvalidName", err)
		}
		if why := s.Lacks(FoldsCase); why == "" {
			assertGone(t, ctx, b, "WORK")
		}
	})

	t.Run("List with no session to ask lists none", func(t *testing.T) {
		ctx, _ := ended(t)

		if got, err := newSubject(t).Backend().List(ctx); err != nil || got == nil || len(got) != 0 {
			t.Errorf("List = %#v, %v; want an empty, non-nil list", got, err)
		}
	})
}

func switchContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	for _, tt := range []struct {
		current  string
		switches bool
	}{
		{"home", true},
		{"work", true},
		{"gone", false},
		{"a/b", false},
		{"", false},
	} {
		t.Run("inside "+quoted(tt.current), func(t *testing.T) {
			s := newSubject(t)
			s.Hold(t, "work", Answering)
			s.Hold(t, "home", Answering)
			s.SetCurrent(tt.current)

			cmd, err := s.Backend().AttachCommand(t.Context(), "work")
			if err != nil || cmd.Switches != tt.switches {
				t.Fatalf("AttachCommand(work) = %+v, %v; want Switches %v", cmd, err, tt.switches)
			}

			t.Run("unseen, it attaches all the same, and refuses to in the session it runs in", func(t *testing.T) {
				cmd, err := s.Backend().UnseenAttach(t.Context(), "work")
				if tt.current == "work" {
					if err == nil || errors.Is(err, backend.ErrNoSuchSession) || errors.Is(err, backend.ErrTimeout) {
						t.Errorf("UnseenAttach(work) = %+v, %v; want a refusal that is no fault of work's", cmd, err)
					}
					return
				}
				if err != nil || len(cmd.Argv) == 0 || cmd.Switches {
					t.Fatalf("UnseenAttach(work) = %+v, %v; want an attach that never switches", cmd, err)
				}
				if marked := values(cmd.Env, runnertoken.Var); !slices.Equal(marked, []string{runnertoken.Unseen}) {
					t.Errorf("Env %s = %q, want it to say that nobody sees the terminal", runnertoken.Var, marked)
				}
				if s.Lacks(AttachEnvironment) == "" && len(values(cmd.Env, "ZMX_SESSION")) != 0 {
					t.Errorf("Env ZMX_SESSION = %q, want none: with it zmx switches the caller's session", values(cmd.Env, "ZMX_SESSION"))
				}
			})

			t.Run("its environment pins the directory and keeps the caller's session only to switch it", func(t *testing.T) {
				if why := s.Lacks(AttachEnvironment); why != "" {
					t.Skip(why)
				}
				dirs, sessions := values(cmd.Env, "ZMX_DIR"), values(cmd.Env, "ZMX_SESSION")
				if len(dirs) != 1 || !filepath.IsAbs(dirs[0]) {
					t.Errorf("Env ZMX_DIR = %q, want one absolute directory", dirs)
				}
				var want []string
				if tt.switches {
					want = []string{tt.current}
				}
				if !slices.Equal(sessions, want) {
					t.Errorf("Env ZMX_SESSION = %q, want %q", sessions, want)
				}
			})
		})
	}

	for _, state := range []struct {
		name  string
		state State
	}{
		{"silent", Silent},
		{"refusing", Refusing},
		{"hanging up", HangingUp},
	} {
		t.Run("inside a session "+state.name+", it fails naming that session, as no fault of the target's", func(t *testing.T) {
			s := newSubject(t)
			if why := s.Lacks(HangingUpSessions); state.state == HangingUp && why != "" {
				t.Skip(why)
			}
			s.Hold(t, "work", Answering)
			s.Hold(t, "wedged", state.state)
			s.SetCurrent("wedged")

			if cmd, err := s.Backend().UnseenAttach(t.Context(), "work"); err != nil || cmd.Switches {
				t.Errorf("UnseenAttach(work) = %+v, %v; want an attach, which asks nothing of the session it runs in", cmd, err)
			}

			cmd, err := s.Backend().AttachCommand(t.Context(), "work")

			if err == nil || !strings.Contains(err.Error(), "wedged") {
				t.Fatalf("AttachCommand(work) = %+v, %v; want an error naming wedged, neither switched nor nested in", cmd, err)
			}
			for _, fault := range []error{backend.ErrTimeout, backend.ErrNoSuchSession} {
				if errors.Is(err, fault) {
					t.Errorf("AttachCommand(work) = %v, which reads as work's fault, %v", err, fault)
				}
			}
		})
	}
}

func leaderContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("a session no client leads answers no environment", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)

		if env, err := s.Backend().LeaderEnv(t.Context(), "work"); err != nil || len(env) != 0 {
			t.Errorf("LeaderEnv = %+v, %v; want none", env, err)
		}
	})

	t.Run("a detach leaves no client leading", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Lead(t, "work", "PORTAL_ATTACH", "tok123")

		if err := s.Backend().Detach(t.Context(), "work"); err != nil {
			t.Fatalf("Detach = %v", err)
		}

		if env, err := s.Backend().LeaderEnv(t.Context(), "work"); err != nil || len(env) != 0 {
			t.Errorf("LeaderEnv = %+v, %v; want none once every client is detached", env, err)
		}
	})

	// A take reads a leader's environment as a terminal holding the session,
	// so a run, which leads with none, must never answer one.
	t.Run("a zmx run still connected, which zmx makes the leader, answers no environment", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(RunClients); why != "" {
			t.Skip(why)
		}
		s.Hold(t, "work", Answering)
		s.RunConnected(t, "work")

		if env, err := s.Backend().LeaderEnv(t.Context(), "work"); err != nil || len(env) != 0 {
			t.Errorf("LeaderEnv = %+v, %v; want none", env, err)
		}
	})

	t.Run("it answers the variable Track marked the leading client with", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Lead(t, "work", "PORTAL_ATTACH", "tok123")

		env, err := s.Backend().LeaderEnv(t.Context(), "work")
		if value, ok := env.Lookup("PORTAL_ATTACH"); err != nil || !ok || value != "tok123" {
			t.Errorf("LeaderEnv = %+v, %v; want PORTAL_ATTACH tok123 among it", env, err)
		}
	})

	t.Run("Track sets the variable once, leaving the command it was given as it was", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		b := s.Backend()
		cmd, err := b.AttachCommand(t.Context(), "work")
		if err != nil {
			t.Fatalf("AttachCommand = %v", err)
		}
		given := slices.Clone(cmd.Env)

		tracked := b.Track(b.Track(cmd, "PORTAL_ATTACH", "first"), "PORTAL_ATTACH", "second")

		if got := values(tracked.Env, "PORTAL_ATTACH"); !slices.Equal(got, []string{"second"}) {
			t.Errorf("Env PORTAL_ATTACH = %q, want only the last value", got)
		}
		if !slices.Equal(tracked.Argv, cmd.Argv) || tracked.Switches != cmd.Switches || tracked.Dir != cmd.Dir {
			t.Errorf("Track = %+v, want %+v with only its environment changed", tracked, cmd)
		}
		if !slices.Equal(cmd.Env, given) {
			t.Errorf("the given command's Env became %q, want it left %q", cmd.Env, given)
		}
	})
}

func dirContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("WorkDir is where the session's work runs, not the directory it records", func(t *testing.T) {
		s := newSubject(t)
		dir := realDir(t, t.TempDir())
		want := s.HoldWorkingIn(t, "work", dir)
		got := agedTo(t, s, "work", longSince)
		b := s.Backend()

		if got.Dir == dir {
			t.Fatalf("the session records %q, the directory its work runs in, so the case shows nothing", dir)
		}
		assertListing(t, got, want)
		if got, err := b.WorkDir(t.Context(), "work"); err != nil || got != dir {
			t.Errorf("WorkDir = %q, %v; want %q", got, err, dir)
		}
	})

	t.Run("WorkDir keeps the spelling the session records for the directory its work runs in", func(t *testing.T) {
		s := newSubject(t)
		dir := realDir(t, t.TempDir())
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		s.HoldWorkingIn(t, "work", dir)
		agedTo(t, s, "work", longSince)
		b := s.Backend()
		if err := b.ReportDir(t.Context(), "work", link); err != nil {
			t.Fatalf("ReportDir(%q) = %v", link, err)
		}

		if got, err := b.WorkDir(t.Context(), "work"); err != nil || got != link {
			t.Errorf("WorkDir = %q, %v; want %q, the recorded spelling of %q", got, err, link, dir)
		}
	})

	t.Run("WorkDir of a session whose work runs where it was made is the directory it records, with no error when it records none", func(t *testing.T) {
		s := newSubject(t)
		want := s.Hold(t, "work", Answering)
		agedTo(t, s, "work", longSince)

		if got, err := s.Backend().WorkDir(t.Context(), "work"); err != nil || got != want.Dir {
			t.Errorf("WorkDir = %q, %v; want %q", got, err, want.Dir)
		}
	})

	t.Run("FindWork is WorkDir of each session listed that answers", func(t *testing.T) {
		s := newSubject(t)
		dir := realDir(t, t.TempDir())
		s.HoldWorkingIn(t, "moved", dir)
		s.Hold(t, "stayed", Answering)
		agedTo(t, s, "stayed", longSince)
		b, ctx := s.Backend(), t.Context()
		sessions, err := b.List(ctx)
		if err != nil {
			t.Fatalf("List = %v", err)
		}

		works := []backend.Work{{Session: backend.Session{Name: "silent"}}}
		for _, listed := range sessions {
			works = append(works, backend.Work{Session: listed})
		}

		got, err := b.FindWork(ctx, works)

		want := map[string]string{"moved": dir}
		if stayed, err := b.WorkDir(ctx, "stayed"); err != nil {
			t.Fatalf("WorkDir(stayed) = %v", err)
		} else if stayed != "" {
			want["stayed"] = stayed
		}
		if err != nil || !maps.Equal(got.Dirs, want) {
			t.Errorf("FindWork = %v, %v; want %v", got, err, want)
		}
	})

	t.Run("FindWork of a session whose program is known is that program's own, and none when it has gone", func(t *testing.T) {
		s := newSubject(t)
		foreground, own := realDir(t, t.TempDir()), realDir(t, t.TempDir())
		s.HoldWorkingIn(t, "work", foreground)
		session := agedTo(t, s, "work", longSince)
		pid := s.RunIn(t, own)

		got, err := s.Backend().FindWork(t.Context(), []backend.Work{{Session: session, Program: pid}})
		if want := map[string]string{"work": own}; err != nil || !maps.Equal(got.Dirs, want) {
			t.Errorf("FindWork = %v, %v; want %v, not the %q in the foreground", got, err, want, foreground)
		}

		const noProcess = 1 << 30
		if got, err := s.Backend().FindWork(t.Context(), []backend.Work{{Session: session, Program: noProcess}}); err != nil || len(got.Dirs) != 0 {
			t.Errorf("FindWork of a program gone = %v, %v; want none", got, err)
		}
	})

	for _, tt := range []struct {
		name string
		age  time.Duration
	}{
		{"made this moment", 0},
		{"made just under 5 seconds ago", 5*time.Second - time.Millisecond},
	} {
		t.Run("WorkDir and FindWork of a session "+tt.name+" are the directory it records, its program known or not", func(t *testing.T) {
			s := newSubject(t)
			at := holdMoved(t, s)
			session := agedTo(t, s, "work", tt.age)

			assertFoundIn(t, s.Backend(), session, 0, at.recorded)
			assertFoundIn(t, s.Backend(), session, at.pid, at.recorded)
		})
	}

	for _, tt := range []struct {
		name string
		age  time.Duration
	}{
		{"made 5 seconds ago", 5 * time.Second},
		{"made after now, the clock set back since", -time.Millisecond},
	} {
		t.Run("WorkDir and FindWork of a session "+tt.name+" are where its work runs", func(t *testing.T) {
			s := newSubject(t)
			at := holdMoved(t, s)
			session := agedTo(t, s, "work", tt.age)

			assertFoundIn(t, s.Backend(), session, 0, at.working)
			assertFoundIn(t, s.Backend(), session, at.pid, at.program)
		})
	}

	t.Run("WorkDir of a session just made that nothing has told a directory is the one it was made in", func(t *testing.T) {
		s := newSubject(t)
		want := s.HoldWorkingIn(t, "work", realDir(t, t.TempDir()))
		agedTo(t, s, "work", 0)

		if got, err := s.Backend().WorkDir(t.Context(), "work"); err != nil || got != want.Dir {
			t.Errorf("WorkDir = %q, %v; want %q", got, err, want.Dir)
		}
	})

	t.Run("a session just made that records no directory is looked up by WorkDir, and left out of FindWork", func(t *testing.T) {
		s := newSubject(t)
		dir := realDir(t, t.TempDir())
		s.HoldRecordingNone(t, "work", dir)
		session := agedTo(t, s, "work", 0)
		if session.Dir != "" {
			t.Fatalf("the session records %q, so the case shows nothing", session.Dir)
		}
		pid := s.RunIn(t, dir)
		b, ctx := s.Backend(), t.Context()

		if got, err := b.WorkDir(ctx, "work"); err != nil || got != dir {
			t.Errorf("WorkDir = %q, %v; want %q", got, err, dir)
		}
		for _, program := range []int{0, pid} {
			if got, err := b.FindWork(ctx, []backend.Work{{Session: session, Program: program}}); err != nil || len(got.Dirs) != 0 {
				t.Errorf("FindWork with program %d = %v, %v; want it left out", program, got, err)
			}
		}
	})

	t.Run("Foreground is each program a session's work runs in, together when nothing tells them apart", func(t *testing.T) {
		s := newSubject(t)
		s.HoldWorkingIn(t, "work", realDir(t, t.TempDir()))
		s.HoldRunningTogether(t, "together")
		b := s.Backend()

		got, err := b.Foreground([]backend.Session{listed(t, b, "work"), listed(t, b, "together"), {Name: "silent"}})
		if err != nil || len(got) != 2 || len(got["work"]) != 1 || len(got["together"]) != 2 {
			t.Fatalf("Foreground = %+v, %v; want one program of work, two of together and none of the one asked of in vain", got, err)
		}
		for _, p := range slices.Concat(got["work"], got["together"]) {
			if p.PID <= 0 || p.Started.IsZero() {
				t.Errorf("Foreground = %+v, want each program's pid and its start", got)
			}
		}
		if one, other := got["together"][0], got["together"][1]; one.PID == other.PID {
			t.Errorf("Foreground = %+v, want two programs", got["together"])
		}
	})

	t.Run("FindWork names the program with a session's terminal, but for a session just made", func(t *testing.T) {
		s := newSubject(t)
		s.HoldWorkingIn(t, "work", realDir(t, t.TempDir()))
		found := func(age time.Duration) map[string]foreground.State {
			t.Helper()
			session := agedTo(t, s, "work", age)
			got, err := s.Backend().FindWork(t.Context(), []backend.Work{{Session: session}, {Session: backend.Session{Name: "silent"}}})
			if err != nil {
				t.Fatalf("FindWork = %v", err)
			}
			return got.Foregrounds
		}

		if got := found(longSince); len(got) != 1 || got["work"].Program != "sleep" || got["work"].PID <= 0 || got["work"].Started.IsZero() {
			t.Errorf("FindWork found %+v with the terminal, want work's sleep, and its process", got)
		}
		if got := found(0); len(got) != 0 {
			t.Errorf("FindWork found %+v with the terminal of a session just made, want nothing", got)
		}
	})

	t.Run("Jobs names what a session runs now, a session just made among them", func(t *testing.T) {
		s := newSubject(t)
		s.HoldWorkingIn(t, "work", realDir(t, t.TempDir()))
		s.HoldRunningTogether(t, "together")
		for name, want := range map[string]int{"work": 1, "together": 2} {
			session := agedTo(t, s, name, 0)
			ends, err := s.Backend().Jobs(t.Context(), session)
			if err != nil || len(ends) != 1 || ends[0].Untold || len(ends[0].There) != want {
				t.Fatalf("Jobs(%s) = %+v, %v; want %d", name, ends, err, want)
			}
			for _, job := range ends[0].There {
				if job.Name != "sleep" || job.PID <= 0 || job.Started.IsZero() || job.Suspended {
					t.Errorf("Jobs(%s) = %+v, want each its sleep, and its process", name, ends)
				}
			}
		}
		if got, err := s.Backend().Jobs(t.Context(), backend.Session{Name: "silent"}); err != nil || len(got) != 1 || !got[0].Untold {
			t.Errorf("Jobs of a session of no process = %+v, %v; want it untold", got, err)
		}
		all, err := s.Backend().Jobs(t.Context(), agedTo(t, s, "together", 0), backend.Session{Name: "silent"}, agedTo(t, s, "work", 0))
		if err != nil || len(all) != 3 || len(all[0].There) != 2 || !all[1].Untold || len(all[2].There) != 1 {
			t.Errorf("Jobs of together, silent and work = %+v, %v; want each its own, in turn", all, err)
		}
	})

	t.Run("what the row names is what Jobs says ends with the session", func(t *testing.T) {
		s := newSubject(t)
		for name, tt := range map[string]struct {
			shape   ShellShape
			program string // What the row names, "" for a prompt.
			job     string
		}{
			"suspended": {SuspendedJob, "", "sleep"},
			"helper":    {StartupHelper, "", ""},
			"script":    {RunningScript, ScriptName, ScriptName},
		} {
			s.HoldShell(t, name, tt.shape)
			session := agedTo(t, s, name, longSince)
			found, err := s.Backend().FindWork(t.Context(), []backend.Work{{Session: session}})
			if row := found.Foregrounds[name]; err != nil || row.Program != tt.program || row.Prompt != (tt.program == "") {
				t.Errorf("%s: FindWork found %+v, %v with the terminal; want %q, or a prompt for none", name, row, err, tt.program)
			}
			var got foreground.Job
			var jobs foreground.Jobs
			ends, err := s.Backend().Jobs(t.Context(), session)
			if len(ends) == 1 {
				jobs = ends[0]
			}
			if len(jobs.There) == 1 {
				got = jobs.There[0]
			}
			if err != nil || jobs.Untold || len(jobs.There) > 1 || got.Name != tt.job || got.Suspended != (tt.shape == SuspendedJob) {
				t.Errorf("%s: Jobs = %+v, %v; want %q alone", name, jobs, err, tt.job)
			}
		}
	})

	t.Run("ReportDir has the session report the directory it was told, whatever bytes its path holds", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		b, ctx := s.Backend(), t.Context()

		for _, dir := range []string{"/srv/a dir·x/100%;#?", "/srv/plain"} {
			if err := b.ReportDir(ctx, "work", dir); err != nil {
				t.Fatalf("ReportDir(%q) = %v", dir, err)
			}
			looked, err := b.Session(ctx, "work")
			if got := listed(t, b, "work").Dir; got != dir || err != nil || looked.Dir != dir {
				t.Errorf("after ReportDir(%q), List reports %q and Session %q, %v; want %q", dir, got, looked.Dir, err, dir)
			}
		}
	})

	t.Run("ReportDir refuses a directory that is not absolute, telling the session nothing", func(t *testing.T) {
		s := newSubject(t)
		want := s.Hold(t, "work", Answering)
		b := s.Backend()

		for _, dir := range []string{"", "srv/app", "./app"} {
			if err := b.ReportDir(t.Context(), "work", dir); err == nil {
				t.Errorf("ReportDir(%q) = nil, want a refusal", dir)
			}
		}
		assertListing(t, listed(t, b, "work"), want)
	})
}

// realDir is dir with its symlinks resolved, as the kernel reports the
// directory a process works in.
func realDir(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// moved is where a session is in each sense: the directory it records, the
// one the foreground of its terminal works in, and that of its program, pid.
type moved struct {
	recorded, working, program string
	pid                        int
}

// holdMoved holds the session work, told a directory its work isn't in, and a
// program of its own in a third.
func holdMoved(t *testing.T, s Subject) moved {
	t.Helper()
	at := moved{recorded: realDir(t, t.TempDir()), working: realDir(t, t.TempDir()), program: realDir(t, t.TempDir())}
	s.HoldWorkingIn(t, "work", at.working)
	at.pid = s.RunIn(t, at.program)
	if err := s.Backend().ReportDir(t.Context(), "work", at.recorded); err != nil {
		t.Fatalf("ReportDir(%q) = %v", at.recorded, err)
	}
	return at
}

// assertFoundIn holds FindWork of session, its program known as program, to
// want, and WorkDir too when none is known.
func assertFoundIn(t *testing.T, b backend.Backend, session backend.Session, program int, want string) {
	t.Helper()
	if program == 0 {
		if got, err := b.WorkDir(t.Context(), session.Name); err != nil || got != want {
			t.Errorf("WorkDir(%s) = %q, %v; want %q", session.Name, got, err, want)
		}
	}
	got, err := b.FindWork(t.Context(), []backend.Work{{Session: session, Program: program}})
	if wantDirs := map[string]string{session.Name: want}; err != nil || !maps.Equal(got.Dirs, wantDirs) {
		t.Errorf("FindWork with program %d = %v, %v; want %v", program, got, err, wantDirs)
	}
}

// longSince is the age of a session whose login shell has long been up.
const longSince = time.Minute

// agedTo sets the backend's clock to age after the held session was made, and
// returns the session as listed.
func agedTo(t *testing.T, s Subject, name string, age time.Duration) backend.Session {
	t.Helper()
	session := listed(t, s.Backend(), name)
	s.SetNow(session.Created.Add(age))
	return session
}

func listed(t *testing.T, b backend.Backend, name string) backend.Session {
	t.Helper()
	sessions, err := b.List(t.Context())
	if err != nil {
		t.Fatalf("List = %v", err)
	}
	i := slices.IndexFunc(sessions, func(s backend.Session) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("%q not in List %+v", name, sessions)
	}
	return sessions[i]
}

func names(t *testing.T, b backend.Backend) []string {
	t.Helper()
	sessions, err := b.List(t.Context())
	if err != nil {
		t.Fatalf("List = %v", err)
	}
	out := []string{}
	for _, s := range sessions {
		out = append(out, s.Name)
	}
	return out
}

// assertListing compares a listed session with what Hold said to expect.
func assertListing(t *testing.T, got, want backend.Session) {
	t.Helper()
	pid := got.PID == want.PID || want.PID == 0 && got.PID > 0
	created := got.Created.Equal(want.Created) || want.Created.IsZero() && !got.Created.IsZero() && !got.Created.After(time.Now())
	rest, wantRest := got, want
	rest.PID, rest.Created, wantRest.PID, wantRest.Created = 0, time.Time{}, 0, time.Time{}
	if !pid || !created || rest != wantRest {
		t.Errorf("listed %+v, want %+v (a zero PID or Created standing for one the backend chose)", got, want)
	}
}

// assertSession asserts that Session reads name as List lists it.
func assertSession(t *testing.T, ctx context.Context, b backend.Backend, name string) {
	t.Helper()
	got, err := b.Session(ctx, name)
	if want := listed(t, b, name); err != nil || got != want {
		t.Errorf("Session(%q) = %+v, %v; want %+v, as List lists it", name, got, err, want)
	}
}

// assertReached asserts that every call reaches the session held under name.
func assertReached(t *testing.T, ctx context.Context, b backend.Backend, name string) {
	t.Helper()
	if exists, err := b.Exists(ctx, name); err != nil || !exists {
		t.Errorf("Exists(%q) = %v, %v; want true", name, exists, err)
	}
	for _, op := range perSession {
		if err := op.call(ctx, b, name); err != nil {
			t.Errorf("%s(%q) = %v", op.name, name, err)
		}
	}
}

// assertGone asserts that no session is held under name.
func assertGone(t *testing.T, ctx context.Context, b backend.Backend, name string) {
	t.Helper()
	if exists, err := b.Exists(ctx, name); err != nil || exists {
		t.Errorf("Exists(%q) = %v, %v; want false", name, exists, err)
	}
	for _, op := range perSession {
		if err := op.call(ctx, b, name); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("%s(%q) = %v, want ErrNoSuchSession", op.name, name, err)
		}
	}
}

// assertInvalid asserts that every call refuses each name.
func assertInvalid(t *testing.T, ctx context.Context, b backend.Backend, names ...string) {
	t.Helper()
	for _, name := range names {
		if exists, err := b.Exists(ctx, name); err != nil || exists {
			t.Errorf("Exists(%q) = %v, %v; want false", name, exists, err)
		}
		for _, op := range perSession {
			if err := op.call(ctx, b, name); !errors.Is(err, backend.ErrInvalidName) {
				t.Errorf("%s(%q) = %v, want ErrInvalidName", op.name, name, err)
			}
		}
		if _, err := b.Create(ctx, name, "/", nil); !errors.Is(err, backend.ErrInvalidName) {
			t.Errorf("Create(%q) = %v, want ErrInvalidName", name, err)
		}
	}
}

// assertHeldAs asserts that every call naming asked refuses it as held only
// under held.
func assertHeldAs(t *testing.T, ctx context.Context, b backend.Backend, asked, held string) {
	t.Helper()
	for _, op := range perSession {
		err := op.call(ctx, b, asked)
		if got, ok := errors.AsType[*backend.HeldAsError](err); !ok || got.Held != held {
			t.Errorf("%s(%q) = %v, want a HeldAsError held as %q", op.name, asked, err, held)
		}
	}
}

func assertExists(t *testing.T, err error, held string) {
	t.Helper()
	if exists, ok := errors.AsType[*backend.SessionExistsError](err); !ok || exists.Held != held {
		t.Errorf("Create = %v, want a SessionExistsError held as %q", err, held)
	}
}

// values are key's values in env, in order.
func values(env []string, key string) []string {
	var out []string
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			out = append(out, v)
		}
	}
	return out
}

func quoted(name string) string {
	if name == "" {
		return "no session"
	}
	return `"` + name + `"`
}
