package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// pickerScript stands in for the picker an attach's end asks for: it records
// why the attach before each failed, what it opens to snooze or kill, and the signpost it
// opens on, and answers with picks in turn, quitting once they run out.
type pickerScript struct {
	picks  []string
	failed []string
	asks   []tui.SessionAsk
	left   []string
	// signposts are the signposts opened on, but for since when each session was
	// shown, which since holds.
	signposts []tui.Signpost
	since     []time.Time
	err       error
	// onOpen runs as each picker opens.
	onOpen func()
}

func whyOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func stagePicker(t *testing.T, picks ...string) *pickerScript {
	t.Helper()
	p := &pickerScript{picks: picks}
	withFuncSeam(t, &reopenPickerFunc, func(_ *cobra.Command, _ backend.Backend, landing pickerLanding) (string, error) {
		p.failed = append(p.failed, whyOf(landing.failed))
		p.left = append(p.left, landing.left)
		p.asks = append(p.asks, landing.ask)
		p.since = append(p.since, landing.signpost.Since)
		landing.signpost.Since = time.Time{}
		p.signposts = append(p.signposts, landing.signpost)
		if p.onOpen != nil {
			p.onOpen()
		}
		if p.err != nil || len(p.picks) == 0 {
			return "", p.err
		}
		pick := p.picks[0]
		p.picks = p.picks[1:]
		return pick, nil
	})
	return p
}

func outcome(action attachkeys.Action) runResult {
	return runResult{out: runner.Outcome{Action: action}}
}

func ranSessions(rec *attachRecorder) []string {
	names := make([]string, 0, len(rec.runs))
	for _, cfg := range rec.runs {
		names = append(names, cfg.Session)
	}
	return names
}

func TestAttach_ThePickerOpensOnTheSessionJustLeft(t *testing.T) {
	const left, other = "zebra-x7Kd9a", "api-c3d4"
	for name, tc := range map[string]runResult{
		"by a detach":                     outcome(attachkeys.Detach),
		"by the snooze key":               outcome(attachkeys.Snooze),
		"by the kill key":                 outcome(attachkeys.Kill),
		"by one that failed as it began":  {err: backend.ErrNoSuchSession},
		"by a key refused, being unsure":  {out: runner.Outcome{Action: attachkeys.Snooze, Err: runner.ErrUnconfirmed}},
		"to another terminal that has it": {out: runner.Outcome{Taken: true}},
	} {
		t.Run(name, func(t *testing.T) {
			_, rec := stageAttach(t, other, left)
			// The first to end is another, so it is the last left that counts.
			rec.answer(outcome(attachkeys.Detach), tc)
			picker := stagePicker(t, left)

			if err := openSession(contextCommand(), other); err != nil {
				t.Fatalf("openSession: %v", err)
			}
			if want := []string{other, left}; !slices.Equal(picker.left, want) {
				t.Errorf("the pickers opened on %q, want %q", picker.left, want)
			}
		})
	}

	t.Run("and Enter goes straight back in", func(t *testing.T) {
		fake, rec := stageAttach(t, other, left)
		rec.answer(outcome(attachkeys.Detach))
		stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEnter)})
		if err := openSession(contextCommand(), left); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []string{left, left}; !slices.Equal(ranSessions(rec), want) {
			t.Errorf("attached %q, want %q", ranSessions(rec), want)
		}
	})
}

func TestAttach_AnEndThatExitsToTheShell(t *testing.T) {
	boom := errors.New("pty: boom")
	for _, tc := range []struct {
		name     string
		result   runResult
		wantCode int
		wantErr  error
	}{
		{name: "detach to the shell exits 0", result: outcome(attachkeys.DetachToShell)},
		{name: "a session that ends with status 0 exits 0", result: runResult{}},
		{name: "a session that ends with a status exits with it", result: runResult{out: runner.Outcome{ExitCode: 3}}, wantCode: 3},
		{name: "a signal exits as a shell reports one", result: runResult{out: runner.Outcome{ExitCode: 129}}, wantCode: 129},
		{name: "an error from the runner is returned", result: runResult{err: boom}, wantErr: boom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, rec := stageAttach(t, "api-x7Kd9a")
			rec.answer(tc.result)
			picker := stagePicker(t)

			err := openSession(contextCommand(), "api-x7Kd9a")

			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Errorf("openSession = %v, want %v", err, tc.wantErr)
				}
			case tc.wantCode != 0:
				exit, ok := errors.AsType[*ExitCodeError](err)
				if !ok || exit.Code != tc.wantCode {
					t.Fatalf("openSession = %v, want exit code %d", err, tc.wantCode)
				}
				if !IsSilentExitError(err) {
					t.Error("the exit code error is not silent; the shell would see Portal's words")
				}
			case err != nil:
				t.Errorf("openSession = %v, want nil", err)
			}
			if len(picker.failed) != 0 {
				t.Errorf("the picker opened %d times, want never", len(picker.failed))
			}
			rec.onlyRun(t)
		})
	}
}

func TestAttach_PickerLoop(t *testing.T) {
	t.Run("a detach opens the picker, and its pick attaches", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(outcome(attachkeys.Detach), outcome(attachkeys.DetachToShell))
		picker := stagePicker(t, "blog-c3d4")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []string{"api-x7Kd9a", "blog-c3d4"}; !slices.Equal(ranSessions(rec), want) {
			t.Errorf("attached %q, want %q", ranSessions(rec), want)
		}
		if want := []string{""}; !slices.Equal(picker.failed, want) {
			t.Errorf("the pickers open to tell %q, want one with nothing to", picker.failed)
		}
	})

	t.Run("quitting the picker exits 0", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		rec.answer(outcome(attachkeys.Detach))
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Errorf("openSession = %v, want nil", err)
		}
		if len(picker.failed) != 1 || len(rec.runs) != 1 {
			t.Errorf("pickers %d, attaches %d; want one of each", len(picker.failed), len(rec.runs))
		}
	})

	t.Run("the loop goes on until the picker is quit", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(outcome(attachkeys.Detach), outcome(attachkeys.Kill), outcome(attachkeys.Detach))
		picker := stagePicker(t, "blog-c3d4", "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []string{"api-x7Kd9a", "blog-c3d4", "api-x7Kd9a"}; !slices.Equal(ranSessions(rec), want) {
			t.Errorf("attached %q, want %q", ranSessions(rec), want)
		}
		if len(picker.failed) != 3 {
			t.Errorf("pickers = %d, want 3", len(picker.failed))
		}
	})

	t.Run("the kill key opens the picker to kill the session, killing nothing itself", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(runResult{out: runner.Outcome{Switch: "blog-c3d4"}}, outcome(attachkeys.Kill))
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []tui.SessionAsk{{Session: "blog-c3d4", Kill: true}}; !slices.Equal(picker.asks, want) {
			t.Errorf("the picker is asked for %+v, want %+v, the session switched to", picker.asks, want)
		}
		if want := []string{""}; !slices.Equal(picker.failed, want) {
			t.Errorf("the pickers open to tell %q, want nothing", picker.failed)
		}
		if kills := fake.CallsTo(backendtest.OpKill); len(kills) != 0 {
			t.Errorf("Kill calls = %+v, want none before the picker's", kills)
		}
	})

	t.Run("a kill the runner refused, unsure of the session, opens the picker on why, killing nothing", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		refused := fmt.Errorf("kill refused: %w", runner.ErrUnconfirmed)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.Kill, Err: refused}})
		picker := stagePicker(t)

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if want := []string{refused.Error()}; !slices.Equal(picker.failed, want) {
			t.Errorf("the pickers open to tell %q, want %q", picker.failed, want)
		}
		if !slices.Equal(picker.asks, []tui.SessionAsk{{}}) {
			t.Errorf("the picker is asked for %+v, want nothing", picker.asks)
		}
	})

	t.Run("a pick whose session can't be attached for a fault of its own reopens the picker, worded as kill words it", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(outcome(attachkeys.Detach))
		picker := stagePicker(t, "gone-a1b2c3", "blog-c3d4")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession = %v, want the second pick attached", err)
		}
		if want := []string{"", "No session found: gone-a1b2c3"}; !slices.Equal(picker.failed, want) {
			t.Errorf("the pickers open to tell %q, want %q", picker.failed, want)
		}
		if want := []string{"api-x7Kd9a", "blog-c3d4"}; !slices.Equal(ranSessions(rec), want) {
			t.Errorf("attached %q, want %q", ranSessions(rec), want)
		}
	})

	t.Run("a pick whose attach fails other than for its session's fault returns the error", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		boom := errors.New("pty: boom")
		rec.answer(outcome(attachkeys.Detach), runResult{err: boom})
		picker := stagePicker(t, "blog-c3d4")

		if err := openSession(contextCommand(), "api-x7Kd9a"); !errors.Is(err, boom) {
			t.Errorf("openSession = %v, want the pick's %v", err, boom)
		}
		if len(picker.failed) != 1 {
			t.Errorf("pickers = %d, want the one the pick came from", len(picker.failed))
		}
	})

	t.Run("a picker that fails returns its error", func(t *testing.T) {
		_, rec := stageAttach(t, "api-x7Kd9a")
		rec.answer(outcome(attachkeys.Detach))
		picker := stagePicker(t)
		picker.err = errors.New("list sessions: boom")

		if err := openSession(contextCommand(), "api-x7Kd9a"); !errors.Is(err, picker.err) {
			t.Errorf("openSession = %v, want the picker's %v", err, picker.err)
		}
	})

	t.Run("a pick inside a session with no runner execs its switch and ends the loop", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a", "blog-c3d4")
		rec.answer(outcome(attachkeys.Detach))
		picker := stagePicker(t, "blog-c3d4")
		picker.onOpen = func() { fake.SetCurrent("api-x7Kd9a") }

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if len(rec.runs) != 1 || len(rec.execs) != 1 || rec.execs[0].argv[1] != "blog-c3d4" {
			t.Errorf("runs %+v, execs %+v; want the first attach run and the pick exec'd", ranSessions(rec), rec.execs)
		}
	})
}

// A kill key kills as the picker's k does, but for a session
// already gone, which counts as killed.
func TestAskedKiller_KillsAsTheKillKeyMeansIt(t *testing.T) {
	asked := func(fake *backendtest.Fake) pickerKiller {
		return askedKiller(context.Background(), fake)
	}

	t.Run("the session goes, its index entry with it", func(t *testing.T) {
		fake := backendtest.New()
		fake.Add(backend.Session{Name: "api-x7Kd9a"})
		stateDir := seedSessionsJSON(t, `{"version":2,"sessions":[{"name":"api-x7Kd9a","label":"work"}]}`)

		if err := asked(fake).KillSession(tui.Session{Name: "api-x7Kd9a"}, false); err != nil {
			t.Fatalf("KillSession: %v", err)
		}
		if alive, _ := fake.Exists(context.Background(), "api-x7Kd9a"); alive {
			t.Error("the session outlived the kill")
		}
		assertIndexLacks(t, stateDir, "api-x7Kd9a")
	})

	t.Run("a refusal is worded as portal kill words it", func(t *testing.T) {
		fake := backendtest.New()
		fake.Add(backend.Session{Name: "api-x7Kd9a"})
		isolateStateDir(t)
		fake.Fail(backendtest.OpKill, backend.ErrTimeout)

		err := asked(fake).KillSession(tui.Session{Name: "api-x7Kd9a"}, false)
		if want := "session api-x7Kd9a is not answering; the kill may still land"; err == nil || err.Error() != want {
			t.Errorf("KillSession = %v, want %q", err, want)
		}
	})

	t.Run("a session already gone counts as killed: its entry goes, and nothing flashes", func(t *testing.T) {
		stateDir := seedSessionsJSON(t, `{"version":2,"sessions":[{"name":"api-x7Kd9a","label":"work"}]}`)

		if err := asked(backendtest.New()).KillSession(tui.Session{Name: "api-x7Kd9a"}, false); err != nil {
			t.Errorf("KillSession = %v, want nil: the key's intent is met", err)
		}
		assertIndexLacks(t, stateDir, "api-x7Kd9a")
	})

	t.Run("a gone session whose entry can't be removed says so", func(t *testing.T) {
		blockStateDir(t)

		err := asked(backendtest.New()).KillSession(tui.Session{Name: "api-x7Kd9a"}, false)
		if want := "killed api-x7Kd9a, but could not remove it from the session index"; err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("KillSession = %v, want %q", err, want)
		}
	})

	t.Run("a name held under another spelling is still refused", func(t *testing.T) {
		fake := backendtest.New()
		isolateStateDir(t)
		fake.Fail(backendtest.OpKill, &backend.HeldAsError{Held: "API-x7Kd9a"})

		err := asked(fake).KillSession(tui.Session{Name: "api-x7Kd9a"}, false)
		if want := "No session found: api-x7Kd9a; did you mean API-x7Kd9a?"; err == nil || err.Error() != want {
			t.Errorf("KillSession = %v, want %q", err, want)
		}
	})
}

func assertIndexLacks(t *testing.T, stateDir, name string) {
	t.Helper()
	idx, err := sessionindex.Read(stateDir)
	if err != nil {
		t.Fatalf("read index: %v", err)
	}
	if _, ok := idx.Lookup(name); ok {
		t.Errorf("index = %+v, want %s's entry gone", idx.Entries(), name)
	}
}

// pickerStep is a key typed in a picker, and whether what it asks of the
// backend is run and its answer delivered, as the program would.
type pickerStep struct {
	key   tea.KeyPressMsg
	lands bool
}

func typed(r rune) pickerStep        { return pickerStep{key: tea.KeyPressMsg{Code: r, Text: string(r)}} }
func typedCode(code rune) pickerStep { return pickerStep{key: tea.KeyPressMsg{Code: code}} }
func typedAndLanded(r rune) pickerStep {
	return pickerStep{key: tea.KeyPressMsg{Code: r, Text: string(r)}, lands: true}
}

// realPickers runs each picker Portal opens for real but for the terminal:
// its rows are the backend's sessions as the picker lists them, and each
// picker in turn types its script. It records what each picker shows once
// its rows land, and after each of its keys.
type realPickers struct {
	scripts [][]pickerStep
	// opened is each picker's frame once its rows land; shown, its frames
	// after each key.
	opened []string
	shown  [][]string
	// landed, if set, runs once each picker's rows have landed, before its
	// keys.
	landed func()
}

// pickerRest is how long the keys that act on a session rest as a picker opens on the
// one just left, and rested the user waiting for that.
const pickerRest = 300 * time.Millisecond

var rested = pickerStep{}

func stageRealPickers(t *testing.T, b backend.Backend, scripts ...[]pickerStep) *realPickers {
	t.Helper()
	t.Setenv("PORTAL_PROJECTS_FILE", filepath.Join(t.TempDir(), "projects.json"))
	t.Setenv("PORTAL_ALIASES_FILE", filepath.Join(t.TempDir(), "aliases"))
	// A pinned theme paints from the first frame, with no terminal to answer
	// the light/dark query.
	setConfigFile(t, `{"theme":"nord"}`)
	setPrefsFile(t, "")
	p := &realPickers{scripts: scripts}
	withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
		n := len(p.opened)
		if n == len(p.scripts) {
			t.Fatalf("picker %d opened, want %d", n+1, len(p.scripts))
		}
		sessions, err := pickerLister{ctx: context.Background(), b: b}.ListSessions()
		if err != nil {
			t.Fatalf("list sessions: %v", err)
		}
		var model tea.Model = m
		model, _ = model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		model, _ = model.Update(tui.SessionsMsg{Sessions: sessions})
		catalog, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Load()
		if err != nil {
			t.Fatalf("read the projects: %v", err)
		}
		model, _ = model.Update(tui.ProjectsLoadedMsg{Projects: catalog.Projects})
		p.opened = append(p.opened, frameOf(model))
		p.shown = append(p.shown, nil)
		if p.landed != nil {
			p.landed()
		}
		for _, step := range p.scripts[n] {
			if step.key.Code == 0 {
				time.Sleep(pickerRest)
				continue
			}
			var cmd tea.Cmd
			model, cmd = model.Update(step.key)
			if step.lands {
				model, _ = model.Update(cmd())
			}
			p.shown[n] = append(p.shown[n], frameOf(model))
		}
		return model, nil
	})
	return p
}

func frameOf(model tea.Model) string {
	return ansi.Strip(model.(tui.Model).View().Content)
}

// stageKillKey is stageSnoozable with the attach of api ended by the kill key pressed, its
// agent at work where atWork is. open runs the line that attaches it, for its stderr.
func stageKillKey(t *testing.T, key attachkeys.Action, atWork bool) (fake *backendtest.Fake, rec *attachRecorder, open func(args ...string) string) {
	t.Helper()
	fake, dir, rec := stageSnoozable(t)
	rec.answer(outcome(key))
	if atWork {
		stageAgents(t, dir, agents.Records{killKeyed: heardRecord(programstatus.Working, joinCreated, suspendedProgram(t))})
	}
	return fake, rec, func(args ...string) string {
		t.Helper()
		_, stderr, err := runRootCmd(t, append([]string{"open"}, args...)...)
		if err != nil {
			t.Errorf("open = %v, want nil", err)
		}
		return stderr.String()
	}
}

const (
	killKeyed = "api-x7Kd9a"
	// killPrompt titles the prompt of a kill that asks.
	killPrompt = "Kill session?"
)

func assertHeld(t *testing.T, fake *backendtest.Fake, want bool) {
	t.Helper()
	if _, held := fake.Held(killKeyed); held != want {
		t.Errorf("the session is running %v, want %v", held, want)
	}
}

func TestAttach_KillKey(t *testing.T) {
	runInBubble(t, "the picker opens killing it, unasked", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, false)
		pickers := stageRealPickers(t, fake, []pickerStep{typed('q')})
		open(killKeyed)
		if assertHeld(t, fake, false); strings.Contains(pickers.opened[0], killPrompt) || len(rec.runs) != 1 {
			t.Errorf("after %d attaches the picker shows\n%s\nwant its list", len(rec.runs), pickers.opened[0])
		}
	})

	runInBubble(t, "one gone already leaves the picker nothing to ask or tell", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, false)
		rec.results[0].ended = func() { fake.Remove(killKeyed) }
		pickers := stageRealPickers(t, fake, []pickerStep{typed('q')})
		if said := open(killKeyed); said != "" || strings.Contains(pickers.opened[0], killPrompt) || strings.Contains(pickers.opened[0], "No session found") {
			t.Errorf("saying %q, the picker shows\n%s", said, pickers.opened[0])
		}
	})

	// In no bubble, whose time stands still while the program at work runs.
	t.Run("one at work is asked about there, and y kills it, the picker staying", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, true)
		pickers := stageRealPickers(t, fake, []pickerStep{rested, typedAndLanded('y'), typed('q')})
		open(killKeyed)
		assertHeld(t, fake, false)
		for _, want := range []string{killPrompt, "api work", "y kill   esc cancel"} {
			if !strings.Contains(pickers.opened[0], want) {
				t.Errorf("the picker shows no %q:\n%s", want, pickers.opened[0])
			}
		}
		if afterY := pickers.shown[0][0]; strings.Contains(afterY, killPrompt) || !strings.Contains(afterY, "blog-c3d4") || len(rec.runs) != 1 {
			t.Errorf("after y the picker shows, want its list:\n%s", afterY)
		}
	})

	t.Run("and Esc goes back into it", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, true)
		rec.answer(outcome(attachkeys.DetachToShell))
		stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEscape)})
		open(killKeyed)
		if assertHeld(t, fake, true); !slices.Equal(ranSessions(rec), []string{killKeyed, killKeyed}) {
			t.Errorf("attached %q, want it again", ranSessions(rec))
		}
	})

	t.Run("Esc on one killed elsewhere meanwhile reopens the picker, worded as kill words it", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, true)
		pickers := stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEscape)}, []pickerStep{typed('q')})
		pickers.landed = func() {
			if len(pickers.opened) == 1 {
				fake.Remove(killKeyed)
				forgetEntry(t, killKeyed)
			}
		}
		open(killKeyed)
		if len(pickers.opened) != 2 || !strings.Contains(pickers.opened[1], "No session found: api") || len(rec.runs) != 1 {
			t.Errorf("%d pickers after %d attaches, the last:\n%s\nwant a second, saying the session is gone", len(pickers.opened), len(rec.runs), pickers.opened[len(pickers.opened)-1])
		}
	})

	t.Run("unsure of the session, the picker opens on why, with no prompt", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.Kill, true)
		refused := fmt.Errorf("kill refused: %w", runner.ErrUnconfirmed)
		rec.results[0].out.Err = refused
		pickers := stageRealPickers(t, fake, []pickerStep{typed('q')})
		open(killKeyed)
		if opened := pickers.opened[0]; !strings.Contains(opened, refused.Error()) || strings.Contains(opened, killPrompt) {
			t.Errorf("the picker shows, want %q and no prompt:\n%s", refused, opened)
		}
		assertHeld(t, fake, true)
	})
}

// forgetEntry takes name out of the session index, as a kill elsewhere does.
func forgetEntry(t *testing.T, name string) {
	t.Helper()
	if _, err := sessionindex.Update(os.Getenv("PORTAL_STATE_DIR"), "cli", func(idx *sessionindex.Index) error {
		idx.Remove(name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAttach_KillToShellKey(t *testing.T) {
	const kept = "Killed api work. It's under Killed for a week.\n"

	runInBubble(t, "the session is killed and Portal exits in its directory, saying where it went, no picker drawn", func(t *testing.T) {
		fake, _, open := stageKillKey(t, attachkeys.KillToShell, false)
		stageRealPickers(t, fake)
		cwdFile, moved := filepath.Join(t.TempDir(), "cwd"), t.TempDir()
		fake.SetWorkDir(killKeyed, moved)
		if said := open("--cwd-file", cwdFile, killKeyed); said != kept {
			t.Errorf("stderr = %q, want %q", said, kept)
		}
		assertHeld(t, fake, false)
		if left, err := os.ReadFile(cwdFile); err != nil || string(left) != moved {
			t.Errorf("the shell is left in %q, %v; want where its work ran, %q", left, err, moved)
		}
	})

	runInBubble(t, "one that fails says why as Portal exits, and nothing of where it went", func(t *testing.T) {
		fake, _, open := stageKillKey(t, attachkeys.KillToShell, false)
		stageRealPickers(t, fake)
		fake.Fail(backendtest.OpKill, backend.ErrTimeout)
		if said := open(killKeyed); !strings.Contains(said, "api work") || strings.Count(said, "\n") != 1 || strings.Contains(said, "Killed for a week") {
			t.Errorf("stderr = %q, want why once", said)
		}
	})

	runInBubble(t, "one gone already leaves nothing to do but go to the shell", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.KillToShell, false)
		rec.results[0].ended = func() { fake.Remove(killKeyed) }
		stageRealPickers(t, fake)
		if said := open(killKeyed); said != "" {
			t.Errorf("stderr = %q, want nothing", said)
		}
	})

	t.Run("one at work is asked about, and y kills it and goes to the shell, saying where it went", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.KillToShell, true)
		pickers := stageRealPickers(t, fake, []pickerStep{rested, typed('y')})
		said := open(killKeyed)
		if assertHeld(t, fake, false); said != kept || len(rec.runs) != 1 || !strings.Contains(pickers.opened[0], killPrompt) {
			t.Errorf("saying %q after %d attaches, the picker\n%s\nwant the question, then the shell", said, len(rec.runs), pickers.opened[0])
		}
	})

	t.Run("and Esc goes back into it", func(t *testing.T) {
		fake, rec, open := stageKillKey(t, attachkeys.KillToShell, true)
		stageRealPickers(t, fake, []pickerStep{rested, typedCode(tea.KeyEscape)})
		open(killKeyed)
		if assertHeld(t, fake, true); len(rec.runs) != 2 || rec.runs[1].Session != killKeyed {
			t.Errorf("%d attaches, want it attached again", len(rec.runs))
		}
	})

	t.Run("one the runner refused, unsure of the session, opens the picker on why, killing nothing", func(t *testing.T) {
		_, rec := stageAttach(t, killKeyed)
		refused := fmt.Errorf("kill refused: %w", runner.ErrUnconfirmed)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.KillToShell, Err: refused}})
		picker := stagePicker(t)
		if err := openSession(contextCommand(), killKeyed); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if !slices.Equal(picker.failed, []string{refused.Error()}) || !slices.Equal(picker.asks, []tui.SessionAsk{{}}) {
			t.Errorf("the picker opened to tell %q, asked for %v; want why alone", picker.failed, picker.asks)
		}
	})
}

func TestOpenTUI_APickWhoseSessionCantBeAttachedReopensThePicker(t *testing.T) {
	t.Run("one gone since the picker listed it brings the picker, worded as kill words it", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a")
		pickers := stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyEnter)}, []pickerStep{typed('q')})
		pickers.landed = func() {
			if len(pickers.opened) == 1 {
				_ = fake.Kill(context.Background(), "api-x7Kd9a")
			}
		}

		if err := openTUI(contextCommand(), pickerLanding{}, nil); err != nil {
			t.Fatalf("openTUI = %v, want the picker", err)
		}
		if len(pickers.opened) != 2 || !strings.Contains(pickers.opened[1], "No session found: api-x7Kd9a") {
			t.Errorf("pickers shown %d, the last:\n%s\nwant a second, saying the session is gone", len(pickers.opened), pickers.opened[len(pickers.opened)-1])
		}
		rec.assertNone(t)
	})

	t.Run("one whose attach fails other than for its session's fault returns the error", func(t *testing.T) {
		fake, rec := stageAttach(t, "api-x7Kd9a")
		boom := errors.New("pty: boom")
		rec.answer(runResult{err: boom})
		pickers := stageRealPickers(t, fake, []pickerStep{typedCode(tea.KeyEnter)})

		if err := openTUI(contextCommand(), pickerLanding{}, nil); !errors.Is(err, boom) {
			t.Errorf("openTUI = %v, want the attach's %v", err, boom)
		}
		if len(pickers.opened) != 1 {
			t.Errorf("pickers shown %d, want the first alone", len(pickers.opened))
		}
	})
}

// The picker an attach's end asks for, run for real but for the terminal.
func TestReopenPicker(t *testing.T) {
	const why = "session api-x7Kd9a is not answering; the kill may still land"

	reopen := func(t *testing.T) (opened tui.Model, picked string) {
		t.Helper()
		t.Setenv("PORTAL_PROJECTS_FILE", filepath.Join(t.TempDir(), "projects.json"))
		t.Setenv("PORTAL_ALIASES_FILE", filepath.Join(t.TempDir(), "aliases"))
		// A pinned theme paints from the first frame, with no terminal to
		// answer the light/dark query.
		setConfigFile(t, `{"theme":"nord"}`)
		fake := backendtest.New()
		fake.Add(backend.Session{Name: "api-x7Kd9a"})
		// A deferred bootstrap the first picker ran, which a reopened one
		// must not run again.
		cmd := contextCommand()
		cmd.SetContext(context.WithValue(cmd.Context(), deferredBootstrapKey, &deferredBootstrap{runner: nopRunner{}}))

		withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
			opened = m
			var model tea.Model = m
			model, _ = model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			model, _ = model.Update(tui.SessionsMsg{Sessions: []tui.Session{{Name: "api-x7Kd9a"}}})
			catalog, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Load()
			if err != nil {
				t.Fatalf("read the projects: %v", err)
			}
			model, _ = model.Update(tui.ProjectsLoadedMsg{Projects: catalog.Projects})
			opened = model.(tui.Model)
			model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			return model, nil
		})
		name, err := reopenPicker(cmd, fake, pickerLanding{failed: errors.New(why)})
		if err != nil {
			t.Fatalf("reopenPicker: %v", err)
		}
		return opened, name
	}

	t.Run("it opens saying why the attach before it failed", func(t *testing.T) {
		opened, _ := reopen(t)

		if view := ansi.Strip(opened.View().Content); !strings.Contains(view, why) {
			t.Errorf("the picker shows no %q:\n%s", why, view)
		}
	})

	t.Run("it is the plain picker: no filter, search, command or bootstrap", func(t *testing.T) {
		opened, _ := reopen(t)

		if state := opened.SessionListFilterState(); state != list.Unfiltered {
			t.Errorf("filter state = %v, want unfiltered: a filter or a search reached it", state)
		}
		if opened.StartingSession() {
			t.Error("it opened on the new-session card")
		}
		if opened.Bootstrapping() || opened.ActivePage() != tui.PageSessions {
			t.Errorf("bootstrapping %v, page %v; want the list with no bootstrap behind it", opened.Bootstrapping(), opened.ActivePage())
		}
	})

	t.Run("it returns the pick", func(t *testing.T) {
		if _, picked := reopen(t); picked != "api-x7Kd9a" {
			t.Errorf("pick = %q, want api-x7Kd9a", picked)
		}
	})
}

func TestAttach_KeyConfig(t *testing.T) {
	const altX, altD = "\x1bx", "\x1bd"

	scans := func(t *testing.T, cfg runner.Config, read string) (attachkeys.Action, bool) {
		t.Helper()
		_, action, found := cfg.Scanner.Scan([]byte(read))
		return action, found
	}

	t.Run("the attach watches for the keys config.json binds", func(t *testing.T) {
		setConfigFile(t, `{"keys":{"detach":"alt+x"}}`)
		_, rec := stageAttach(t, "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		cfg := rec.onlyRun(t)
		if action, found := scans(t, cfg, altX); !found || action != attachkeys.Detach {
			t.Errorf("alt+x scans as %v, %v; want detach", action, found)
		}
		if _, found := scans(t, cfg, altD); found {
			t.Error("alt+d is still bound after config.json moved detach to alt+x")
		}
	})

	t.Run("they are read at each attach", func(t *testing.T) {
		path := setConfigFile(t, `{"keys":{"detach":"alt+x"}}`)
		_, rec := stageAttach(t, "api-x7Kd9a")
		rec.answer(outcome(attachkeys.Detach))
		picker := stagePicker(t, "api-x7Kd9a")
		picker.onOpen = func() {
			if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if len(rec.runs) != 2 {
			t.Fatalf("attaches = %d, want 2", len(rec.runs))
		}
		if action, found := scans(t, rec.runs[1], altD); !found || action != attachkeys.Detach {
			t.Errorf("the second attach scans alt+d as %v, %v; want detach, its default once config.json binds nothing", action, found)
		}
	})

	t.Run("each warning is logged at WARN at each attach", func(t *testing.T) {
		sink := logtest.Install(t)
		const keys = `{"detach":"alt+D","kil":"alt+k"}`
		setConfigFile(t, `{"keys":`+keys+`}`)
		_, rec := stageAttach(t, "api-x7Kd9a")
		rec.answer(outcome(attachkeys.Detach))
		stagePicker(t, "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		_, warnings := attachkeys.Parse(json.RawMessage(keys))
		if len(warnings) != 2 {
			t.Fatalf("Parse gave %d warnings, want 2; the case is unarmed", len(warnings))
		}
		records := sink.Records().Matching("attach", "key config")
		if want := 2 * len(warnings); len(records) != want {
			t.Fatalf("key config records = %d, want %d: every warning at each of two attaches", len(records), want)
		}
		for i, r := range records {
			if r.Level != slog.LevelWarn {
				t.Errorf("record %d level = %v, want WARN", i, r.Level)
			}
			if got, want := r.AttrString(t, "detail"), warnings[i%len(warnings)].String(); got != want {
				t.Errorf("record %d detail = %q, want %q", i, got, want)
			}
			if got := r.AttrString(t, "session"); got != "api-x7Kd9a" {
				t.Errorf("record %d session = %q, want api-x7Kd9a", i, got)
			}
		}
		if action, found := scans(t, rec.runs[0], altD); !found || action != attachkeys.Detach {
			t.Errorf("alt+d scans as %v, %v; want detach, the default a bad binding falls back to", action, found)
		}
	})

	t.Run("a key configured for one action is no other's, whose default it was, and that is logged", func(t *testing.T) {
		sink := logtest.Install(t)
		setConfigFile(t, `{"keys":{"detach":"alt+z"}}`)
		_, rec := stageAttach(t, "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if action, found := scans(t, rec.onlyRun(t), "\x1bz"); !found || action != attachkeys.Detach {
			t.Errorf("alt+z scans as %v, %v; want detach", action, found)
		}
		r := sink.Records().Matching("attach", "key config").AtExactLevel(slog.LevelWarn).Only(t, "key config record")
		if got, want := r.AttrString(t, "detail"), "snooze has no key: its default, alt+z, is bound to detach"; got != want {
			t.Errorf("detail = %q, want %q", got, want)
		}
	})

	t.Run("a config.json that doesn't decode keeps the defaults, with a WARN that quotes none of it", func(t *testing.T) {
		sink := logtest.Install(t)
		path := setConfigFile(t, `{"keys":{"detach":"alt+x"},"agents":[{"name":"scribe","run":hush}]}`)
		_, rec := stageAttach(t, "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		r := sink.Records().Matching("attach", "key config").Only(t, "key config record")
		if r.Level != slog.LevelWarn {
			t.Errorf("level = %v, want WARN", r.Level)
		}
		if got, want := r.AttrString(t, "error"), "config: "+path+" is not valid JSON"; got != want {
			t.Errorf("error = %q, want %q, and nothing the decoder says", got, want)
		}
		for read, want := range map[string]attachkeys.Action{altD: attachkeys.Detach, "\x1bD": attachkeys.DetachToShell, "\x1bq": attachkeys.Kill} {
			if action, found := scans(t, rec.onlyRun(t), read); !found || action != want {
				t.Errorf("%q scans as %v, %v; want %v", read, action, found, want)
			}
		}
	})

	t.Run("keys that all parse log nothing", func(t *testing.T) {
		sink := logtest.Install(t)
		setConfigFile(t, `{"keys":{"kill":["alt+q","ctrl+o"]}}`)
		stageAttach(t, "api-x7Kd9a")

		if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		if got := sink.Records().Matching("attach", "key config"); len(got) != 0 {
			t.Errorf("key config records = %+v, want none", got)
		}
	})
}
