package hooks_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/resumemode"
)

var ownerStarted = time.Date(2026, 12, 25, 9, 0, 0, 123456000, time.UTC)

// ownedBy is a registration of command by a program of pid, under a wrapper.
func ownedBy(command string, pid int) hooks.Registration {
	return hooks.Registration{Command: command, Owner: &hooks.Owner{
		Nearest:   hooks.Process{PID: pid, Started: ownerStarted},
		Outermost: hooks.Process{PID: pid - 1, Started: ownerStarted.Add(-time.Second)},
		Depth:     2,
	}}
}

func set(t *testing.T, store *hooks.Store, key string, r hooks.Registration) {
	t.Helper()
	if err := store.Set(key, hooks.EventOnResume, r, hooks.ViaCLI); err != nil {
		t.Fatalf("Set(%s) = %v", key, err)
	}
}

func loaded(t *testing.T, store *hooks.Store, key string) hooks.Registration {
	t.Helper()
	h, err := store.Load(hooks.ViaInternal)
	if err != nil {
		t.Fatal(err)
	}
	return h[key][hooks.EventOnResume.String()]
}

func TestRegistrationOwner(t *testing.T) {
	const stored = `{"command":"agent --resume 1","owner":{"nearest":{"pid":42,"started":"2026-12-25T09:00:00.123456Z"},` +
		`"outermost":{"pid":41,"started":"2026-12-25T08:59:59.123456Z"},"depth":2}}`

	t.Run("it is stored beside the command, and read back", func(t *testing.T) {
		store, path := hookstest.StageStore(t, hookstest.Staging{})
		want := ownedBy("agent --resume 1", 42)

		set(t, store, hookstest.LiveSeedA, want)

		if got := string(storedValue(t, path, hookstest.LiveSeedA, "on-resume")); got != stored {
			t.Errorf("stored = %s, want %s", got, stored)
		}
		got := loaded(t, store, hookstest.LiveSeedA)
		if got.Command != want.Command || got.Owner == nil || !got.Owner.Nearest.Same(want.Owner.Nearest) ||
			!got.Owner.Outermost.Same(want.Owner.Outermost) || got.Owner.Depth != 2 || got.Owner.Kept {
			t.Errorf("read back = %+v (%+v), want %+v (%+v)", got, got.Owner, want, want.Owner)
		}
	})

	t.Run("it stands beside a mode", func(t *testing.T) {
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		r := ownedBy("agent --resume 1", 42)
		r.Resume = resumemode.Eager
		set(t, store, hookstest.LiveSeedA, r)
		if got := loaded(t, store, hookstest.LiveSeedA); got.Resume != resumemode.Eager || got.Owner == nil {
			t.Errorf("read back = %+v, want both", got)
		}
	})

	t.Run("one that doesn't name both its processes is none", func(t *testing.T) {
		const at = `"started":"2026-12-25T09:00:00Z"`
		for name, owner := range map[string]string{
			"not an object":        `"agent"`,
			"no outermost":         `{"nearest":{"pid":42,` + at + `},"depth":1}`,
			"no nearest":           `{"outermost":{"pid":42,` + at + `},"depth":1}`,
			"no start":             `{"nearest":{"pid":42},"outermost":{"pid":42,` + at + `}}`,
			"a start of no format": `{"nearest":{"pid":42,"started":"nine"},"outermost":{"pid":42,` + at + `}}`,
			"no pid":               `{"nearest":{` + at + `},"outermost":{"pid":42,` + at + `}}`,
		} {
			t.Run(name, func(t *testing.T) {
				store, _ := hookstest.StageStore(t, hookstest.Staging{
					Seed: fmt.Sprintf(`{%q:{"on-resume":{"command":"agent --resume 1","owner":%s}}}`, hookstest.LiveSeedA, owner),
				})
				if got := loaded(t, store, hookstest.LiveSeedA); got.Command != "agent --resume 1" || got.Owner != nil {
					t.Errorf("read = %+v (%+v), want the command with no owner", got, got.Owner)
				}
			})
		}
	})
}

func TestSetOfAnOwnedRegistration(t *testing.T) {
	for _, tt := range []struct {
		name   string
		next   hooks.Registration
		wantOp string
		level  slog.Level
	}{
		{"the same writes nothing", ownedBy("agent --resume 1", 42), "set-noop", slog.LevelDebug},
		{"the same command of another process changes its owner alone", ownedBy("agent --resume 1", 52), "set-owner", slog.LevelInfo},
		{"another command of the same process changes the command", ownedBy("agent --resume 2", 42), "modify", slog.LevelInfo},
		{"the same command set by hand takes the owner off", hooks.Registration{Command: "agent --resume 1"}, "set-owner", slog.LevelInfo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store, path := hookstest.StageStore(t, hookstest.Staging{})
			set(t, store, hookstest.LiveSeedA, ownedBy("agent --resume 1", 42))
			before := readFileBytes(t, path)
			sink := logtest.Install(t)

			set(t, store, hookstest.LiveSeedA, tt.next)

			sink.Records().Matching("hooks", tt.wantOp).AtExactLevel(tt.level).Only(t, tt.wantOp)
			if unchanged := bytes.Equal(readFileBytes(t, path), before); unchanged != (tt.wantOp == "set-noop") {
				t.Errorf("hooks.json unchanged = %v under %s", unchanged, tt.wantOp)
			}
			got := loaded(t, store, hookstest.LiveSeedA)
			if got.Command != tt.next.Command || (got.Owner == nil) != (tt.next.Owner == nil) {
				t.Errorf("stored = %+v, want %+v", got, tt.next)
			}
		})
	}
}

// Both change an entry only while it is the one judged: a program registered
// since keeps its command, the same command or another.
func TestTheRoutesOfAProgramGone(t *testing.T) {
	a, b, c := hookstest.LiveSeedA, hookstest.LiveSeedB, hookstest.LiveSeedC
	stage := func(t *testing.T) (*hooks.Store, map[string]hooks.Registration) {
		store, _ := hookstest.StageStore(t, hookstest.Staging{})
		shown := map[string]hooks.Registration{
			a: ownedBy("agent --resume a", 42),
			b: ownedBy("agent --resume b", 52),
			c: ownedBy("agent --resume c", 62),
		}
		for key, r := range shown {
			set(t, store, key, r)
		}
		set(t, store, b, ownedBy("agent --resume b", 53))
		set(t, store, c, ownedBy("agent --resume again", 62))
		return store, shown
	}

	t.Run("RemoveLeft removes it, its command in the log", func(t *testing.T) {
		store, shown := stage(t)
		sink := logtest.Install(t)

		removed, err := store.RemoveLeft(hooks.EventOnResume, shown, hooks.ViaInternal)

		if err != nil || !slices.Equal(removed, []string{a}) {
			t.Errorf("RemoveLeft = %v, %v; want %s alone", removed, err, a)
		}
		if got := loaded(t, store, a); got.Command != "" {
			t.Errorf("%s = %+v, want it gone", a, got)
		}
		if loaded(t, store, b).Owner == nil || loaded(t, store, c).Command != "agent --resume again" {
			t.Error("a program registered since lost its command")
		}
		if got := sink.Records().Matching("hooks", "left").AtExactLevel(slog.LevelInfo).Only(t, "the removal").AttrString(t, "value"); got != "agent --resume a" {
			t.Errorf("value = %q, want the command removed", got)
		}
	})

	t.Run("Keep marks its owner, its command kept", func(t *testing.T) {
		store, shown := stage(t)

		kept, err := store.Keep(hooks.EventOnResume, shown, hooks.ViaInternal)

		if err != nil || !slices.Equal(kept, []string{a}) {
			t.Errorf("Keep = %v, %v; want %s alone", kept, err, a)
		}
		if got := loaded(t, store, a); got.Command != "agent --resume a" || got.Owner == nil || !got.Owner.Kept || !got.Owner.Nearest.Same(shown[a].Owner.Nearest) {
			t.Errorf("%s = %+v (%+v), want it with its owner kept", a, got, got.Owner)
		}
		for _, key := range []string{b, c} {
			if loaded(t, store, key).Owner.Kept {
				t.Errorf("%s was marked, want a program registered since left alone", key)
			}
		}
	})

	t.Run("with nothing to change neither touches the file", func(t *testing.T) {
		store, path := hookstest.StageStore(t, hookstest.Staging{SidecarAbsent: true})
		for name, route := range map[string]func(hooks.Event, map[string]hooks.Registration, hooks.Via) ([]string, error){"RemoveLeft": store.RemoveLeft, "Keep": store.Keep} {
			if changed, err := route(hooks.EventOnResume, nil, hooks.ViaInternal); err != nil || len(changed) != 0 {
				t.Errorf("%s = %v, %v; want nothing", name, changed, err)
			}
		}
		if _, err := os.Stat(hookstest.SidecarPath(path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat the sidecar = %v, want none made", err)
		}
	})
}
