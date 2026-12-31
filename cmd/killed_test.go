package cmd

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// killEntry moves the entry of the session name to the killed, as its kill does
// once it is known to have ended.
func killEntry(t *testing.T, name string) { killEntryAt(t, name, time.Now()) }

func killEntryAt(t *testing.T, name string, at time.Time) {
	t.Helper()
	if _, err := sessionindex.Update(os.Getenv("PORTAL_STATE_DIR"), "cli", func(idx *sessionindex.Index) error {
		e, _ := idx.Lookup(name)
		if !idx.Kill(e, at) {
			t.Fatalf("no entry of %s to kill", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Each way a command finds an asleep session finds one that is killed gone.
func TestNoCommandFindsAKilledSession(t *testing.T) {
	const name = "notes-Rf4TmZ"
	ways := map[string][]string{
		"open by its name":                 {"open", name},
		"open by its name, pinned":         {"open", "-s", name},
		"open by a glob":                   {"open", "notes-*"},
		"open by its resume command":       {"open", "--resuming", talk},
		"open by a search":                 {"open", "/notes"},
		"start by its name":                {"start", name},
		"start by its name, pinned":        {"start", "-s", name},
		"start by a glob":                  {"start", "-s", "notes-*"},
		"start by its resume command":      {"start", "--resuming", talk},
		"open by its name as a burst does": {"open", "--session", name, "--ack", "b1:t1"},
	}
	stage := func(t *testing.T) *resumingWorld {
		w := newResumingWorld(t)
		w.asleep(t, name, "blog-c3d4")
		w.hook(t, "blog-c3d4", "make serve", nil)
		withFuncSeam(t, &bringBackUnopened, func(_ context.Context, name string) (restore.Brought, error) {
			w.brought = append(w.brought, name)
			return restore.BroughtBack, nil
		})
		withFuncSeam(t, &openTUIFunc, func(*cobra.Command, pickerLanding, []string) error { return nil })
		return w
	}
	run := func(t *testing.T, args []string) error {
		withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal"}, args...) })
		_, _, err := runRootCmd(t, args...)
		return err
	}
	for way, args := range ways {
		t.Run(way, func(t *testing.T) {
			w := stage(t)
			if err := run(t, args); !slices.Equal(w.brought, []string{name}) {
				t.Fatalf("asleep, it brought back %q, %v; want %s, or this proves nothing", w.brought, err, name)
			}

			w = stage(t)
			killEntry(t, name)
			err := run(t, args)

			if len(w.brought) != 0 || len(w.attached) != 0 {
				t.Errorf("it brought back %q and attached %q, want neither of a killed session", w.brought, w.attached)
			}
			if searched := strings.HasPrefix(args[1], "/"); !searched && err == nil {
				t.Error("it succeeded, want no session found")
			}
			if idx := readIndex(t, w.dir); len(idx.Killed()) != 1 {
				t.Errorf("killed = %+v, want it left as it is", idx.Killed())
			}
		})
	}

	t.Run("list and its completion name every other", func(t *testing.T) {
		w := stage(t)
		withListDeps(t, ListDeps{IsTTY: func() bool { return false }})
		killEntry(t, name)
		if got := runList(t); got != "blog-c3d4\n" {
			t.Errorf("list = %q, want blog alone", got)
		}
		if names, _ := completeSessionNames(""); slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, name) }) {
			t.Errorf("completion = %q, want no killed session", names)
		}
		if _, _, err := runRootCmd(t, "snooze", name); err == nil || !strings.HasPrefix(err.Error(), "No session found: "+name) {
			t.Errorf("snooze = %v, want no session found", err)
		}
		if idx := readIndex(t, w.dir); len(idx.Killed()) != 1 {
			t.Errorf("killed = %+v, want it left as it is", idx.Killed())
		}
	})
}

func TestPickerListsTheKilledLast(t *testing.T) {
	stageKilled := func(t *testing.T, ago map[string]time.Duration) *backendtest.Fake {
		t.Helper()
		fake := backendtest.New(backend.Session{Name: "api", Dir: "/work/api", Created: joinCreated, PID: 4242})
		withBackendDeps(t, BackendDeps{Backend: fake})
		dir := isolateStateDir(t)
		entries := []sessionindex.Entry{{Name: "api", CreatedAt: joinCreated, PID: 4242}, {Name: "asleep", CreatedAt: savedBeforeBoot}}
		for name := range ago {
			entries = append(entries, sessionindex.Entry{Name: name, Label: name + " label", Dir: "/work/" + name, Project: "/work", Cwd: "/work/" + name + "/src", CreatedAt: joinCreated, PID: 7})
		}
		saveIndex(t, dir, entries...)
		for name, before := range ago {
			killEntryAt(t, name, time.Now().Add(-before))
		}
		return fake
	}
	rows := func(t *testing.T, fake *backendtest.Fake) []tui.Session {
		t.Helper()
		rows, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	names := func(rows []tui.Session) []string {
		var names []string
		for _, r := range rows {
			names = append(names, r.Name)
		}
		return names
	}

	t.Run("the last killed first, each neither running nor asleep, and doing nothing", func(t *testing.T) {
		fake := stageKilled(t, map[string]time.Duration{"old": 6 * 24 * time.Hour, "new": time.Minute, "between": time.Hour})

		got := rows(t, fake)

		if want := []string{"api", "asleep", "new", "between", "old"}; !slices.Equal(names(got), want) {
			t.Fatalf("rows = %q, want %q", names(got), want)
		}
		if got[0].Killed != (time.Time{}) || got[1].Killed != (time.Time{}) {
			t.Errorf("rows = %+v, want neither of the first two killed", got[:2])
		}
		row := got[2]
		if row.Killed.IsZero() || time.Since(row.Killed) > 2*time.Minute {
			t.Errorf("killed at %s, want a minute ago", row.Killed)
		}
		if want := (tui.Session{Name: "new", Label: "new label", Dir: "/work/new", Project: "/work", Cwd: "/work/new/src", Killed: row.Killed}); row != want {
			t.Errorf("row = %+v, want %+v", row, want)
		}
	})

	t.Run("none past its week, though no daemon has deleted it", func(t *testing.T) {
		fake := stageKilled(t, map[string]time.Duration{"past": tui.KilledFor, "nearly": tui.KilledFor - time.Minute})
		if got, want := names(rows(t, fake)), []string{"api", "asleep", "nearly"}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})

	// One made outside Portal, that no poll has come to yet.
	t.Run("none whose name a running session has taken", func(t *testing.T) {
		fake := stageKilled(t, map[string]time.Duration{"new": time.Minute})
		fake.Add(backend.Session{Name: "new", Created: joinCreated.Add(time.Hour), PID: 99})
		if got := rows(t, fake); len(got) != 3 || slices.ContainsFunc(got, func(s tui.Session) bool { return !s.Killed.IsZero() }) {
			t.Errorf("rows = %+v, want the running session alone under its name", got)
		}
	})

	t.Run("a look at what each is doing leaves them as they are", func(t *testing.T) {
		fake := stageKilled(t, map[string]time.Duration{"new": time.Minute})
		listed := rows(t, fake)
		looked := newPickerWatcher(t.TempDir(), &terminalWatch{b: fake}).Doing(listed)
		if i := slices.Index(names(listed), "new"); looked[i] != listed[i] || looked[i].Doing != (agents.Doing{}) {
			t.Errorf("looked at as %+v, want %+v", looked[i], listed[i])
		}
	})
}

func TestPickerRestorer_BringsBackAKilledSession(t *testing.T) {
	const name = "notes"
	row := tui.Session{Name: name, Label: "Reading notes", Killed: killedInTests}
	stage := func(t *testing.T, bring func() (restore.Brought, error)) {
		t.Helper()
		saveIndex(t, isolateStateDir(t), sessionindex.Entry{Name: name, Label: "Reading notes", CreatedAt: savedBeforeBoot})
		killEntryAt(t, name, killedInTests)
		withFuncSeam(t, &bringBackFunc, func(context.Context, string) (restore.Brought, error) {
			t.Error("it was brought back as an asleep session is, which a killed one never is")
			return restore.NoLongerKept, nil
		})
		withFuncSeam(t, &bringBackKilledFunc, func(_ context.Context, got string) (restore.Brought, error) {
			if got != name {
				t.Errorf("brought back %s, want %s", got, name)
			}
			return bring()
		})
	}
	reopen := func(t *testing.T) {
		t.Helper()
		if _, err := sessionindex.Update(os.Getenv("PORTAL_STATE_DIR"), "tui", func(idx *sessionindex.Index) error {
			k, _ := idx.LookupKilled(name)
			idx.Reopen(k)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	refused := errors.New("its disk, Backup, isn't connected")

	for _, tc := range []struct {
		name  string
		bring func(t *testing.T) (restore.Brought, error)
		want  string
	}{
		{"as it is opened", func(*testing.T) (restore.Brought, error) { return restore.BroughtBack, nil }, ""},
		{"found running by then", func(*testing.T) (restore.Brought, error) { return restore.AlreadyLive, nil }, ""},
		{"deleted by then", func(*testing.T) (restore.Brought, error) { return restore.NoLongerKept, nil }, "No session found: Reading notes"},
		{"that can't be yet", func(*testing.T) (restore.Brought, error) { return 0, refused }, "Couldn't bring back Reading notes: its disk, Backup, isn't connected. It's still under Killed."},
		{"that couldn't be made", func(t *testing.T) (restore.Brought, error) { reopen(t); return 0, refused }, "Couldn't bring back Reading notes: its disk, Backup, isn't connected. It's asleep now."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stage(t, func() (restore.Brought, error) { return tc.bring(t) })
			_, err := pickerRestorer{ctx: t.Context()}.BringBack(row)
			if got := errorText(err); got != tc.want {
				t.Errorf("BringBack = %q, want %q", got, tc.want)
			}
		})
	}
}

var killedInTests = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// A session being killed is marked asleep until it is known to have ended. Whoever
// finds it so waits for the kill, or it would be back.
func TestBringBack_WaitsForAKillUnderWay(t *testing.T) {
	const name = "notes"
	stage := func(t *testing.T) (*backendtest.Fake, string) {
		t.Helper()
		fake := backendtest.New()
		withBackendDeps(t, BackendDeps{Backend: fake})
		withFuncSeam(t, &bootstrapExe, func() (string, error) { return keptExe, nil })
		dir := isolateStateDir(t)
		saveIndex(t, dir, sessionindex.Entry{
			Name: name, Dir: t.TempDir(), CreatedAt: joinCreated, PID: 7, Owed: true,
			Asleep: sessionindex.Asleep{At: joinCreated, By: sessionindex.AsleepBySnooze},
		})
		if err := state.Snoozing.Set(dir, name); err != nil {
			t.Fatal(err)
		}
		return fake, dir
	}

	t.Run("and finds no session", func(t *testing.T) {
		fake, dir := stage(t)
		release, err := runnerreg.New(dir).LockTake(t.Context(), name, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		type outcome struct {
			brought restore.Brought
			err     error
		}
		opened := make(chan outcome, 1)
		go func() {
			brought, err := bringBack(t.Context(), name)
			opened <- outcome{brought, err}
		}()
		select {
		case got := <-opened:
			t.Fatalf("brought back %+v with the kill under way", got)
		case <-time.After(100 * time.Millisecond):
		}
		killEntry(t, name)
		release()

		if got := <-opened; got.err != nil || got.brought != restore.NoLongerKept {
			t.Errorf("bringBack = %+v, want it kept no longer", got)
		}
		if made := fake.CallsTo(backendtest.OpCreate); len(made) != 0 {
			t.Errorf("made %+v, want no session", made)
		}
	})

	t.Run("one begun as bootstrap.lock is waited for too, with that let go", func(t *testing.T) {
		fake, dir := stage(t)
		if _, err := state.Snoozing.Clear(dir, name); err != nil {
			t.Fatal(err)
		}
		var holding atomic.Bool
		taken := 0
		withFuncSeam(t, &holdBootstrapLock, func(context.Context, string) (func(), error) {
			holding.Store(true)
			if taken++; taken == 1 {
				if err := state.Snoozing.Set(dir, name); err != nil {
					t.Fatal(err)
				}
				release, err := runnerreg.New(dir).LockTake(t.Context(), name, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				time.AfterFunc(100*time.Millisecond, func() {
					if holding.Load() {
						t.Error("bootstrap.lock is held as the kill is waited for")
					}
					killEntry(t, name)
					release()
				})
			}
			return func() { holding.Store(false) }, nil
		})

		brought, err := bringBack(t.Context(), name)

		if err != nil || brought != restore.NoLongerKept || taken != 2 {
			t.Errorf("bringBack = %v, %v, bootstrap.lock taken %d times; want it kept no longer, judged under the lock again", brought, err, taken)
		}
		if made := fake.CallsTo(backendtest.OpCreate); len(made) != 0 {
			t.Errorf("made %+v, want no session", made)
		}
	})

	t.Run("but for none one that died left its flag behind, which goes", func(t *testing.T) {
		fake, dir := stage(t)
		if brought, err := bringBack(t.Context(), name); brought != restore.BroughtBack || err != nil {
			t.Errorf("bringBack = %v, %v; want it brought back", brought, err)
		}
		if made := fake.CallsTo(backendtest.OpCreate); len(made) != 1 {
			t.Errorf("made %+v, want the session", made)
		}
		if state.Snoozing.Raised(dir, name) {
			t.Error("the flag is up over the session made since")
		}
	})
}
