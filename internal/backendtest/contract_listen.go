package backendtest

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/runnertoken"
)

// hearing bounds the wait for what a listener should hear or end at.
const hearing = 5 * time.Second

func attachedContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("each is counted while it is attached, and no terminal holds a session with none", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Hold(t, "other", Answering)
		b := s.Backend()
		assertAttached(t, b, map[string]backend.Terminals{})

		s.Lead(t, "work", "PORTAL_ATTACH", "tok123")
		assertAttached(t, b, map[string]backend.Terminals{"work": {Seen: 1}})
		assertHeld(t, b, "work", true)
		assertHeld(t, b, "other", false)

		if err := b.Detach(t.Context(), "work"); err != nil {
			t.Fatalf("Detach = %v", err)
		}
		// The session drops its clients one by one, the detach's own among them,
		// so one may be there still as Detach returns.
		harnesstest.PollUntil(t, hearing, time.Millisecond, func() bool {
			attached, err := b.Attached()
			return err != nil || len(attached) == 0
		})
		assertAttached(t, b, map[string]backend.Terminals{})
		assertHeld(t, b, "work", false)
	})

	t.Run("one of Portal's own that nobody sees holds it, and is told from any other", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Lead(t, "work", runnertoken.Var, runnertoken.Unseen)
		assertAttached(t, s.Backend(), map[string]backend.Terminals{"work": {Unseen: 1}})
		assertHeld(t, s.Backend(), "work", true)
	})

	t.Run("none holds one as Create makes it", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(Creating); why != "" {
			t.Skip(why)
		}
		b, dir := s.Backend(), t.TempDir()
		for i := range 5 {
			name := fmt.Sprint("made", i)
			made := make(chan error, 1)
			go func() {
				_, err := b.Create(t.Context(), name, dir, []string{"sleep", "1000"})
				made <- err
			}()
			for done := false; !done; {
				select {
				case err := <-made:
					if done = true; err != nil {
						t.Fatalf("Create(%q) = %v", name, err)
					}
				default:
				}
				// Until it is made, whether anything holds it can't always be told.
				if held, _ := backend.Held(t.Context(), b, name); held {
					t.Errorf("Held(%q) = true as it is made, want nobody there", name)
				}
			}
			assertHeld(t, b, name, false)
		}
		assertAttached(t, b, map[string]backend.Terminals{})
	})

	t.Run("a zmx run connected to it is none", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(RunClients); why != "" {
			t.Skip(why)
		}
		s.Hold(t, "work", Answering)
		s.RunConnected(t, "work")

		assertAttached(t, s.Backend(), map[string]backend.Terminals{})
		assertHeld(t, s.Backend(), "work", false)
	})
}

func listenContract(t *testing.T, newSubject func(t *testing.T) Subject) {
	t.Run("it hears each report the session prints, in order, and is stopped by nothing else printed", func(t *testing.T) {
		s := newSubject(t)
		printed := s.HoldPrinting(t, "work")
		l := listenTo(t, t.Context(), s.Backend(), "work")
		assertHears(t, l, printed)

		text := base64.StdEncoding.EncodeToString([]byte("Reading the plan"))
		printed("plain \x1b[1mbold\x1b[0m" + reported("state=working:msg="+text) + "\x1b]7501;state=blo")
		printed("cked:id=a/b\a" + reported("state=done:x="+strings.Repeat("y", 8000)) + reported("state=napping"))
		printed("\x1b]7501;state=error" + reported("state=clear:id=a") + reported("state=idle"))

		for _, want := range []programstatus.Report{
			{State: programstatus.Working}, {State: programstatus.Blocked, ID: "a/b"}, {State: programstatus.Clear, ID: "a"}, {State: programstatus.Idle},
		} {
			if got := l.next(t); got != want {
				t.Fatalf("heard %+v, want %+v", got, want)
			}
		}
	})

	t.Run("it is no terminal, whether one is attached or not", func(t *testing.T) {
		s := newSubject(t)
		printed := s.HoldPrinting(t, "work")
		b := s.Backend()
		l := listenTo(t, t.Context(), b, "work")
		assertHears(t, l, printed)

		assertAttached(t, b, map[string]backend.Terminals{})
		assertHeld(t, b, "work", false)
		if env, err := b.LeaderEnv(t.Context(), "work"); err != nil || len(env) != 0 {
			t.Errorf("LeaderEnv = %+v, %v; want none with a listener alone", env, err)
		}

		s.Lead(t, "work", "PORTAL_ATTACH", "tok123")
		assertAttached(t, b, map[string]backend.Terminals{"work": {Seen: 1}})
		assertHears(t, l, printed)
	})

	t.Run("the backend answers a program for want of a terminal, as with no listener", func(t *testing.T) {
		s := newSubject(t)
		if why := s.Lacks(TerminalAnswers); why != "" {
			t.Skip(why)
		}
		printed := s.HoldPrinting(t, "work")
		alone := s.Ask(t, "work")
		if alone == "" {
			t.Fatal("nothing answered with no listener, so the case shows nothing")
		}
		l := listenTo(t, t.Context(), s.Backend(), "work")
		assertHears(t, l, printed)

		if got := s.Ask(t, "work"); got != alone {
			t.Errorf("with a listener the program was answered %q, want %q as without", got, alone)
		}
	})

	t.Run("a detach, as a take makes, drops it with every client, and another hears what comes after", func(t *testing.T) {
		s := newSubject(t)
		printed := s.HoldPrinting(t, "work")
		b := s.Backend()
		l := listenTo(t, t.Context(), b, "work")
		assertHears(t, l, printed)

		if err := b.Detach(t.Context(), "work"); err != nil {
			t.Fatalf("Detach with a listener = %v", err)
		}
		if err := l.end(t); errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Hear once detached = %v, want the session still there", err)
		}
		again := listenTo(t, t.Context(), b, "work")
		assertHears(t, again, printed)
		assertHeld(t, b, "work", false)
	})

	t.Run("a kill ends the session with a listener on it, and the listener's hearing with ErrNoSuchSession", func(t *testing.T) {
		s := newSubject(t)
		printed := s.HoldPrinting(t, "work")
		b := s.Backend()
		l := listenTo(t, t.Context(), b, "work")
		assertHears(t, l, printed)

		if err := b.Kill(t.Context(), "work"); err != nil {
			t.Fatalf("Kill with a listener = %v", err)
		}
		if err := l.end(t); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Hear once the session is killed = %v, want ErrNoSuchSession", err)
		}
	})

	t.Run("its hearing ends with its context, for that context's cause", func(t *testing.T) {
		s := newSubject(t)
		s.HoldPrinting(t, "work")
		cause := errors.New("the listener stops")
		ctx, cancel := context.WithCancelCause(t.Context())
		l := listenTo(t, ctx, s.Backend(), "work")

		cancel(cause)
		if err := l.end(t); !errors.Is(err, cause) {
			t.Errorf("Hear = %v, want its context's cause", err)
		}
		if _, err := s.Backend().Listen(ctx, "work"); !errors.Is(err, cause) {
			t.Errorf("Listen under the ended context = %v, want its cause", err)
		}
	})

	t.Run("a session that doesn't answer is still listened to, and one turning calls away is ErrTimeout", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "silent", Silent)
		s.Hold(t, "refusing", Refusing)
		ctx, cancel := context.WithCancel(t.Context())
		l := listenTo(t, ctx, s.Backend(), "silent")

		select {
		case err := <-l.ended:
			t.Errorf("Hear on a silent session = %v, want it to go on", err)
		case <-time.After(50 * time.Millisecond):
		}
		cancel()
		_ = l.end(t)
		if _, err := s.Backend().Listen(t.Context(), "refusing"); !errors.Is(err, backend.ErrTimeout) || errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Listen to a refusing session = %v, want ErrTimeout and not ErrNoSuchSession", err)
		}
	})

	t.Run("it finds a session only by its exact name", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Hold(t, "crashed", Crashed)
		b := s.Backend()

		for name, want := range map[string]error{
			"gone": backend.ErrNoSuchSession, "crashed": backend.ErrNoSuchSession, "WORK": backend.ErrNoSuchSession, "a/b": backend.ErrInvalidName, "": backend.ErrInvalidName,
		} {
			if _, err := b.Listen(t.Context(), name); !errors.Is(err, want) {
				t.Errorf("Listen(%q) = %v, want %v", name, err, want)
			}
		}
	})

	t.Run("Sockets finds each session there is to listen to, answering or not, and what one whose daemon died left", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "work", Answering)
		s.Hold(t, "_portal-own", Answering)
		s.Hold(t, "silent", Silent)
		s.Hold(t, "crashed", Crashed)

		files := sockets(t, s.Backend())
		if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, []string{"_portal-own", "crashed", "silent", "work"}) {
			t.Errorf("Sockets = %q, want each session's", got)
		}
		if again := sockets(t, s.Backend()); !maps.Equal(again, files) {
			t.Errorf("Sockets = %v with nothing made since, want %v as before", again, files)
		}
	})

	t.Run("a session made again under a name has another socket file, whether the last ended or its daemon died", func(t *testing.T) {
		s := newSubject(t)
		s.Hold(t, "killed", Answering)
		s.Hold(t, "crashed", Crashed)
		before := sockets(t, s.Backend())
		if err := s.Backend().Kill(t.Context(), "killed"); err != nil {
			t.Fatalf("Kill = %v", err)
		}
		s.Hold(t, "killed", Answering)
		s.Hold(t, "crashed", Answering)

		after := sockets(t, s.Backend())
		for name, file := range before {
			if again, ok := after[name]; !ok || again == file {
				t.Errorf("Sockets has %s at %v once made again, want another file than %v", name, again, file)
			}
		}
	})
}

func sockets(t *testing.T, b backend.Backend) map[string]backend.SocketFile {
	t.Helper()
	files, err := b.Sockets()
	if err != nil {
		t.Fatalf("Sockets = %v", err)
	}
	return files
}

// reported is a report as a program prints it.
func reported(body string) string { return "\x1b]7501;" + body + "\x1b\\" }

// listener is a Listening being heard.
type listener struct {
	reports chan programstatus.Report
	ended   chan error
}

func listenTo(t *testing.T, ctx context.Context, b backend.Backend, name string) *listener {
	t.Helper()
	l, err := b.Listen(ctx, name)
	if err != nil {
		t.Fatalf("Listen(%q) = %v", name, err)
	}
	heard := &listener{reports: make(chan programstatus.Report, 100), ended: make(chan error, 1)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		heard.ended <- l.Hear(func(r programstatus.Report) { heard.reports <- r })
	}()
	t.Cleanup(func() {
		_ = l.Close()
		<-done
	})
	return heard
}

func (l *listener) next(t *testing.T) programstatus.Report {
	t.Helper()
	select {
	case r := <-l.reports:
		return r
	case <-time.After(hearing):
		t.Fatal("the listener heard no more")
	}
	return programstatus.Report{}
}

// end is why the hearing ended.
func (l *listener) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-l.ended:
		if err == nil {
			t.Error("Hear ended with no error, want why it did")
		}
		return err
	case <-time.After(hearing):
		t.Fatal("the hearing never ended")
	}
	return nil
}

// assertHears has the session print reports until l hears one. A listener hears
// from some moment after Listen returns, once the backend takes up its call, so
// one printed before then is lost.
func assertHears(t *testing.T, l *listener, printed func(string)) {
	t.Helper()
	for deadline, n := time.Now().Add(hearing), 0; time.Now().Before(deadline); n++ {
		id := fmt.Sprint("n", n)
		printed(reported("state=done:id=" + id))
		for heard := true; heard; {
			select {
			case r := <-l.reports:
				if r == (programstatus.Report{State: programstatus.Done, ID: id}) {
					return
				}
			case <-time.After(100 * time.Millisecond):
				heard = false
			}
		}
	}
	t.Fatal("the listener heard nothing the session printed")
}

func assertAttached(t *testing.T, b backend.Backend, want map[string]backend.Terminals) {
	t.Helper()
	if got, err := b.Attached(); err != nil || !maps.Equal(got, want) {
		t.Errorf("Attached = %v, %v; want %v", got, err, want)
	}
}

func assertHeld(t *testing.T, b backend.Backend, name string, want bool) {
	t.Helper()
	if held, err := backend.Held(t.Context(), b, name); err != nil || held != want {
		t.Errorf("Held(%q) = %v, %v; want %v", name, held, err, want)
	}
}
