package agents_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/state"
)

const session, sessionPID = "api-x7Kd9a", 4100

var (
	created = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	since   = created.Add(time.Hour)
	program = backend.Process{PID: 4242, Started: created.Add(time.Minute)}
)

// record is the session's, in mark since since, reported by program.
func record(mark agents.Mark) agents.Record {
	return agents.Record{Created: created, PID: sessionPID, Mark: mark, Since: since, Program: program}
}

// write writes the states file in dir.
func write(t *testing.T, dir string, records agents.Records) {
	t.Helper()
	data, err := agents.Encode(records)
	if err != nil {
		t.Fatalf("Encode = %v", err)
	}
	if err := agents.Write(dir, data); err != nil {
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

func TestDoing(t *testing.T) {
	running := proctable.Process{PID: program.PID, Started: program.Started, Command: "agent"}
	other, shell, exiting := running, running, running
	other.Started = other.Started.Add(time.Second)
	shell.Command = "zsh"
	exiting.Gone = true
	unread := errors.New("operation not permitted")
	looked := since.Add(time.Minute)

	type process struct {
		name string
		proctable.Process
		err error
	}
	runs := process{"while its program runs", running, nil}
	gone := []process{
		{"once its program has exited", proctable.Process{}, proctable.ErrGone},
		{"once its program is exiting", exiting, nil},
		{"once its program's pid is another's", other, nil},
		{"once its program has become the user's shell", shell, nil},
		{"while its program can't be read", proctable.Process{}, unread},
	}
	type want struct {
		mark  agents.Mark
		since time.Time
	}
	assert := func(t *testing.T, held agents.Record, lookedAt time.Time, p process, want want) {
		t.Helper()
		dir := t.TempDir()
		write(t, dir, agents.Records{session: held})
		if !lookedAt.IsZero() {
			lookAt(t, dir, lookedAt)
		}
		sessions, err := agents.In(dir).Reading(func(pid int) (proctable.Process, error) {
			if pid != program.PID {
				return proctable.Process{}, proctable.ErrGone
			}
			return p.Process, p.err
		}).Read()
		if err != nil {
			t.Fatalf("Read = %v", err)
		}
		if got := sessions.Doing(session, created, sessionPID); got.Mark != want.mark || !got.Since.Equal(want.since) {
			t.Errorf("Doing = %s since %v, want %s since %v", got.Mark, got.Since, want.mark, want.since)
		}
	}

	for _, mark := range []agents.Mark{agents.Asking, agents.Working, agents.Idle} {
		t.Run(mark.String()+" stands "+runs.name+", looked at or not", func(t *testing.T) {
			assert(t, record(mark), time.Time{}, runs, want{mark, since})
			assert(t, record(mark), looked, runs, want{mark, since})
		})
		for _, p := range gone {
			t.Run(mark.String()+" goes "+p.name, func(t *testing.T) {
				assert(t, record(mark), time.Time{}, p, want{})
			})
		}
		t.Run(mark.String()+" by no program known never stands", func(t *testing.T) {
			held := record(mark)
			held.Program = backend.Process{}
			assert(t, held, time.Time{}, runs, want{})
		})
	}

	for _, p := range append(gone, runs) {
		t.Run("finished and not looked at since stands "+p.name, func(t *testing.T) {
			assert(t, record(agents.Finished), time.Time{}, p, want{agents.Finished, since})
			assert(t, record(agents.Finished), since.Add(-time.Second), p, want{agents.Finished, since})
		})
	}
	// over is top with a mark beneath it that began before it did, or after.
	over := func(top agents.Mark, beneath agents.Mark, at time.Time) agents.Record {
		held := record(top)
		held.Beneath = agents.Doing{Mark: beneath, Since: at}
		return held
	}
	finished := since.Add(-time.Minute)
	t.Run("asking stands over what it had finished, while its program runs", func(t *testing.T) {
		assert(t, over(agents.Asking, agents.Finished, finished), time.Time{}, runs, want{agents.Asking, since})
		assert(t, over(agents.Asking, agents.Finished, finished), looked, runs, want{agents.Asking, since})
	})
	for _, p := range gone {
		t.Run("asking, it had finished "+p.name+", unless somebody has looked", func(t *testing.T) {
			assert(t, over(agents.Asking, agents.Finished, finished), time.Time{}, p, want{agents.Finished, finished})
			assert(t, over(agents.Asking, agents.Finished, finished), looked, p, want{})
		})
		t.Run("finished with more under way, it is gone once looked at "+p.name, func(t *testing.T) {
			assert(t, over(agents.Finished, agents.Working, finished), time.Time{}, p, want{agents.Finished, since})
			assert(t, over(agents.Finished, agents.Working, finished), looked, p, want{})
		})
	}
	t.Run("finished with more under way, it is working once looked at", func(t *testing.T) {
		assert(t, over(agents.Finished, agents.Working, finished), time.Time{}, runs, want{agents.Finished, since})
		assert(t, over(agents.Finished, agents.Working, finished), looked, runs, want{agents.Working, finished})
	})
	t.Run("finished and looked at since is idle from the look, while its program runs", func(t *testing.T) {
		assert(t, record(agents.Finished), looked, runs, want{agents.Idle, looked})
	})
	for _, p := range gone {
		t.Run("finished and looked at since goes "+p.name, func(t *testing.T) {
			assert(t, record(agents.Finished), looked, p, want{})
		})
	}
}

func TestDoingCountsForTheSessionsOwnCreation(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, agents.Records{session: record(agents.Finished)})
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
	held := record(agents.Working)
	held.Program = backend.Process{PID: p.PID, Started: p.Started}
	write(t, dir, agents.Records{session: held})
	sessions, err := agents.In(dir).Read()
	if err != nil {
		t.Fatalf("Read = %v", err)
	}

	if got := sessions.Doing(session, created, sessionPID); got.Mark != agents.Working {
		t.Errorf("Doing with its program running = %s, want working", got.Mark)
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	if got := sessions.Doing(session, created, sessionPID); got != (agents.Doing{}) {
		t.Errorf("Doing with its program killed = %+v, want no agent", got)
	}
}

func TestStatesFile(t *testing.T) {
	t.Run("it reads back as it was written, for its owner's eyes alone", func(t *testing.T) {
		dir := t.TempDir()
		want := agents.Records{
			session:       record(agents.Working),
			"web-Qm3pLz":  {Created: created, PID: 7, Mark: agents.Finished, Since: since},
			"docs-Rn4sTv": {Created: created, PID: 8, Mark: agents.Asking, Since: since, Beneath: agents.Doing{Mark: agents.Finished, Since: created}},
		}
		write(t, dir, want)

		if got, err := agents.Load(dir); err != nil || !maps.Equal(got, want) {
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
		if err != nil || sessions.Doing(session, created, sessionPID) != (agents.Doing{}) {
			t.Errorf("Read = %v, want no agent and no error", err)
		}
		if _, err := os.Stat(agents.Path(dir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reading it made %s: %v", agents.Path(dir), err)
		}
	})

	for name, body := range map[string]string{
		"cut short":                      `{"version":1,"sess`,
		"of another version":             `{"version":2,"sessions":{}}`,
		"naming a state this can't read": `{"version":1,"sessions":{"a":{"state":"napping"}}}`,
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
		})
	}
}

// The file is what other readers of a Portal's state see, so its words are held.
func TestStatesFileSpellsEachState(t *testing.T) {
	data, err := agents.Encode(agents.Records{
		"a": {Mark: agents.Asking}, "f": {Mark: agents.Finished}, "i": {Mark: agents.Idle}, "w": {Mark: agents.Working},
	})
	if err != nil {
		t.Fatalf("Encode = %v", err)
	}
	var file struct {
		Version  int
		Sessions map[string]struct{ State string }
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	got := map[string]string{}
	for name, s := range file.Sessions {
		got[name] = s.State
	}
	if want := map[string]string{"a": "asking", "f": "finished", "i": "idle", "w": "working"}; file.Version != 1 || !maps.Equal(got, want) {
		t.Errorf("version %d, states %v; want 1 and %v", file.Version, got, want)
	}
}
