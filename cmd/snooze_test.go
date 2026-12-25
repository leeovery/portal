package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/tui"
)

const snoozedScreen = "$ make build\r\ndone\r\n"

// stageSnoozable stages api running, saved with a label and a resume command,
// beside blog, as a surface that can snooze it finds it.
func stageSnoozable(t *testing.T) (fake *backendtest.Fake, dir string) {
	t.Helper()
	live := backend.Session{Name: "api-x7Kd9a", Dir: "/work/api", Created: joinCreated, PID: 4242}
	fake, _ = stageAttach(t, "blog-c3d4")
	fake.Add(live)
	fake.SetHistory(live.Name, []byte(snoozedScreen))
	fake.SetWorkDir(live.Name, "/work/api/worktree")
	dir = isolateStateDir(t)
	saveIndex(t, dir, sessionindex.Entry{Name: live.Name, Label: "api work", CreatedAt: live.Created, PID: live.PID})
	seedHooksFile(t, `{"api-x7Kd9a":{"on-resume":"claude --resume 41"}}`)
	return fake, dir
}

func snoozable(fake *backendtest.Fake) (*pickerSnoozer, tui.Session) {
	return &pickerSnoozer{ctx: context.Background(), b: fake}, tui.Session{Name: "api-x7Kd9a", Label: "api work"}
}

// assertSnoozed holds api ended and asleep, with all it goes back to.
func assertSnoozed(t *testing.T, fake *backendtest.Fake, dir string) {
	t.Helper()
	if _, running := fake.Held("api-x7Kd9a"); running {
		t.Error("the session runs still, want it ended")
	}
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Lookup("api-x7Kd9a")
	if !e.Owed || !e.Snoozed() || e.Label != "api work" || e.Cwd != "/work/api/worktree" {
		t.Errorf("entry = %+v, want it snoozed, keeping its label, to come back where its work ran", e)
	}
	if saved, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(e.ScrollbackFile))); err != nil || string(saved) != snoozedScreen {
		t.Errorf("its scrollback = %q, %v; want the last it showed", saved, err)
	}
	store, err := loadHookStore()
	if err != nil {
		t.Fatal(err)
	}
	if hook, err := store.LookupOnResume("api-x7Kd9a", hooks.ViaInternal); err != nil || hook.Command != "claude --resume 41" {
		t.Errorf("its resume command = %+v, %v; want it kept", hook, err)
	}
}

func TestPickerSnoozer(t *testing.T) {
	t.Run("it puts the session to sleep", func(t *testing.T) {
		fake, dir := stageSnoozable(t)
		z, s := snoozable(fake)
		if err := z.Snooze(s)(); err != nil {
			t.Fatalf("Snooze: %v", err)
		}
		assertSnoozed(t, fake, dir)
	})

	t.Run("no agent is known to be working, so none is asked about", func(t *testing.T) {
		z, s := snoozable(backendtest.New())
		if z.Working(s) {
			t.Error("Working = true, want false until something hears the agents")
		}
	})

	t.Run("one that fails is told by its label, and logged", func(t *testing.T) {
		sink := logtest.Install(t)
		fake, _ := stageSnoozable(t)
		fake.StopAnswering("api-x7Kd9a")
		z, s := snoozable(fake)

		err := z.Snooze(s)()

		if want := "Couldn't snooze api work: it isn't answering. It's still running."; err == nil || err.Error() != want {
			t.Errorf("Snooze = %v, want %q", err, want)
		}
		sink.Records().Matching("sessions", "snooze failed").AtExactLevel(slog.LevelWarn).Only(t, "the failure")
	})

	// Until its attach leads it, an open of the session holds the take lock.
	t.Run("it waits for an open under way", func(t *testing.T) {
		fake, dir := stageSnoozable(t)
		release, err := runnerreg.New(dir).LockTake(t.Context(), "api-x7Kd9a", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		z, s := snoozable(fake)
		result := z.Snooze(s)

		time.Sleep(50 * time.Millisecond)
		if _, running := fake.Held("api-x7Kd9a"); !running {
			t.Error("the session was ended under an open, whose attach would have made a new one of its name")
		}
		release()

		if err := result(); err != nil {
			t.Fatalf("Snooze: %v", err)
		}
		assertSnoozed(t, fake, dir)
	})
}

func TestNotSnoozed_Words(t *testing.T) {
	const running = " It's still running."
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a session that doesn't answer":   {fmt.Errorf("read: %w", backend.ErrTimeout), "Couldn't snooze api work: it isn't answering." + running},
		"a kill never sent":               {fmt.Errorf("%w: %w", backend.ErrKillUnsent, backend.ErrTimeout), "Couldn't snooze api work: it isn't answering." + running},
		"a kill never confirmed":          {fmt.Errorf("%w: %w", snooze.ErrUnconfirmed, backend.ErrTimeout), "api work hasn't ended yet, and may still go to sleep."},
		"a session being opened":          {fmt.Errorf("%w: timed out", errBeingOpened), "Couldn't snooze api work: another terminal is opening it." + running},
		"a session not saved":             {snooze.ErrUnsaved, "Couldn't snooze api work: Portal hasn't saved it yet." + running},
		"anything else":                   {errors.New("disk full"), "Couldn't snooze api work: disk full." + running},
		"a session killed meanwhile":      {snooze.ErrKilled, "Couldn't snooze api work: it was killed meanwhile."},
		"a session gone before it began":  {backend.ErrNoSuchSession, "No session found: api-x7Kd9a"},
		"a session held under other case": {&backend.HeldAsError{Held: "API-x7Kd9a"}, "No session found: api-x7Kd9a; did you mean API-x7Kd9a?"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := notSnoozed(tui.Session{Name: "api-x7Kd9a", Label: "api work"}, tc.err).Error(); got != tc.want {
				t.Errorf("shown as %q, want %q", got, tc.want)
			}
		})
	}
}

// slowEnding is the Fake, its Kill taking a moment.
type slowEnding struct{ *backendtest.Fake }

func (s slowEnding) Kill(ctx context.Context, name string) error {
	time.Sleep(50 * time.Millisecond)
	return s.Fake.Kill(ctx, name)
}

func TestPicker_SeesASnoozeThroughAsItCloses(t *testing.T) {
	fake, dir := stageSnoozable(t)
	stageRealPickers(t, fake, []pickerStep{typed('z'), typed('q')})

	if _, err := reopenPicker(contextCommand(), slowEnding{fake}, pickerLanding{}); err != nil {
		t.Fatalf("reopenPicker: %v", err)
	}

	assertSnoozed(t, fake, dir)
}

func TestAttach_SnoozeKey(t *testing.T) {
	t.Run("it opens the picker to snooze the session, snoozing nothing itself", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(runResult{out: runner.Outcome{Switch: "blog-c3d4"}}, outcome(attachkeys.Snooze))
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.snoozes, []string{"blog-c3d4"}) || !slices.Equal(picker.kills, []string{""}) || !slices.Equal(picker.flashes, []string{""}) {
			t.Errorf("the picker opened to snooze %q, kill %q, flashing %q; want one snooze of the session switched to", picker.snoozes, picker.kills, picker.flashes)
		}
		if kills := fake.CallsTo(backendtest.OpKill); len(kills) != 0 {
			t.Errorf("Kill calls = %+v, want none before the picker's", kills)
		}
	})

	t.Run("one the runner refused, unsure of the session, opens the picker on why, snoozing nothing", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		refused := fmt.Errorf("snooze refused: %w", runner.ErrUnconfirmed)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Snooze, Err: refused}})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.flashes, []string{refused.Error()}) || !slices.Equal(picker.snoozes, []string{""}) {
			t.Errorf("the picker opened flashing %q, to snooze %q; want why alone", picker.flashes, picker.snoozes)
		}
	})

	t.Run("the picker puts it to sleep", func(t *testing.T) {
		fake, dir := stageSnoozable(t)
		pickers := stageRealPickers(t, fake, []pickerStep{typed('q')})

		if _, err := reopenPicker(contextCommand(), fake, pickerLanding{snooze: "api-x7Kd9a"}); err != nil {
			t.Fatalf("reopenPicker: %v", err)
		}

		assertSnoozed(t, fake, dir)
		if strings.Contains(pickers.opened[0], "Snooze session?") {
			t.Errorf("the picker asked first:\n%s", pickers.opened[0])
		}
	})
}

// A session snoozed is one more asleep: the picker's own list says so, and
// opening it brings it back.
func TestSnoozedSessionIsListedAsleep(t *testing.T) {
	fake, _ := stageSnoozable(t)
	z, s := snoozable(fake)
	if err := z.Snooze(s)(); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	listed, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()

	if err != nil || !slices.ContainsFunc(listed, func(s tui.Session) bool { return s.Name == "api-x7Kd9a" && s.Asleep }) {
		t.Errorf("listed %+v, %v; want api asleep", listed, err)
	}
	if kept, err := (keptSessions{ctx: t.Context()}).IsKept("api-x7Kd9a"); err != nil || !kept {
		t.Errorf("IsKept = %v, %v; want it there to open", kept, err)
	}
}
