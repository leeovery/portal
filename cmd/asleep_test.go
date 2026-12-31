package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// stageAsleep stages api running, and beside it notes, saved before the boot,
// and figures, owed a restore since, both asleep. ended is saved too, its
// session closed while the saver ran, so it is nowhere.
func stageAsleep(t *testing.T) (fake *backendtest.Fake, dir string) {
	t.Helper()
	fake = backendtest.New(backend.Session{Name: "api", Dir: "/work/api", Created: joinCreated})
	dir = stageList(t, fake, false)
	thisBoot := testBoot.Add(time.Hour)
	saveIndex(t, dir,
		sessionindex.Entry{Name: "notes", Dir: "/work/notes", Cwd: "/work/notes/drafts", CreatedAt: savedBeforeBoot},
		sessionindex.Entry{Name: "api", CreatedAt: joinCreated},
		sessionindex.Entry{Name: "figures", Label: "Quarterly figures", Cwd: "/work/figures", CreatedAt: thisBoot, Owed: true},
		sessionindex.Entry{Name: "ended", CreatedAt: thisBoot},
	)
	return fake, dir
}

func TestAsleepSessionsAreListedAfterTheRunningOnes(t *testing.T) {
	t.Run("portal list names them", func(t *testing.T) {
		stageAsleep(t)
		if got, want := runList(t), "api\nnotes\nfigures\n"; got != want {
			t.Errorf("list = %q, want %q", got, want)
		}
	})

	t.Run("portal list --long says so of each in its state", func(t *testing.T) {
		stageAsleep(t)
		want := "api    api    detached    /work/api" + neverOpened +
			"notes    notes    detached    /work/notes    asleep    2000-01-01T09:00:00Z    -    -\n" +
			"figures    Quarterly figures    detached    /work/figures    asleep    " + listTime(testBoot.Add(time.Hour)) + "    -    -\n"
		if got := runList(t, "--long"); got != want {
			t.Errorf("list --long =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("the picker shows them, marked", func(t *testing.T) {
		fake, _ := stageAsleep(t)

		got, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()

		want := []tui.Session{
			rowOf(tui.Session{Name: "api", Cwd: "/work/api", Created: joinCreated}),
			{Name: "notes", Dir: "/work/notes", Cwd: "/work/notes/drafts", Asleep: true, Doing: agents.Doing{Since: savedBeforeBoot}},
			{Name: "figures", Label: "Quarterly figures", Cwd: "/work/figures", Asleep: true, Doing: agents.Doing{Since: testBoot.Add(time.Hour)}},
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ListSessions =\n%+v, %v\nwant\n%+v", got, err, want)
		}
	})

	t.Run("completion offers them, a search's too", func(t *testing.T) {
		stageAsleep(t)

		names, _ := completeSessionNames("")
		if want := []string{"api", "notes", "figures"}; !slices.Equal(names, want) {
			t.Errorf("names = %q, want %q", names, want)
		}
		if terms, _ := completeSearchTerm("/fi"); !slices.Equal(terms, []string{"/figures"}) {
			t.Errorf("search terms = %q, want /figures", terms)
		}
	})
}

func TestSearchDecision_NamesAnAsleepMatchWakingNothing(t *testing.T) {
	withFuncSeam(t, &bringBackFunc, func(_ context.Context, name string) (restore.Brought, error) {
		t.Errorf("%s was brought back, want it left to the route the search takes", name)
		return 0, nil
	})
	for term, want := range map[string]string{"quarterly": "figures", "es": ""} {
		fake, _ := stageAsleep(t)
		match, err := searchDecision(t.Context(), fake, term)()
		if match.Name != want || match.Asleep != (want != "") || err != nil {
			t.Errorf("decision on %q = %+v, %v; want %q", term, match, err, want)
		}
	}
}

func TestWarmSearch_AsleepMatch(t *testing.T) {
	search := func(t *testing.T, brought restore.Brought, cause error) (attached string, asked []string, err error) {
		t.Helper()
		stageAsleep(t)
		withFuncSeam(t, &bringBackFunc, func(_ context.Context, name string) (restore.Brought, error) {
			asked = append(asked, name)
			return brought, cause
		})
		withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, name string) error { attached = name; return nil })
		withFuncSeam(t, &openTUIFunc, func(*cobra.Command, pickerLanding, []string) error {
			t.Error("the picker opened, want the one match answered on the command line")
			return nil
		})
		err = runSearchForm(searchCommand(t.Context()), "quarterly")
		return attached, asked, err
	}

	t.Run("it is brought back, then attached", func(t *testing.T) {
		attached, asked, err := search(t, restore.BroughtBack, nil)
		if attached != "figures" || !slices.Equal(asked, []string{"figures"}) || err != nil {
			t.Errorf("attached %q, %v, brought back %q; want figures brought back and attached", attached, err, asked)
		}
	})

	t.Run("one that can't be is said, and nothing is attached", func(t *testing.T) {
		attached, _, err := search(t, 0, errors.New("refused"))
		if want := "Couldn't bring back Quarterly figures: refused. It's still asleep."; attached != "" || err == nil || err.Error() != want {
			t.Errorf("attached %q, %v; want nothing, and %q", attached, err, want)
		}
	})
}

// Only a hand-edited sessions.json holds such a label: portal rename refuses
// the one and clears the other.
func TestAsleepSessionShowsNoLabelAHandEditLeftUnprintable(t *testing.T) {
	for what, label := range map[string]string{"an escape sequence": "figures\x1b]0;owned\a", "a blank": "  "} {
		stage := func(t *testing.T) *backendtest.Fake {
			t.Helper()
			fake, dir := stageAsleep(t)
			saveIndex(t, dir, sessionindex.Entry{Name: "figures", Label: label, Dir: "/work/figures", CreatedAt: savedBeforeBoot})
			return fake
		}

		t.Run(what+" is kept from portal list and the picker's row", func(t *testing.T) {
			fake := stage(t)
			if got := runList(t, "--long"); !strings.HasSuffix(got, "\nfigures    figures    detached    /work/figures    asleep    2000-01-01T09:00:00Z    -    -\n") {
				t.Errorf("list --long = %q, want figures by its name", got)
			}
			rows, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()
			if want := (tui.Session{Name: "figures", Dir: "/work/figures", Asleep: true, Doing: agents.Doing{Since: savedBeforeBoot}}); err != nil || rows[len(rows)-1] != want {
				t.Errorf("rows = %+v, %v; want figures with no label", rows, err)
			}
		})

		t.Run(what+" is kept from the line saying it couldn't be brought back", func(t *testing.T) {
			stage(t)
			withFuncSeam(t, &bringBackFunc, func(context.Context, string) (restore.Brought, error) { return 0, errors.New("refused") })
			err := openKept(searchCommand(t.Context()), "figures", nil)
			if want := "Couldn't bring back figures: refused. It's still asleep."; err == nil || err.Error() != want {
				t.Errorf("open = %v, want %q", err, want)
			}
		})
	}
}

func TestPickerRestorer(t *testing.T) {
	bring := func(t *testing.T, brought restore.Brought, cause error) error {
		t.Helper()
		withFuncSeam(t, &bringBackFunc, func(context.Context, string) (restore.Brought, error) { return brought, cause })
		_, err := pickerRestorer{ctx: t.Context()}.BringBack(tui.Session{Name: "figures", Label: "Quarterly figures", Asleep: true})
		return err
	}

	for name, brought := range map[string]restore.Brought{"made again": restore.BroughtBack, "found running": restore.AlreadyLive} {
		t.Run("one "+name+" is there to attach", func(t *testing.T) {
			if err := bring(t, brought, nil); err != nil {
				t.Errorf("BringBack = %v, want nil", err)
			}
		})
	}

	t.Run("one that can't be is told by its label, saying it is still asleep", func(t *testing.T) {
		cause := errors.New("refused")
		err := bring(t, 0, cause)
		if want := "Couldn't bring back Quarterly figures: refused. It's still asleep."; err == nil || err.Error() != want || !errors.Is(err, cause) {
			t.Errorf("BringBack = %v, want %q carrying the cause", err, want)
		}
	})

	t.Run("one deleted meanwhile is no session, never still asleep", func(t *testing.T) {
		if err := bring(t, restore.NoLongerKept, nil); err == nil || err.Error() != "No session found: Quarterly figures" {
			t.Errorf("BringBack = %v, want No session found: Quarterly figures", err)
		}
	})
}

func TestOpenPresence_AsleepSession(t *testing.T) {
	fake, _ := stageAsleep(t)
	fake.StopAnswering("api")
	presence := openPresence(t.Context(), func(name string) spawn.Presence {
		if name == "api" {
			return spawn.NotAnswering
		}
		return spawn.Gone
	})

	for name, want := range map[string]spawn.Presence{
		"notes": spawn.Present,
		"ended": spawn.Gone,
		"api":   spawn.NotAnswering,
	} {
		if got := presence(name); got != want {
			t.Errorf("presence of %s = %v, want %v", name, got, want)
		}
	}
}

func TestPickerKeysOnAnAsleepSession(t *testing.T) {
	t.Run("k keeps it with the killed, hook and files too", func(t *testing.T) {
		fake, dir := stageAsleep(t)
		stageKept(t, dir, "notes")
		store, _ := stageHooks(t, "notes")

		if err := (pickerKiller{ctx: t.Context(), b: fake}).KillSession(tui.Session{Name: "notes", Asleep: true}, false); err != nil {
			t.Fatalf("KillSession: %v", err)
		}

		assertKeptKilled(t, dir, "notes")
		assertKept(t, dir, store, "notes", []string{"scrollback", "screen", "hook"})
	})

	t.Run("r labels it, leaving it asleep", func(t *testing.T) {
		fake, dir := stageAsleep(t)

		if err := (pickerLabeller{ctx: t.Context(), b: fake}).SetLabel("notes", "Reading notes"); err != nil {
			t.Fatalf("SetLabel: %v", err)
		}

		if e := entryOf(t, dir, "notes"); e.Label != "Reading notes" || !e.CreatedAt.Equal(savedBeforeBoot) {
			t.Errorf("entry = %+v, want it labelled and otherwise as saved", e)
		}
		if kept, err := (keptSessions{ctx: t.Context()}).IsKept("notes"); !kept || err != nil {
			t.Errorf("IsKept(notes) = %v, %v; want it still asleep", kept, err)
		}
	})

	t.Run("r with no text gives it back its name", func(t *testing.T) {
		fake, dir := stageAsleep(t)

		if err := (pickerLabeller{ctx: t.Context(), b: fake}).SetLabel("figures", ""); err != nil {
			t.Fatalf("SetLabel: %v", err)
		}

		if e := entryOf(t, dir, "figures"); e.Label != "" || !e.Owed {
			t.Errorf("entry = %+v, want it unlabelled and still owed", e)
		}
	})

	t.Run("r on one that ended for good is no session found", func(t *testing.T) {
		fake, dir := stageAsleep(t)

		err := pickerLabeller{ctx: t.Context(), b: fake}.SetLabel("ended", "anything")

		if err == nil || err.Error() != "No session found: ended" {
			t.Errorf("SetLabel = %v, want No session found: ended", err)
		}
		if e := entryOf(t, dir, "ended"); e.Label != "" {
			t.Errorf("entry = %+v, want it unlabelled", e)
		}
	})
}

// Two pickers can open the same asleep session at once: bootstrap.lock puts
// one behind the other, which finds it running.
func TestBringBack_TwoAtOnce(t *testing.T) {
	w := newKeptWorld(t)
	withBackendDeps(t, BackendDeps{Backend: envBackend{Fake: w.fake, env: attachEnv}})

	var wg sync.WaitGroup
	brought, errs := make([]restore.Brought, 2), make([]error, 2)
	for i := range brought {
		wg.Go(func() { brought[i], errs[i] = bringBack(t.Context(), "work") })
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("bringBack: %v", err)
	}
	if !slices.Contains(brought, restore.BroughtBack) || !slices.Contains(brought, restore.AlreadyLive) {
		t.Errorf("the two brought it back as %v, want one to make it and one to find it running", brought)
	}
	if creates := w.fake.CallsTo(backendtest.OpCreate); len(creates) != 1 {
		t.Errorf("Create calls = %+v, want one", creates)
	}
}

func TestListLong_WordsNoStateForARunningSession(t *testing.T) {
	stageList(t, backendtest.New(backend.Session{Name: "api"}), false)
	if got := runList(t, "--long"); strings.Contains(got, "asleep") {
		t.Errorf("list --long = %q, want no asleep", got)
	}
}
