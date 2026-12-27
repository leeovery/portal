package agents_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/state"
)

const session, sessionPID = "api-x7Kd9a", 4100

var (
	created = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	program = backend.Process{PID: 4242, Started: created}
)

// record is the session's, of what program reported, one a minute from created.
func record(reports ...programstatus.Report) agents.Record {
	return agents.Record{Created: created, PID: sessionPID, Program: program, Said: said(reports...)}
}

// write writes the states file in dir.
func write(t *testing.T, dir string, records agents.Records) {
	t.Helper()
	if err := agents.Write(dir, records); err != nil {
		t.Fatalf("Write = %v", err)
	}
}

// lookAt sets when the session was last looked at.
func lookAt(t *testing.T, dir string, at time.Time) {
	t.Helper()
	if err := state.Look(dir, session); err != nil {
		t.Fatal(err)
	}
	stem, err := state.SessionStem(session)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "looked", stem), at, at); err != nil {
		t.Fatal(err)
	}
}

func TestDoingCountsForTheSessionsOwnCreation(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, agents.Records{session: record(at(done, ""))})
	sessions, err := agents.In(dir).Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	for _, tt := range []struct {
		name, session string
		created       time.Time
		pid           int
		want          agents.Mark
	}{
		{"its own, in another zone", session, created.Local(), sessionPID, agents.Finished},
		{"another made under the name since", session, created.Add(time.Second), sessionPID, agents.Shell},
		{"another made in the same second", session, created, sessionPID + 1, agents.Shell},
		{"one whose creation isn't known", session, time.Time{}, 0, agents.Shell},
		{"another session", "web-Qm3pLz", created, sessionPID, agents.Shell},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := sessions.Doing(tt.session, tt.created, tt.pid); got.Mark != tt.want {
				t.Errorf("Doing = %s, want %s", got.Mark, tt.want)
			}
		})
	}
}

// A real process that exits is told from one that runs.
func TestDoingReadsTheProcessesRunning(t *testing.T) {
	child := exec.Command("/bin/sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	p, err := proctable.Read(child.Process.Pid)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	dir := t.TempDir()
	held := record(at(working, ""))
	held.Program = backend.Process{PID: p.PID, Started: p.Started}
	write(t, dir, agents.Records{session: held})
	doing := func() agents.Doing {
		t.Helper()
		sessions, err := agents.In(dir).Read()
		if err != nil {
			t.Fatalf("Read = %v", err)
		}
		return sessions.Doing(session, created, sessionPID)
	}

	if got := doing(); got.Mark != agents.Working {
		t.Errorf("Doing with its program running = %s, want working", got.Mark)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	if got := doing(); got != (agents.Doing{}) {
		t.Errorf("Doing with its program killed = %+v, want no agent", got)
	}
}

func TestStatesFile(t *testing.T) {
	t.Run("it reads back as it was written, for its owner's eyes alone", func(t *testing.T) {
		dir := t.TempDir()
		want := agents.Records{
			session:        record(at(done, ""), at(blocked, "a/b"), at(working, "c")),
			"web-Qm3pLz":   {Created: created, PID: 7, Said: said(at(done, "a"))},
			"build-Lk2sWe": {Created: created, PID: 9, Crowd: 77, Said: said(at(working, ""))},
			"docs-Rf4TmZ": {
				Created: created, PID: 8, Program: program, Others: []backend.Process{helper}, Said: said(at(idle, "")),
				Behind: []agents.Record{{Created: created, PID: 8, Program: suspended, Said: said(at(blocked, ""))}},
			},
		}
		write(t, dir, want)

		if got, err := agents.Load(dir); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Load = %+v, %v; want %+v", got, err, want)
		}
		info, err := os.Stat(agents.Path(dir))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, %v; want 0600", info.Mode(), err)
		}
	})

	t.Run("none is no agent anywhere, and no error", func(t *testing.T) {
		dir := t.TempDir()
		sessions, err := agents.In(dir).Read()
		if err != nil || sessions.Doing(session, created, sessionPID) != (agents.Doing{}) || sessions.Work(session, created, sessionPID, foreground.Jobs{}) != agents.NotAtWork {
			t.Errorf("Read = %v, want no agent and no error", err)
		}
		if _, err := os.Stat(agents.Path(dir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reading it made %s: %v", agents.Path(dir), err)
		}
	})

	t.Run("one of the marks it once held is no agent, and no error", func(t *testing.T) {
		dir := t.TempDir()
		const body = `{"version":1,"sessions":{"api-x7Kd9a":{"created":"2026-12-26T09:00:00Z","pid":4100,"state":"finished","since":"2026-12-26T09:00:00Z","beneath":{"state":"working","since":"2026-12-26T09:00:00Z"},"root":true}}}`
		if err := os.WriteFile(agents.Path(dir), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if sessions, err := agents.In(dir).Read(); err != nil || sessions.Doing(session, created, sessionPID) != (agents.Doing{}) {
			t.Errorf("Read = %v, want no agent and no error", err)
		}
	})

	for name, body := range map[string]string{
		"cut short":                      `{"version":1,"sess`,
		"of another version":             `{"version":2,"sessions":{}}`,
		"naming a state this can't read": `{"version":1,"sessions":{"a":{"records":[{"state":"napping"}]}}}`,
	} {
		t.Run("one "+name+" is an error, and no agent anywhere", func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(agents.Path(dir), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			sessions, err := agents.In(dir).Read()
			if err == nil || sessions.Doing(session, created, sessionPID) != (agents.Doing{}) {
				t.Errorf("Read of %s = %v, want an error and no agent", body, err)
			}
			if got := sessions.Work(session, created, sessionPID, foreground.Jobs{}); got != agents.WorkUntold {
				t.Errorf("Work = %+v, want nothing told", got)
			}
		})
	}
}

// A daemon reads what the one before it wrote, whichever version that was.
func TestStatesFileAsItIsWritten(t *testing.T) {
	dir := t.TempDir()
	held := record(at(done, ""), at(blocked, "a"), at(blocked, "a"))
	held.Said.GiveWay(minute(1))
	held.Untraced = minute(2)
	held.Others = []backend.Process{helper}
	held.Behind = []agents.Record{{Created: created, PID: sessionPID, Program: suspended, Said: said(at(idle, ""))}}
	write(t, dir, agents.Records{session: held})

	got, err := os.ReadFile(agents.Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"version":1,"sessions":{"api-x7Kd9a":{"created":"2026-12-26T09:00:00Z","pid":4100,"program":{"pid":4242,"started":"2026-12-26T09:00:00Z"},"others":[{"pid":4243,"started":"2026-12-26T09:00:00Z"}],"records":[` +
		`{"id":"","state":"done","since":"2026-12-26T09:00:00Z","at":"2026-12-26T09:00:00Z","left":true},` +
		`{"id":"ca978112ca1bbdca","state":"blocked","since":"2026-12-26T09:01:00Z","at":"2026-12-26T09:02:00Z"}],"untraced":"2026-12-26T09:02:00Z",` +
		`"behind":[{"created":"2026-12-26T09:00:00Z","pid":4100,"program":{"pid":4141,"started":"2026-12-26T09:00:00Z"},"records":[` +
		`{"id":"","state":"idle","since":"2026-12-26T09:00:00Z","at":"2026-12-26T09:00:00Z"}]}]}}}`
	if string(got) != want {
		t.Errorf("the states file = %s\nwant %s", got, want)
	}
}
