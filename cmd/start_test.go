package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/runnertoken"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// startWorld is portal start over a Fake: api runs, night sleeps, and the alias
// proj points at the folder proj.
type startWorld struct {
	fake *backendtest.Fake
	rec  *attachRecorder
	dir  string
	proj string

	mu     sync.Mutex
	unseen []runner.Unseen
	// attend answers each unseen attach.
	attend func(runner.Unseen) (bool, error)
}

func newStartWorld(t *testing.T) *startWorld {
	t.Helper()
	w := &startWorld{proj: filepath.Join(realTempDir(t), "proj")}
	w.fake, w.rec = stageAttach(t)
	w.dir = stageMint(t, w.fake, joinCreated)
	w.fake.Add(backend.Session{Name: "api-x7Kd9a", Dir: "/work/api", Created: joinCreated, PID: 42})
	if err := os.Mkdir(w.proj, 0o700); err != nil {
		t.Fatal(err)
	}
	saveIndex(t, w.dir, sessionindex.Entry{Name: "night-Rf4TmZ", Label: "night shift", Dir: w.proj, CreatedAt: savedBeforeBoot, PID: 43})
	seedHooksFile(t, `{}`)
	withOpenDeps(t, OpenDeps{
		AliasLookup:  &testAliasLookup{aliases: map[string]string{"proj": w.proj, "gone": "/work/gone"}},
		Zoxide:       &testZoxideQuerier{result: w.proj},
		DirValidator: &testDirValidator{existing: map[string]bool{w.proj: true}},
		Execer:       w.rec, Runner: w.rec.Run, Runners: &w.rec.runners,
	})
	withFuncSeam(t, &bootstrapExe, func() (string, error) { return keptExe, nil })
	withFuncSeam(t, &attachUnseenFunc, func(_ context.Context, u runner.Unseen) (bool, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.unseen = append(w.unseen, u)
		if w.attend != nil {
			return w.attend(u)
		}
		return true, nil
	})
	return w
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// start runs portal start, checking it never attached, took, looked at or ended
// anything, and returns its lines' columns.
func (w *startWorld) start(t *testing.T, args ...string) (lines [][]string, err error) {
	t.Helper()
	stdout, _, err := runRootCmd(t, append([]string{"start"}, args...)...)
	w.rec.assertNone(t)
	if len(w.rec.runners.takes) != 0 || len(w.rec.runners.switches) != 0 {
		t.Errorf("takes = %+v, switches = %+v; want none", w.rec.runners.takes, w.rec.runners.switches)
	}
	for _, op := range []backendtest.Op{backendtest.OpDetach, backendtest.OpKill, backendtest.OpAttachCommand} {
		if calls := w.fake.CallsTo(op); len(calls) != 0 {
			t.Errorf("%s calls = %+v, want none", op, calls)
		}
	}
	for line := range strings.Lines(stdout.String()) {
		columns := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(columns) != 3 {
			t.Fatalf("line %q has %d columns, want 3", line, len(columns))
		}
		if at, _ := state.LookedAt(w.dir, columns[0]); !at.IsZero() {
			t.Errorf("%s was looked at, want no look recorded: nobody opened it", columns[0])
		}
		lines = append(lines, columns)
	}
	return lines, err
}

func (w *startWorld) created() []backendtest.Call { return w.fake.CallsTo(backendtest.OpCreate) }

// attended is each session an unseen terminal was attached to.
func (w *startWorld) attended() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var names []string
	for _, u := range w.unseen {
		names = append(names, u.Session)
	}
	slices.Sort(names)
	return names
}

// assertStarted checks lines are of these folders and what was done, each naming
// a session.
func assertStarted(t *testing.T, lines [][]string, err error, want ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	var got []string
	for _, line := range lines {
		if line[0] == "" {
			t.Errorf("line %q names no session", line)
		}
		got = append(got, line[1]+" "+line[2])
	}
	if !slices.Equal(got, want) {
		t.Errorf("started %q, want %q", got, want)
	}
}

// assertUnopenedEnv checks the session made inherits a login's environment and
// nothing of its caller's.
func assertUnopenedEnv(t *testing.T, made backendtest.Call) {
	t.Helper()
	if made.Keeps == nil || !made.Keeps("PATH") || made.Keeps("GIT_EDITOR") {
		t.Errorf("%s was made with its caller's environment, want a login's", made.Name)
	}
}

func assertUsage(t *testing.T, err error, says string) {
	t.Helper()
	if _, ok := errors.AsType[*UsageError](err); !ok || !strings.Contains(err.Error(), says) {
		t.Errorf("error = %T %v, want a usage error saying %q", err, err, says)
	}
}

func TestStart_AFolderGetsANewSession(t *testing.T) {
	for name, args := range map[string]func(w *startWorld) []string{
		"a path":            func(w *startWorld) []string { return []string{w.proj} },
		"a path pin":        func(w *startWorld) []string { return []string{"-p", w.proj} },
		"an alias":          func(*startWorld) []string { return []string{"proj"} },
		"an alias pin":      func(*startWorld) []string { return []string{"--alias", "proj"} },
		"an alias pattern":  func(*startWorld) []string { return []string{"-a", "pr*"} },
		"a zoxide query":    func(*startWorld) []string { return []string{"-z", "pro"} },
		"a loose word last": func(*startWorld) []string { return []string{"something"} },
	} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t)

			lines, err := w.start(t, args(w)...)

			assertStarted(t, lines, err, w.proj+" new")
			made := w.created()
			if len(made) != 1 || made[0].Dir != w.proj || made[0].Name != lines[0][0] || made[0].Command != nil {
				t.Fatalf("Create calls = %+v, want one at %s with a plain shell", made, w.proj)
			}
			assertUnopenedEnv(t, made[0])
			if got := w.attended(); len(got) != 0 {
				t.Errorf("unseen terminals on %q, want none for a shell, which asks nothing", got)
			}
			idx, _ := sessionindex.Read(w.dir)
			if e, _ := idx.Lookup(lines[0][0]); e.Dir != w.proj || e.Label != "" {
				t.Errorf("entry = %+v, want it recorded, with no label", e)
			}
		})
	}

	t.Run("with no target it is this folder", func(t *testing.T) {
		w := newStartWorld(t)
		t.Chdir(w.proj)

		lines, err := w.start(t)

		assertStarted(t, lines, err, w.proj+" new")
	})
}

func TestStart_ACommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		line string
	}{
		{"one argument is a line of shell", []string{"make build && make test"}, "make build && make test"},
		{"several reach the program as they were given", []string{"printf", "%s\n", "it's a $HOME; rm", "", "--label"}, `printf '%s` + "\n" + `' 'it'\''s a $HOME; rm' '' '--label'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStartWorld(t)

			lines, err := w.start(t, append([]string{"-p", w.proj, "--label", "api work", "--"}, tc.argv...)...)

			assertStarted(t, lines, err, w.proj+" new")
			want := slices.Concat([]string{keptExe, "state", "await-terminal", "--"}, session.LoginShellCommand([]string{tc.line}, "/bin/zsh"))
			made := w.created()
			if len(made) != 1 || !slices.Equal(made[0].Command, want) {
				t.Fatalf("Create calls = %+v, want it run under the helper as %q", made, want)
			}
			assertUnopenedEnv(t, made[0])
			if got := w.attended(); !slices.Equal(got, []string{lines[0][0]}) {
				t.Errorf("unseen terminals on %q, want one on the new session", got)
			}
			idx, _ := sessionindex.Read(w.dir)
			if e, _ := idx.Lookup(lines[0][0]); e.Label != "api work" {
				t.Errorf("entry = %+v, want it labelled", e)
			}
		})
	}
}

func TestStart_ACommandWhereTheUsersShellIsOneItCannotQuoteFor(t *testing.T) {
	w := newStartWorld(t)
	t.Setenv("SHELL", "/opt/homebrew/bin/nu")

	lines, err := w.start(t, "-p", w.proj, "--", "npm", "it's")

	assertStarted(t, lines, err, w.proj+" new")
	command := w.created()[0].Command
	if len(command) != 7 || !slices.Equal(command[4:6], []string{"/bin/sh", "-lc"}) || !strings.Contains(command[6], `npm 'it'\''s'`) {
		t.Errorf("command = %q, want sh to run it, quoted for sh", command)
	}
}

func TestStart_ASleepingSessionIsBroughtBack(t *testing.T) {
	for _, tc := range []struct {
		name, hooks string
		attended    []string
	}{
		{"its resume command heard as it starts", `{"night-Rf4TmZ":{"on-resume":"npm start"}}`, []string{"night-Rf4TmZ"}},
		{"with no command to hear", `{}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStartWorld(t)
			seedHooksFile(t, tc.hooks)

			lines, err := w.start(t, "night-Rf4TmZ")

			assertStarted(t, lines, err, w.proj+" brought back")
			if _, live := w.fake.Held("night-Rf4TmZ"); !live {
				t.Error("it isn't running")
			}
			if got := w.attended(); !slices.Equal(got, tc.attended) {
				t.Errorf("unseen terminals on %q, want %q", got, tc.attended)
			}
			made := w.created()
			if len(made) != 1 {
				t.Fatalf("Create calls = %+v, want one", made)
			}
			if made[0].Keeps != nil || !slices.Contains(made[0].Command, "--unopened") {
				t.Errorf("Create = %+v, want its caller's environment, for a resume command to have, and its helper told nobody is opening it", made[0])
			}
		})
	}

	t.Run("with hooks.json unreadable, which may hold a command", func(t *testing.T) {
		w := newStartWorld(t)
		t.Setenv("PORTAL_HOOKS_FILE", t.TempDir())

		lines, err := w.start(t, "night-Rf4TmZ")

		assertStarted(t, lines, err, w.proj+" brought back")
		if got := w.attended(); !slices.Equal(got, []string{"night-Rf4TmZ"}) {
			t.Errorf("unseen terminals on %q, want one", got)
		}
	})

	t.Run("one gone since it was found is said to be, and no folder's session is made for it", func(t *testing.T) {
		w := newStartWorld(t)
		withFuncSeam(t, &bringBackUnopened, func(context.Context, string) (restore.Brought, error) { return restore.NoLongerKept, nil })

		lines, err := w.start(t, "-s", "night-Rf4TmZ")

		if err == nil || !strings.Contains(err.Error(), "No session found: night-Rf4TmZ") || len(lines) != 0 || len(w.created()) != 0 {
			t.Errorf("start = %q, %v; want it not found, and nothing made", lines, err)
		}
	})
}

func TestStart_ARunningSessionIsLeftAsItIs(t *testing.T) {
	w := newStartWorld(t)
	w.fake.SetAttached("api-x7Kd9a", 1)
	seedHooksFile(t, `{"api-x7Kd9a":{"on-resume":"npm start"}}`)
	before, _ := w.fake.Held("api-x7Kd9a")

	lines, err := w.start(t, "-s", "api-x7Kd9a")

	assertStarted(t, lines, err, "/work/api already running")
	after, live := w.fake.Held("api-x7Kd9a")
	if !live || after != before || len(w.created()) != 0 || len(w.attended()) != 0 {
		t.Errorf("session = %+v, %v, created %+v, attended %q; want it untouched, %+v", after, live, w.created(), w.attended(), before)
	}
	if locked := w.rec.runners.locked; len(locked) != 0 {
		t.Errorf("take locks taken on %q, want none", locked)
	}
}

func TestStart_FromInsideASession(t *testing.T) {
	w := newStartWorld(t)
	w.fake.SetCurrent("api-x7Kd9a")

	lines, err := w.start(t, "-p", w.proj, "--", "npm", "start")

	assertStarted(t, lines, err, w.proj+" new")
	if got := w.attended(); !slices.Equal(got, []string{lines[0][0]}) {
		t.Errorf("unseen terminals on %q, want one on the new session alone", got)
	}
}

func TestStart_Several(t *testing.T) {
	t.Run("a pattern starts each it matches, each session once", func(t *testing.T) {
		w := newStartWorld(t)

		lines, err := w.start(t, "*-*", "api-x7Kd9a", "-s", "night-Rf4TmZ", "-p", w.proj)

		assertStarted(t, lines, err, "/work/api already running", w.proj+" brought back", w.proj+" new")
	})

	t.Run("one that fails stops none after it, and fails the line", func(t *testing.T) {
		w := newStartWorld(t)
		w.fake.StopAnswering("api-x7Kd9a")

		lines, err := w.start(t, "-s", "api-x7Kd9a", "-p", w.proj)

		if err == nil || !strings.Contains(err.Error(), "api-x7Kd9a is not answering") {
			t.Errorf("error = %v, want it to say api-x7Kd9a didn't answer", err)
		}
		if len(lines) != 1 || lines[0][2] != "new" {
			t.Errorf("lines = %q, want the other started", lines)
		}
	})

	t.Run("a zmx Portal can't use stops the rest, which would fail alike", func(t *testing.T) {
		w := newStartWorld(t)
		w.fake.Fail(backendtest.OpCreate, backend.ErrUnsupportedProtocol)

		_, err := w.start(t, "-p", w.proj, "-a", "proj")

		if !errors.Is(err, backend.ErrUnsupportedProtocol) || len(w.created()) != 1 {
			t.Errorf("error = %v after %d creates, want the one refusal", err, len(w.created()))
		}
	})

	t.Run("and what failed before it is still told", func(t *testing.T) {
		w := newStartWorld(t)
		w.fake.StopAnswering("api-x7Kd9a")
		w.fake.Fail(backendtest.OpCreate, backend.ErrUnsupportedProtocol)
		var stderr bytes.Buffer
		withFuncSeam(t, &fatalErrorStderr, io.Writer(&stderr))
		resetRootCmd()
		rootCmd.SetArgs([]string{"start", "-s", "api-x7Kd9a", "-p", w.proj, "-a", "proj"})

		err := Execute()

		if _, ok := errors.AsType[*bootstrap.FatalError](err); !ok || !errors.Is(err, backend.ErrUnsupportedProtocol) || len(w.created()) != 1 {
			t.Errorf("Execute = %v after %d creates, want the one fatal, carrying the refusal", err, len(w.created()))
		}
		told := strings.SplitN(stderr.String(), "\n", 2)
		if len(told) != 2 || !strings.Contains(told[0], "api-x7Kd9a is not answering") || told[1] != bootstrap.UnsupportedCreateMessage+"\n" {
			t.Errorf("stderr = %q, want why api-x7Kd9a failed, then the fatal", stderr.String())
		}
	})
}

func TestStart_AMissStartsNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{"no session of the name", []string{"-s", "ap"}, "No session found: ap"},
		{"a session pin never makes one of a folder's name", []string{"-s", "proj"}, "No session found: proj"},
		{"no session a pattern matches", []string{"-s", "web-*"}, "web-*"},
		{"no resume command with the word", []string{"--resuming", "3f9c-11"}, "No session found whose resume command has the word 3f9c-11"},
		{"no folder", []string{"-p", "/work/gone"}, "/work/gone"},
		{"no alias", []string{"-a", "nope"}, "nope"},
		{"an alias whose folder is gone", []string{"-a", "gone"}, "/work/gone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStartWorld(t)

			lines, err := w.start(t, append([]string{"-p", w.proj}, tc.args...)...)

			if err == nil || !strings.Contains(err.Error(), tc.says) || !strings.Contains(err.Error(), "Nothing was started. portal list --long") {
				t.Errorf("error = %v, want it naming %q and what to do instead", err, tc.says)
			}
			if len(lines) != 0 || len(w.created()) != 0 {
				t.Errorf("lines = %q, created %+v; want nothing started", lines, w.created())
			}
		})
	}

	t.Run("each miss is named", func(t *testing.T) {
		w := newStartWorld(t)
		_, err := w.start(t, "-s", "one", "-s", "two")
		if err == nil || !strings.Contains(err.Error(), "one") || !strings.Contains(err.Error(), "two") {
			t.Errorf("error = %v, want both named", err)
		}
	})

	t.Run("a bare word nothing answers to", func(t *testing.T) {
		w := newStartWorld(t)
		openDeps.Zoxide = &testZoxideQuerier{err: resolver.ErrNoMatch}
		if _, err := w.start(t, "nothing"); err == nil || !strings.Contains(err.Error(), "nothing found for nothing") {
			t.Errorf("error = %v, want the miss", err)
		}
	})

	t.Run("sessions that can't be listed are never taken for none", func(t *testing.T) {
		w := newStartWorld(t)
		w.fake.Fail(backendtest.OpList, errors.New("zmx dir unreadable"))
		if _, err := w.start(t, "proj"); err == nil || len(w.created()) != 0 {
			t.Errorf("error = %v, created %+v; want the listing's failure and nothing made", err, w.created())
		}
	})
}

// Whatever becomes of the listings after the first, a session's name is never
// taken for a folder's.
func TestStart_ResolvesEveryTargetOnOneListing(t *testing.T) {
	for _, name := range []string{"api-x7Kd9a", "night-Rf4TmZ"} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t)
			withBackendDeps(t, BackendDeps{Backend: &listsOnce{envBackend: envBackend{Fake: w.fake, env: attachEnv}}})
			withFuncSeam(t, &bringBackUnopened, func(context.Context, string) (restore.Brought, error) { return restore.BroughtBack, nil })

			// zoxide would find a folder for either.
			lines, err := w.start(t, name, "-p", w.proj)

			if err != nil || len(lines) != 2 || lines[0][0] != name {
				t.Errorf("start = %q, %v; want %s, then the folder's", lines, err, name)
			}
			if made := w.created(); len(made) != 1 {
				t.Errorf("Create calls = %+v, want the folder's alone", made)
			}
		})
	}
}

// listsOnce fails every listing after its first.
type listsOnce struct {
	envBackend
	listed int
}

func (b *listsOnce) List(ctx context.Context) ([]backend.Session, error) {
	if b.listed++; b.listed > 1 {
		return nil, backend.ErrTimeout
	}
	return b.envBackend.List(ctx)
}

func TestStart_ALabelThatCannotBeSaved(t *testing.T) {
	unread := func(t *testing.T, w *startWorld) {
		t.Helper()
		withBackendDeps(t, BackendDeps{Backend: &spoilsIndex{envBackend{Fake: w.fake, env: attachEnv}, t, w.dir}})
	}

	t.Run("is said, the session running", func(t *testing.T) {
		w := newStartWorld(t)
		unread(t, w)

		lines, err := w.start(t, "-p", w.proj, "--label", "api work", "--", "npm", "start")

		if len(lines) != 1 || lines[0][2] != "new" {
			t.Fatalf("lines = %q, want the session it made", lines)
		}
		if err == nil || !strings.Contains(err.Error(), lines[0][0]+` is running, but without its label "api work"`) {
			t.Errorf("error = %v, want it to say the label was lost", err)
		}
	})

	t.Run("one that was asked for none loses nothing", func(t *testing.T) {
		w := newStartWorld(t)
		unread(t, w)
		if lines, err := w.start(t, "-p", w.proj, "--", "npm", "start"); err != nil || len(lines) != 1 {
			t.Errorf("start = %q, %v; want the session", lines, err)
		}
	})
}

// spoilsIndex leaves sessions.json unreadable as it makes a session, so the
// session can't be claimed.
type spoilsIndex struct {
	envBackend
	t   *testing.T
	dir string
}

func (b *spoilsIndex) KeepingEnv(func(string) bool) backend.Backend { return b }

func (b *spoilsIndex) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	writeSessionsJSON(b.t, b.dir, []byte("{"))
	return b.Fake.Create(ctx, name, dir, command, env...)
}

// signalledAsItMakes sends sig to this process as the first session is made.
type signalledAsItMakes struct {
	envBackend
	sig  syscall.Signal
	sent bool
}

func (b *signalledAsItMakes) KeepingEnv(func(string) bool) backend.Backend { return b }

func (b *signalledAsItMakes) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	if !b.sent {
		b.sent = true
		if err := syscall.Kill(os.Getpid(), b.sig); err != nil {
			return backend.Session{}, err
		}
		<-startCmd.Context().Done()
	}
	return b.Fake.Create(ctx, name, dir, command, env...)
}

func TestStart_CutShort(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String()+" as a session is made reports it, and starts nothing more", func(t *testing.T) {
			w := newStartWorld(t)
			withBackendDeps(t, BackendDeps{Backend: &signalledAsItMakes{envBackend: envBackend{Fake: w.fake, env: attachEnv}, sig: sig}})

			lines, err := w.start(t, "-p", w.proj, "-a", "proj", "--", "npm", "start")

			if err == nil || !strings.Contains(err.Error(), "stopped before every session was started") {
				t.Errorf("error = %v, want it said to have stopped", err)
			}
			if made := w.created(); len(made) != 1 || len(lines) != 1 || lines[0][0] != made[0].Name || lines[0][2] != "new" {
				t.Errorf("lines = %q, created %+v; want the one made, reported", lines, made)
			}
		})
	}
}

func TestStart_RefusesAMistakenLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{"a search", []string{"/api"}, "-p /api"},
		{"an empty target", []string{""}, "target is empty"},
		{"an empty pin", []string{"-p", " "}, "target is empty"},
		{"a pin of nothing at all", []string{"-p", ""}, "target is empty"},
		{"an empty word", []string{"--resuming", ""}, "target is empty"},
		{"no command after --", []string{"proj", "--"}, "no command after --"},
		{"an empty label", []string{"proj", "--label", ""}, "--label is empty"},
		{"an unprintable label", []string{"proj", "--label", "a\tb"}, sessionindex.ErrLabelUnprintable.Error()},
		{"a label on a session there already", []string{"api-x7Kd9a", "--label", "x"}, "--label is for a new session, and api-x7Kd9a is there already"},
		{"a command for one asleep", []string{"night-Rf4TmZ", "--", "npm"}, "a command after -- is for a new session, and night-Rf4TmZ is there already"},
		{"one label for two", []string{"-p", "PROJ", "-p", "PROJ", "--label", "x"}, "would make 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStartWorld(t)
			args := slices.Clone(tc.args)
			for i := range args {
				args[i] = strings.ReplaceAll(args[i], "PROJ", w.proj)
			}

			lines, err := w.start(t, args...)

			assertUsage(t, err, tc.says)
			if len(lines) != 0 || len(w.created()) != 0 {
				t.Errorf("lines = %q, created %+v; want nothing started", lines, w.created())
			}
		})
	}
}

func TestStart_TheUnseenTerminal(t *testing.T) {
	startOne := func(t *testing.T, w *startWorld) (name string) {
		t.Helper()
		lines, err := w.start(t, "-p", w.proj, "--", "npm", "start")
		assertStarted(t, lines, err, w.proj+" new")
		return lines[0][0]
	}

	t.Run("it lets the session go to whoever opens it as soon as it holds it", func(t *testing.T) {
		w := newStartWorld(t)
		w.attend = func(u runner.Unseen) (bool, error) {
			if w.rec.runners.unlocks.Load() != 0 {
				t.Error("the take lock was released before the attach began")
			}
			u.Began()
			w.fake.SetAttached(u.Session, 1)
			for end := time.Now().Add(5 * time.Second); w.rec.runners.unlocks.Load() == 0; time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					t.Error("the take lock was never released while it was attached")
					break
				}
			}
			return true, nil
		}

		name := startOne(t, w)

		if !slices.Equal(w.rec.runners.locked, []string{name}) {
			t.Errorf("take locks = %q, want the new session's alone", w.rec.runners.locked)
		}
		if got := w.unseen[0]; !slices.Contains(got.Command.Env, runnertoken.Var+"="+runnertoken.Unseen) {
			t.Errorf("unseen env = %q, want it marked as nobody's terminal", got.Command.Env)
		}
		if got := w.unseen[0]; got.Within != terminalWait || !slices.Equal(got.Command.Argv, []string{backendtest.AttachProgram, name}) {
			t.Errorf("unseen = %+v, want the backend's unseen attach, for as long as the session waits", got)
		}
	})

	t.Run("a terminal already there is left to it", func(t *testing.T) {
		w := newStartWorld(t)
		w.rec.runners.onLock = func(name string) { w.fake.SetAttached(name, 1) }

		startOne(t, w)

		if got := w.attended(); len(got) != 0 || w.rec.runners.unlocks.Load() != 1 {
			t.Errorf("attended %q, %d unlocks; want the user's terminal left alone", got, w.rec.runners.unlocks.Load())
		}
	})

	for name, stage := range map[string]func(w *startWorld){
		"another opening it holds its lock": func(w *startWorld) { w.rec.runners.lockErr = errors.New("held") },
		"the attach is refused":             func(w *startWorld) { w.fake.Fail(backendtest.OpUnseenAttach, backend.ErrTimeout) },
		"the attach fails": func(w *startWorld) {
			w.attend = func(runner.Unseen) (bool, error) { return false, errors.New("no pty") }
		},
	} {
		t.Run("when "+name+" the session runs all the same, and the log says so", func(t *testing.T) {
			w := newStartWorld(t)
			stage(w)
			sink := logtest.Install(t)

			startOne(t, w)

			var warned int
			for _, r := range sink.Records() {
				if strings.HasPrefix(r.Msg, "unseen attach ") {
					warned++
				}
			}
			if warned != 1 {
				t.Errorf("%d records of it, want one", warned)
			}
		})
	}
}

func TestStart_Completion(t *testing.T) {
	w := newStartWorld(t)
	aliases := filepath.Join(t.TempDir(), "aliases")
	if err := os.WriteFile(aliases, []byte("proj="+w.proj+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORTAL_ALIASES_FILE", aliases)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ap"}, "api-x7Kd9a"},
		{[]string{"-s", "ni"}, "night-Rf4TmZ"},
		{[]string{"-a", "pr"}, "proj"},
	} {
		stdout, _, err := runRootCmd(t, append([]string{"__complete", "start"}, tc.args...)...)
		if err != nil || !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("completing %q = %q, %v; want %s", tc.args, stdout, err, tc.want)
		}
	}
	w.rec.assertNone(t)
}

func TestAwaitThenExec(t *testing.T) {
	type execed struct {
		prog string
		argv []string
	}
	stage := func(session string, held func() (bool, error)) (hydrateConfig, *[]string, *execed) {
		var did []string
		got := &execed{}
		cfg := hydrateConfig{
			Session: session, TerminalWait: 200 * time.Millisecond, Logger: hydrateLogger,
			Held: func(context.Context, string) (bool, error) { return held() },
			HoldInput: func() (func() error, error) {
				did = append(did, "hold")
				return func() error { did = append(did, "release"); return nil }, nil
			},
			ExecShell: func(prog string, argv []string) {
				did = append(did, "exec")
				*got = execed{prog, argv}
			},
		}
		return cfg, &did, got
	}

	t.Run("it becomes the command, found on PATH, once a terminal holds the session", func(t *testing.T) {
		asked := 0
		cfg, did, got := stage("work", func() (bool, error) { asked++; return asked == 3, nil })

		awaitThenExec(t.Context(), cfg, []string{"sh", "-c", "true"})

		if want := []string{"hold", "release", "exec"}; !slices.Equal(*did, want) || asked != 3 {
			t.Errorf("did %q after %d asks, want %q as soon as one had come", *did, asked, want)
		}
		if filepath.Base(got.prog) != "sh" || !filepath.IsAbs(got.prog) || !slices.Equal(got.argv, []string{"sh", "-c", "true"}) {
			t.Errorf("exec = %+v, want sh by its path, its argv untouched", got)
		}
	})

	t.Run("its log says how many arguments the command has, and none of them", func(t *testing.T) {
		sink := logtest.Install(t)
		cfg, _, _ := stage("work", func() (bool, error) { return true, nil })
		cfg.Logger = slog.New(sink)

		awaitThenExec(t.Context(), cfg, []string{"sh", "-c", "TOKEN=secret npm start"})

		if got := sink.Records().WithMessage("exec").Only(t, "the exec marker").AttrString(t, "args"); got != "-- (3 arguments)" {
			t.Errorf("args = %q, want them counted alone", got)
		}
	})

	t.Run("nor does the record of an exec that fails", func(t *testing.T) {
		newHydrateWorld(t).backend.SetCurrent("")
		sink := logtest.Install(t)
		withFuncSeam(t, &hydrateLogger, slog.New(sink))
		withOsExitFake(t, func(int) { panic("osExit invoked") })

		func() {
			defer func() { _ = recover() }()
			_, _, _ = runRootCmd(t, "state", "await-terminal", "--", "/nonexistent/portal-await-probe", "TOKEN=secret")
		}()

		if got := sink.Records().WithMessage("exec handoff failed").Only(t, "the exec failure WARN").AttrString(t, "args"); got != "-- (2 arguments)" {
			t.Errorf("args = %q, want them counted alone", got)
		}
	})

	t.Run("with none it starts all the same once the wait is over", func(t *testing.T) {
		cfg, did, _ := stage("work", func() (bool, error) { return false, nil })
		start := time.Now()
		awaitThenExec(t.Context(), cfg, []string{"sh"})
		if took := time.Since(start); took < cfg.TerminalWait || !slices.Contains(*did, "exec") {
			t.Errorf("did %q after %s, want it to start once %s had passed", *did, took, cfg.TerminalWait)
		}
	})

	t.Run("outside a session it waits for nothing", func(t *testing.T) {
		cfg, did, _ := stage("", func() (bool, error) { return false, errors.New("asked") })
		awaitThenExec(t.Context(), cfg, []string{"sh"})
		if !slices.Equal(*did, []string{"exec"}) {
			t.Errorf("did %q, want the exec alone", *did)
		}
	})
}

// The line's text names each flag start takes, and only those.
func TestStart_HelpNamesItsFlags(t *testing.T) {
	stdout, _, err := runRootCmd(t, "start", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, pin := range startPins {
		want := "--" + pin.flag
		if pin.short != "" {
			want = fmt.Sprintf("-%s, --%s", pin.short, pin.flag)
		}
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("--help names no %q", want)
		}
	}
}
