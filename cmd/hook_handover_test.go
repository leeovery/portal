package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/hookinput"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/resumemode"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

// The processes of a handover world: the session's shell and an agent in it.
const (
	handoverShell = 7100
	handoverAgent = 7120
)

const (
	handoverTemplate = "agent --resume {session_id}"
	handoverInput    = `{"session_id":"first-1","source":"startup"}`
	handoverCommand  = "agent --resume 'first-1'"
)

// handoverWorld is a session running a shell, and in it an agent whose start
// hook this process is, on a process table of the test's own.
type handoverWorld struct {
	fake      *backendtest.Fake
	hooksFile string
	procs     map[int]proctable.Process
	records   *logtest.Sink
}

func newHandoverWorld(t *testing.T) *handoverWorld {
	t.Helper()
	_, hooksFile := hooksFileInTempDir(t, nil)
	w := &handoverWorld{hooksFile: hooksFile, procs: map[int]proctable.Process{}, records: logtest.Install(t)}
	w.fake = inSession(t, "")
	w.fake.Add(backend.Session{Name: hookSessionA, Created: hookSessionCreated, PID: handoverShell})
	w.fake.SetCurrent(hookSessionA)
	withFuncSeam(t, &readProcess, func(pid int) (proctable.Process, error) {
		if p, ok := w.procs[pid]; ok {
			return p, nil
		}
		return proctable.Process{}, fmt.Errorf("read process %d: %w", pid, proctable.ErrGone)
	})
	w.run(handoverShell, 90, "zsh")
	w.run(handoverAgent, handoverShell, "agent")
	w.hookOf(handoverAgent)
	return w
}

// run has pid run command under parent, started the later the higher it is.
func (w *handoverWorld) run(pid, parent int, command string) {
	w.procs[pid] = proctable.Process{PID: pid, PPID: parent, Command: command, Started: hookSessionCreated.Add(time.Duration(pid) * time.Second)}
}

// hookOf has this process be the start hook of agent.
func (w *handoverWorld) hookOf(agent int) { w.run(os.Getpid(), agent, "portal") }

// hand runs the start hook's line on input, as main runs any, and fails if it
// prints anything or doesn't succeed.
func (w *handoverWorld) hand(t *testing.T, input io.Reader, args ...string) {
	t.Helper()
	argv := append([]string{"hook", "set", "--from-hook", "--on-resume", handoverTemplate}, args...)
	handLine(t, input, argv...)
}

func handLine(t *testing.T, input io.Reader, argv ...string) {
	t.Helper()
	var out, stderr bytes.Buffer
	resetRootCmd()
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&stderr)
	rootCmd.SetIn(input)
	rootCmd.SetArgs(argv)
	withFuncSeam(t, &fatalErrorStderr, io.Writer(&stderr))
	withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal"}, argv...) })
	if err := Execute(); err != nil {
		t.Errorf("Execute(%q) = %v, want success", argv, err)
	}
	if out.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("Execute(%q) printed %q and %q, want nothing", argv, out.String(), stderr.String())
	}
}

func (w *handoverWorld) stored(t *testing.T) hooks.Registration {
	t.Helper()
	held, err := hooks.NewStore(w.hooksFile).Load(hooks.ViaInternal)
	if err != nil {
		t.Fatal(err)
	}
	return held[hookSessionA][hooks.EventOnResume.String()]
}

// assertSkipped checks the one line saying why nothing was stored.
func (w *handoverWorld) assertSkipped(t *testing.T, level slog.Level, want error) {
	t.Helper()
	rec := w.records.Records().Matching("hooks", "set-skipped").AtExactLevel(level).Only(t, "why nothing was stored")
	if err := rec.ErrorAttr(t, "error"); !errors.Is(err, want) {
		t.Errorf("set-skipped error = %v, want %v", err, want)
	}
}

func TestHookSetFromHookStoresWhatTheAgentHandsOver(t *testing.T) {
	t.Run("its command filled in, with the processes it belongs to, claiming the session's entry", func(t *testing.T) {
		w := newHandoverWorld(t)

		w.hand(t, strings.NewReader(handoverInput))

		got := w.stored(t)
		if got.Command != handoverCommand || got.Resume != resumemode.Unset {
			t.Errorf("stored = %+v, want %q in no mode of its own", got, handoverCommand)
		}
		if got.Owner == nil || got.Owner.Nearest.PID != handoverAgent || got.Owner.Outermost.PID != handoverAgent ||
			!got.Owner.Nearest.Started.Equal(w.procs[handoverAgent].Started) {
			t.Errorf("owner = %+v, want the agent %d", got.Owner, handoverAgent)
		}
		if e := entryOf(t, os.Getenv("PORTAL_STATE_DIR"), hookSessionA); !e.CreatedAt.Equal(hookSessionCreated) {
			t.Errorf("entry = %+v, want the live creation claimed", e)
		}
	})

	t.Run("pinned to the mode the line names", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput), "--resume-mode", "eager")
		if got := w.stored(t); got.Command != handoverCommand || got.Resume != resumemode.Eager {
			t.Errorf("stored = %+v, want %q pinned eager", got, handoverCommand)
		}
	})

	t.Run("hook list prints it as any other", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		if got, want := runHookList(t), hookSessionA+"\ton-resume\t"+handoverCommand+"\t"+hookSessionA+"\t\n"; got != want {
			t.Errorf("hook list = %q, want %q", got, want)
		}
	})
}

func TestHookSetFromHookAgain(t *testing.T) {
	t.Run("the same agent's next conversation, as after a clear, replaces its last", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))

		w.hand(t, strings.NewReader(`{"session_id":"second-2","source":"clear"}`))

		if got := w.stored(t); got.Command != "agent --resume 'second-2'" {
			t.Errorf("stored = %q, want the second conversation's", got.Command)
		}
	})

	t.Run("the same conversation writes nothing", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		before, err := os.Stat(w.hooksFile)
		if err != nil {
			t.Fatal(err)
		}

		w.hand(t, strings.NewReader(handoverInput))

		after, err := os.Stat(w.hooksFile)
		if err != nil || !os.SameFile(before, after) {
			t.Errorf("hooks.json was written again (%v), want it left as it was", err)
		}
	})

	t.Run("the same conversation in a new process records that process", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		delete(w.procs, handoverAgent)
		w.run(handoverAgent+50, handoverShell, "agent")
		w.hookOf(handoverAgent + 50)

		w.hand(t, strings.NewReader(handoverInput))

		if got := w.stored(t); got.Command != handoverCommand || got.Owner == nil || got.Owner.Outermost.PID != handoverAgent+50 {
			t.Errorf("stored = %+v, want the same command, its owner the new process", got)
		}
		w.records.Records().Matching("hooks", "set-owner").AtExactLevel(slog.LevelInfo).Only(t, "the owner's change")
	})

	t.Run("an agent the session's own started is ignored", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		w.run(handoverAgent+10, handoverAgent, "zsh")
		w.run(handoverAgent+20, handoverAgent+10, "agent")
		w.hookOf(handoverAgent + 20)

		w.hand(t, strings.NewReader(`{"session_id":"nested-9"}`))

		if got := w.stored(t); got.Command != handoverCommand || got.Owner.Nearest.PID != handoverAgent {
			t.Errorf("stored = %+v, want the session's own agent's kept", got)
		}
		w.assertSkipped(t, slog.LevelInfo, hookowner.ErrOwnerRunning)
	})

	t.Run("an agent beside the session's own, suspended, is ignored until that one ends", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		w.run(handoverAgent+20, handoverShell, "agent")
		w.hookOf(handoverAgent + 20)

		w.hand(t, strings.NewReader(`{"session_id":"beside-9"}`))
		if got := w.stored(t); got.Command != handoverCommand || got.Owner.Nearest.PID != handoverAgent {
			t.Errorf("stored = %+v, want the suspended agent's kept", got)
		}
		w.assertSkipped(t, slog.LevelInfo, hookowner.ErrOwnerRunning)

		delete(w.procs, handoverAgent)
		w.hand(t, strings.NewReader(`{"session_id":"beside-9","source":"clear"}`))
		if got := w.stored(t); got.Command != "agent --resume 'beside-9'" {
			t.Errorf("stored = %q, want the agent's left running", got.Command)
		}
	})

	t.Run("in a session made again since, an agent another started is a doubt, and the one brought back records itself", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		if _, err := sessionindex.Update(os.Getenv("PORTAL_STATE_DIR"), "cli", func(idx *sessionindex.Index) error {
			idx.Owe(hookSessionA, hookSessionCreated.Add(time.Hour))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		w.fake.Add(backend.Session{Name: hookSessionA, Created: hookSessionCreated.Add(3 * time.Hour), PID: handoverShell})
		clear(w.procs)
		const wrapper, back, nested = 20000, 20010, 20020
		w.run(handoverShell, 90, "zsh")
		w.run(wrapper, handoverShell, "npx")
		w.run(back, wrapper, "agent")
		w.run(nested, back, "agent")

		w.hookOf(nested)
		w.hand(t, strings.NewReader(`{"session_id":"nested-9"}`))
		if got := w.stored(t); got.Command != handoverCommand || got.Owner.Nearest.PID != handoverAgent {
			t.Errorf("stored = %+v, want the command there, as it was", got)
		}
		w.assertSkipped(t, slog.LevelWarn, hookowner.ErrUnproved)

		w.hookOf(back)
		w.hand(t, strings.NewReader(handoverInput))
		if got := w.stored(t); got.Command != handoverCommand || got.Owner.Nearest.PID != back || got.Owner.Outermost.PID != wrapper {
			t.Errorf("stored = %+v, want the same command, its owner the agent brought back", got)
		}
	})

	t.Run("an agent another started leaves a command with no owner, and says why", func(t *testing.T) {
		w := newHandoverWorld(t)
		if _, err := runHookSet(t, "agent --resume outer"); err != nil {
			t.Fatal(err)
		}
		w.run(handoverAgent+10, handoverAgent, "zsh")
		w.run(handoverAgent+20, handoverAgent+10, "agent")
		w.hookOf(handoverAgent + 20)

		w.hand(t, strings.NewReader(`{"session_id":"nested-9"}`))

		if got := w.stored(t); got.Command != "agent --resume outer" || got.Owner != nil {
			t.Errorf("stored = %+v, want the command there, as it was", got)
		}
		w.assertSkipped(t, slog.LevelWarn, hookowner.ErrUnproved)
	})

	t.Run("a command set by hand makes way for the agent's", func(t *testing.T) {
		w := newHandoverWorld(t)
		if _, err := runHookSet(t, "npm start"); err != nil {
			t.Fatal(err)
		}
		w.hand(t, strings.NewReader(handoverInput))
		if got := w.stored(t); got.Command != handoverCommand || got.Owner == nil {
			t.Errorf("stored = %+v, want the agent's", got)
		}
	})

	t.Run("a command set by hand after it belongs to no program", func(t *testing.T) {
		w := newHandoverWorld(t)
		w.hand(t, strings.NewReader(handoverInput))
		if _, err := runHookSet(t, handoverCommand); err != nil {
			t.Fatal(err)
		}
		if got := w.stored(t); got.Command != handoverCommand || got.Owner != nil {
			t.Errorf("stored = %+v, want the command with no owner", got)
		}
	})
}

// Whatever goes wrong, a start hook's line prints nothing and succeeds, stores
// nothing and says why in the log.
func TestHookSetFromHookStoringNothing(t *testing.T) {
	setLine := []string{"hook", "set", "--from-hook", "--on-resume", handoverTemplate}
	for _, tt := range []struct {
		name  string
		stage func(t *testing.T, w *handoverWorld)
		line  []string
		input string
		level slog.Level
		want  func(error) bool
	}{
		{
			name:  "outside a session",
			stage: func(_ *testing.T, w *handoverWorld) { w.fake.SetCurrent("") },
			level: slog.LevelInfo,
			want:  is(errNotInSession),
		},
		{
			name: "outside a session, on a state directory of another zmx directory and an index this Portal can't use",
			stage: func(t *testing.T, w *handoverWorld) {
				w.fake.SetCurrent("")
				ofAnotherZmxDir(t)
				unusableIndex(t)
			},
			level: slog.LevelInfo,
			want:  is(errNotInSession),
		},
		{
			name:  "handed over nothing the command can be filled in from",
			input: `{"conversation":"first-1"}`,
			level: slog.LevelWarn,
			want: func(err error) bool {
				member, ok := errors.AsType[*hookinput.MemberError](err)
				return ok && member.Name == "session_id"
			},
		},
		{
			name:  "handed over no JSON",
			input: "first-1",
			level: slog.LevelWarn,
			want:  is(hookinput.ErrNotObject),
		},
		{
			name: "run by hand, no agent above it",
			stage: func(_ *testing.T, w *handoverWorld) {
				w.hookOf(handoverShell)
			},
			level: slog.LevelWarn,
			want:  is(hookowner.ErrNoProgram),
		},
		{
			name:  "under another session than its environment names",
			stage: func(_ *testing.T, w *handoverWorld) { w.run(handoverAgent, 1, "agent") },
			level: slog.LevelWarn,
			want:  is(hookowner.ErrOutsideSession),
		},
		{
			name: "while another process holds the index",
			stage: func(t *testing.T, _ *handoverWorld) {
				commitlock.HoldForTest(t, os.Getenv("PORTAL_STATE_DIR"))
				commitlock.SetTimeoutForTest(t, 30*time.Millisecond)
			},
			level: slog.LevelWarn,
			want:  is(commitlock.ErrHeld),
		},
		{
			name:  "on an index this Portal can't use",
			stage: func(t *testing.T, _ *handoverWorld) { unusableIndex(t) },
			level: slog.LevelWarn,
			want: func(err error) bool {
				_, ok := errors.AsType[*sessionindex.VersionError](err)
				return ok
			},
		},
		{
			name:  "on a state directory of another zmx directory",
			stage: func(t *testing.T, _ *handoverWorld) { ofAnotherZmxDir(t) },
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil },
		},
		{
			name: "when it panics",
			stage: func(t *testing.T, _ *handoverWorld) {
				withFuncSeam(t, &readProcess, func(int) (proctable.Process, error) { panic("a bug") })
			},
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil && err.Error() == "panicked: a bug" },
		},
		{
			name:  "naming a mode there is none of",
			line:  append(setLine[:5:5], "--resume-mode", "later"),
			level: slog.LevelWarn,
			want:  isUsage,
		},
		{
			name:  "with no command",
			line:  []string{"hook", "set", "--from-hook"},
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil },
		},
		{
			name:  "with its command left unquoted",
			line:  []string{"hook", "set", "--from-hook", "--on-resume", "agent", "--resume", "{session_id}"},
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil },
		},
		{
			name:  "with a flag misspelt before the one that says a hook runs it",
			line:  []string{"hooks", "set", "--on-resum", "agent", "--from-hook"},
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil },
		},
		{
			name:  "with a flag misspelt before that one, given a value",
			line:  []string{"hook", "set", "--on-resum", "agent", "--from-hook=true"},
			level: slog.LevelWarn,
			want:  func(err error) bool { return err != nil },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newHandoverWorld(t)
			if tt.stage != nil {
				tt.stage(t, w)
			}
			line, input := tt.line, tt.input
			if line == nil {
				line = setLine
			}
			if input == "" {
				input = handoverInput
			}

			handLine(t, strings.NewReader(input), line...)

			if _, err := os.Stat(w.hooksFile); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("stat hooks.json = %v, want nothing stored", err)
			}
			rec := w.records.Records().Matching("hooks", "set-skipped").AtExactLevel(tt.level).Only(t, "why nothing was stored")
			if err := rec.ErrorAttr(t, "error"); !tt.want(err) {
				t.Errorf("set-skipped error = %v", err)
			}
		})
	}
}

func unusableIndex(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(sessionindex.Path(os.Getenv("PORTAL_STATE_DIR")), []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ofAnotherZmxDir(t *testing.T) {
	t.Helper()
	t.Setenv("ZMX_DIR", t.TempDir())
	if err := state.RecordZmxDir(os.Getenv("PORTAL_STATE_DIR"), zmxtest.PoisonedDir); err != nil {
		t.Fatal(err)
	}
}

func is(want error) func(error) bool {
	return func(err error) bool { return errors.Is(err, want) }
}

func isUsage(err error) bool {
	_, ok := errors.AsType[*UsageError](err)
	return ok
}

// A person's own mistakes on the line still say so.
func TestHookSetByHandStillSaysWhatIsWrong(t *testing.T) {
	for name, argv := range map[string][]string{
		"with no command":                     {"hook", "set"},
		"with a flag of no kind":              {"hook", "set", "--on-resum", "npm start"},
		"misspelt before from-hook set to no": {"hook", "set", "--on-resum", "npm start", "--from-hook=false"},
		"with from-hook set to no":            {"hook", "set", "--from-hook=false", "--resume-mode", "later", "--on-resume", "npm start"},
	} {
		t.Run(name, func(t *testing.T) {
			newHandoverWorld(t)
			resetRootCmd()
			rootCmd.SetArgs(argv)
			withFuncSeam(t, &openRawArgs, func() []string { return append([]string{"portal"}, argv...) })

			if err := Execute(); !isUsage(err) {
				t.Errorf("Execute(%q) = %v, want a usage error", argv, err)
			}
		})
	}
}

// A machine under load can keep a session past a probe's ceiling once.
func TestHookSetFromHookAsksASilentSessionTwice(t *testing.T) {
	for _, tt := range []struct {
		name   string
		silent int
		want   int
	}{
		{"one that answers is asked once", 0, 1},
		{"one that doesn't is asked again", 1, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				slow := &slowToAnswer{Fake: backendtest.New(backend.Session{Name: hookSessionA, Created: hookSessionCreated, PID: handoverShell}), silent: tt.silent}

				live, err := liveSessionAskedTwice(t.Context(), slow, hookSessionA)

				if err != nil || live.PID != handoverShell || slow.asked != tt.want {
					t.Errorf("liveSessionAskedTwice = %+v, %v, asking %d times; want the session, asked %d", live, err, slow.asked, tt.want)
				}
			})
		})
	}
}

// slowToAnswer is a Fake whose session doesn't answer the first silent times it
// is asked.
type slowToAnswer struct {
	*backendtest.Fake
	silent, asked int
}

func (s *slowToAnswer) Session(ctx context.Context, name string) (backend.Session, error) {
	s.asked++
	if s.asked <= s.silent {
		return backend.Session{}, backend.ErrTimeout
	}
	return s.Fake.Session(ctx, name)
}

// The read runs beside the command, out of reach of the command's own recover.
func TestHandedOverSurvivesAPanicInItsRead(t *testing.T) {
	if got, err := handedOver(handoverTemplate, panickingInput{}); got != "" || err == nil || err.Error() != "panicked: a bug" {
		t.Errorf("handedOver = %q, %v; want the panic as an error", got, err)
	}
}

type panickingInput struct{}

func (panickingInput) Read([]byte) (int, error) { panic("a bug") }

// A program that runs its hook with nothing on its input, held open, isn't held
// up by it for long.
func TestHandedOverGivesUpOnAnInputThatNeverComes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := io.Pipe()
		began := time.Now()

		_, err := handedOver(handoverTemplate, r)

		if took := time.Since(began); !errors.Is(err, errNothingHanded) || took != handoverWait {
			t.Errorf("handedOver = %v after %s, want errNothingHanded after %s", err, took, handoverWait)
		}
		_ = w.Close()
	})
}
