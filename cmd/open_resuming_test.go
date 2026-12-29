package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/state"
	"github.com/spf13/cobra"
)

// talk is the word looked for in these tests.
const talk = "3f9c-11"

// resumingWorld is portal open over a Fake, with every session's resume command
// stored for real and none of its own opens reaching a terminal.
type resumingWorld struct {
	fake              *backendtest.Fake
	dir               string
	store             *hooks.Store
	brought, attached []string
	becomes           restore.Brought
}

func newResumingWorld(t *testing.T) *resumingWorld {
	t.Helper()
	w := &resumingWorld{fake: backendtest.New(), dir: isolateStateDir(t), becomes: restore.BroughtBack}
	w.store = hooks.NewStore(seedHooksFile(t, `{}`))
	withBootstrapDeps(t, BootstrapDeps{})
	withBackendDeps(t, BackendDeps{Backend: w.fake})
	withOpenDeps(t, OpenDeps{Zoxide: &testZoxideQuerier{err: resolver.ErrNoMatch}, AliasLookup: &testAliasLookup{}, DirValidator: &testDirValidator{}})
	withFuncSeam(t, &readProcess, func(int) (proctable.Process, error) { return proctable.Process{}, proctable.ErrGone })
	withFuncSeam(t, &bringBackFunc, func(_ context.Context, name string) (restore.Brought, error) {
		w.brought = append(w.brought, name)
		return w.becomes, nil
	})
	withFuncSeam(t, &openSessionFunc, func(_ *cobra.Command, name string) error {
		w.attached = append(w.attached, name)
		return nil
	})
	withFuncSeam(t, &openPathFunc, func(_ *cobra.Command, dir string, _ []string) error {
		t.Errorf("made a session in %s, want none ever made", dir)
		return nil
	})
	withFuncSeam(t, &openTUIFunc, func(*cobra.Command, pickerLanding, []string) error {
		t.Error("the picker opened")
		return nil
	})
	return w
}

func (w *resumingWorld) hook(t *testing.T, name, command string, owner *hooks.Owner) {
	t.Helper()
	if err := w.store.Set(name, hooks.EventOnResume, hooks.Registration{Command: command, Owner: owner}, hooks.ViaCLI); err != nil {
		t.Fatal(err)
	}
}

// running adds a session made at created, whose resume command has talk in it.
func (w *resumingWorld) running(t *testing.T, name string, created time.Time) {
	t.Helper()
	w.fake.Add(backend.Session{Name: name, Created: created})
	w.hook(t, name, "agent --resume '"+talk+"'", nil)
}

// asleep saves sessions, each put to sleep an hour after the one before it.
func (w *resumingWorld) asleep(t *testing.T, names ...string) {
	t.Helper()
	var entries []sessionindex.Entry
	for i, name := range names {
		entries = append(entries, sessionindex.Entry{Name: name, CreatedAt: savedBeforeBoot.Add(time.Duration(i) * time.Hour)})
		w.hook(t, name, "agent --resume "+talk, nil)
	}
	saveIndex(t, w.dir, entries...)
}

func (w *resumingWorld) open(t *testing.T, args ...string) error {
	t.Helper()
	withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal", "open"}, args...) })
	return runOpen(args...)
}

func (w *resumingWorld) assertOpened(t *testing.T, err error, attached string, brought ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !slices.Equal(w.attached, []string{attached}) || !slices.Equal(w.brought, brought) {
		t.Errorf("attached %q, brought back %q; want %s attached, %q brought back", w.attached, w.brought, attached, brought)
	}
}

func (w *resumingWorld) assertMissed(t *testing.T, err error) {
	t.Helper()
	const want = "No session found whose resume command has the word " + talk
	if err == nil || err.Error() != want {
		t.Errorf("open = %v, want %q", err, want)
	}
	if _, usage := errors.AsType[*UsageError](err); usage {
		t.Error("a miss is a usage error, want exit 1")
	}
	if len(w.attached) != 0 || len(w.brought) != 0 {
		t.Errorf("attached %q, brought back %q; want nothing", w.attached, w.brought)
	}
}

func TestOpenResuming_OpensTheSessionWhoseCommandHasTheWord(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.fake.Add(backend.Session{Name: "docs", Created: joinCreated})
		w.assertOpened(t, w.open(t, "--resuming", talk), "api")
	})

	t.Run("asleep, brought back first", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "notes")
		w.assertOpened(t, w.open(t, "--resuming="+talk), "notes", "notes")
	})

	t.Run("not answering, for the attach to say", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.fake.StopAnswering("api")
		w.assertOpened(t, w.open(t, "--resuming", talk), "api")
	})
}

func TestOpenResuming_OfSeveral(t *testing.T) {
	t.Run("a running one comes before one asleep", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "notes")
		w.running(t, "api", savedBeforeBoot.Add(-time.Hour))
		w.assertOpened(t, w.open(t, "--resuming", talk), "api")
	})

	t.Run("then the running one last used", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "a-later-made", joinCreated.Add(time.Hour))
		w.running(t, "b-looked-at", joinCreated)
		if err := state.Look(w.dir, "b-looked-at"); err != nil {
			t.Fatal(err)
		}
		w.assertOpened(t, w.open(t, "--resuming", talk), "b-looked-at")
	})

	t.Run("then the one asleep last used", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "a-first", "b-last")
		w.assertOpened(t, w.open(t, "--resuming", talk), "b-last", "b-last")
	})
}

func TestOpenResuming_AProgramThatHasEnded(t *testing.T) {
	// readProcess finds no process, so every owner has gone.
	gone := hooks.Process{PID: 7120, Started: joinCreated.Add(time.Minute)}
	owner := &hooks.Owner{Nearest: gone, Outermost: gone}

	t.Run("its running session is none", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.hook(t, "api", "agent --resume "+talk, owner)
		w.assertMissed(t, w.open(t, "--resuming", talk))
	})

	t.Run("nor is one whose command was kept, its program having ended with others", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.hook(t, "api", "agent --resume "+talk, &hooks.Owner{Nearest: gone, Outermost: gone, Kept: true})
		w.assertMissed(t, w.open(t, "--resuming", talk))
	})

	t.Run("one that can't be told of is one", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.hook(t, "api", "agent --resume "+talk, owner)
		withFuncSeam(t, &readProcess, func(int) (proctable.Process, error) { return proctable.Process{}, errors.New("refused") })
		w.assertOpened(t, w.open(t, "--resuming", talk), "api")
	})

	t.Run("one asleep is one, its program gone with it", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "notes")
		w.hook(t, "notes", "agent --resume "+talk, owner)
		w.assertOpened(t, w.open(t, "--resuming", talk), "notes", "notes")
	})
}

func TestOpenResuming_AMiss(t *testing.T) {
	t.Run("no command has it", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.hook(t, "api", "agent --resume "+talk+"2", nil)
		w.assertMissed(t, w.open(t, "--resuming", talk))
	})

	t.Run("no hooks.json", func(t *testing.T) {
		w := newResumingWorld(t)
		t.Setenv("PORTAL_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
		w.assertMissed(t, w.open(t, "--resuming", talk))
	})

	t.Run("only one of Portal's own, or of no session at all, has it", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "_portal-saver", joinCreated)
		w.hook(t, "gone", "agent --resume "+talk, nil)
		w.assertMissed(t, w.open(t, "--resuming", talk))
	})

	t.Run("one killed since it was found asleep", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "notes")
		w.becomes = restore.NoLongerKept
		err := w.open(t, "--resuming", talk)
		w.brought = nil
		w.assertMissed(t, err)
	})
}

func TestOpenResuming_WhatCannotBeReadIsNeverNone(t *testing.T) {
	assertUnread := func(t *testing.T, w *resumingWorld, want string) {
		t.Helper()
		for _, args := range [][]string{{"--resuming", talk}, {"--resuming", talk, "--resuming", "other"}} {
			err := w.open(t, args...)
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), talk) {
				t.Errorf("open %q = %v, want it saying %q, and no miss", args, err, want)
			}
		}
		if len(w.attached) != 0 {
			t.Errorf("attached %q, want nothing", w.attached)
		}
	}

	t.Run("hooks.json", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		if err := os.WriteFile(os.Getenv("PORTAL_HOOKS_FILE"), []byte("{oops"), 0o600); err != nil {
			t.Fatal(err)
		}
		assertUnread(t, w, "read the resume commands: ")
	})

	t.Run("the listing", func(t *testing.T) {
		w := newResumingWorld(t)
		w.running(t, "api", joinCreated)
		w.fake.Fail(backendtest.OpList, errors.New("zmx dir unreadable"))
		assertUnread(t, w, "zmx dir unreadable")
	})
}

// What -s refuses, it refuses.
func TestOpenResuming_RefusesWhatASessionPinDoes(t *testing.T) {
	t.Run("a command, bringing nothing back", func(t *testing.T) {
		w := newResumingWorld(t)
		w.asleep(t, "notes")
		if err := w.open(t, "--resuming", talk, "--", "make"); err == nil || err.Error() != commandAttachOnlyMessage {
			t.Errorf("open = %v, want the attach-only usage error", err)
		}
		if len(w.brought) != 0 {
			t.Errorf("brought back %q, want nothing", w.brought)
		}
	})

	for name, args := range map[string][]string{
		"alone":                  {"--resuming", ""},
		"beside a word":          {"--resuming", "", "--resuming", talk},
		"joined, as a script's":  {"--resuming="},
		"beside another's value": {"-s", "api", "--resuming="},
	} {
		t.Run("an empty word "+name, func(t *testing.T) {
			withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal", "open"}, args...) })
			executeOpenExpectingPreBootstrapUsage(t, "--resuming value must not be empty", args...)
		})
	}
}

func TestOpenResuming_AmongSeveralTargets(t *testing.T) {
	w := newResumingWorld(t)
	w.running(t, "api", joinCreated)
	w.fake.Add(backend.Session{Name: "docs", Created: joinCreated})
	var surfaces []spawn.Surface
	withFuncSeam(t, &runOpenBurstFunc, func(_ *cobra.Command, s []spawn.Surface, _ []resolver.QueryResult, _ []string) error {
		surfaces = s
		return nil
	})

	if err := w.open(t, "docs", "--resuming", talk); err != nil {
		t.Fatalf("open: %v", err)
	}
	assertSurfaces(t, surfaces, []spawn.Surface{{Kind: spawn.SurfaceAttach, Value: "docs"}, {Kind: spawn.SurfaceAttach, Value: "api"}})

	if err := w.open(t, "docs", "--resuming", "other"); err == nil || err.Error() != "nothing resolved for: 'other'" {
		t.Errorf("open = %v, want the miss named", err)
	}
}

// A resume command may hold a secret, and the word may be part of one.
func TestResumingWordIsKeptFromTheLog(t *testing.T) {
	w := newResumingWorld(t)
	sink := logtest.Install(t)
	for _, args := range [][]string{{"--resuming", talk}, {"docs", "--resuming", talk}} {
		err := w.open(t, args...)
		if err == nil || !strings.Contains(err.Error(), talk) {
			t.Errorf("open %q = %v, want the user told the word", args, err)
		}
		if logged := LoggedFailure(err); logged == nil || strings.Contains(logged.Error(), talk) {
			t.Errorf("LoggedFailure of %q = %v, want it without the word", args, logged)
		}
	}
	w.running(t, "api", joinCreated)
	if err := w.open(t, "--resuming", talk); err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, r := range sink.Records().Matching("resolve", "resolved") {
		if strings.Contains(r.AttrString(t, "target"), talk) {
			t.Error("a resolve line names the word")
		}
	}

	other := errors.New("zmx dir unreadable")
	if got := LoggedFailure(other); !errors.Is(got, other) {
		t.Errorf("LoggedFailure(%v) = %v, want it as it is", other, got)
	}
}

func TestStart_ASessionByItsResumeCommand(t *testing.T) {
	stage := func(t *testing.T, name string) *startWorld {
		w := newStartWorld(t)
		seedHooksFile(t, `{"`+name+`":{"on-resume":"agent --resume `+talk+`"}}`)
		return w
	}

	t.Run("running, it is left as it is", func(t *testing.T) {
		w := stage(t, "api-x7Kd9a")
		lines, err := w.start(t, "--resuming", talk)
		assertStarted(t, lines, err, "/work/api already running")
	})

	t.Run("asleep, it is brought back", func(t *testing.T) {
		w := stage(t, "night-Rf4TmZ")
		lines, err := w.start(t, "--resuming", talk)
		assertStarted(t, lines, err, w.proj+" brought back")
	})

	t.Run("a miss is kept from the log", func(t *testing.T) {
		w := newStartWorld(t)
		_, err := w.start(t, "--resuming", talk)
		if logged := LoggedFailure(err); logged == nil || strings.Contains(logged.Error(), talk) {
			t.Errorf("LoggedFailure(%v) = %v, want it without the word", err, logged)
		}
	})
}

func TestResuming_CompletesNoFileNames(t *testing.T) {
	for _, c := range []*cobra.Command{openCmd, startCmd} {
		complete, ok := c.GetFlagCompletionFunc(resumingFlag)
		if !ok {
			t.Fatalf("%s --%s has no completion, so the shell offers files", c.Name(), resumingFlag)
		}
		if words, directive := complete(c, nil, ""); len(words) != 0 || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%s --%s completes %q, %v; want nothing", c.Name(), resumingFlag, words, directive)
		}
	}
}
