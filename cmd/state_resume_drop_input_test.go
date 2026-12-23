package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/sourceguardtest"
	"github.com/leeovery/portal/internal/themetest"
	"github.com/leeovery/portal/internal/tui"
	"github.com/leeovery/portal/internal/xdg"
)

// opened is the payload the hand-off that puts the confirmation up carries.
func opened(p resumeChainPayload) resumeChainPayload {
	p = onScreen(p, resumeScreenDiscard)
	p.DropInput = true
	return p
}

func assertArgvCarriesDropInput(t *testing.T, argv []string, want bool) {
	t.Helper()
	if got := slices.Contains(argv, flagArg(resumeFlagDropInput)); got != want {
		t.Errorf("hand-off argv = %q, carries %s = %v, want %v", argv, flagArg(resumeFlagDropInput), got, want)
	}
}

// dropDraw runs one draw whose theme resolution honours the drop the way
// tui.ResolvePaneTheme does — the appearance query first, then the drop — with
// every step landing in one shared sequence.
type dropDraw struct {
	calls     []string
	dropErr   error
	handed    []bool
	execArgs  []string
	execCalls int
	stdout    bytes.Buffer
	sink      *logtest.Sink
}

type sequencedWriter struct{ d *dropDraw }

func (w sequencedWriter) Write(p []byte) (int, error) {
	w.d.calls = append(w.d.calls, "write")
	return w.d.stdout.Write(p)
}

func runDropDraw(t *testing.T, payload resumeChainPayload, dropErr error) *dropDraw {
	t.Helper()
	logger, sink := logtest.NewCaptureLogger(t)
	d := &dropDraw{dropErr: dropErr, sink: sink}
	th := themetest.DefaultDark(t)
	cfg := resumeDrawConfig{
		resumeChainPayload: payload,
		Stdout:             sequencedWriter{d: d},
		Logger:             logger,
		Size:               fixedSize(100, 30),
		Now:                testClockAtEpoch,
		CatchSIGTERM:       func() {},
		DisableEcho:        func() error { return nil },
		ResolveTheme: func(_ bool, _ int, dropInput func() (int, error)) (tui.PaneAppearance, error) {
			d.calls = append(d.calls, "appearance-query")
			d.handed = append(d.handed, dropInput != nil)
			if dropInput == nil {
				return tui.PaneAppearance{Theme: th}, nil
			}
			_, err := dropInput()
			return tui.PaneAppearance{Theme: th}, err
		},
		DropInputQueue: func() (int, error) {
			d.calls = append(d.calls, "drop")
			return 0, d.dropErr
		},
		ExecSelf: func(_ string, args []string) {
			d.calls = append(d.calls, "exec")
			d.execArgs = args
			d.execCalls++
		},
	}
	if err := runResumeDraw(cfg); err != nil {
		t.Fatalf("runResumeDraw() error = %v", err)
	}
	return d
}

func (d *dropDraw) drops() int {
	n := 0
	for _, c := range d.calls {
		if c == "drop" {
			n++
		}
	}
	return n
}

func (d *dropDraw) painted() string {
	return strings.TrimPrefix(d.stdout.String(), hydrateAltScreenEnter+resumeCursorHome)
}

func openingPayload() resumeChainPayload {
	return opened(samplePayload())
}

func TestResumeDropInput_HandOffs(t *testing.T) {
	t.Run("it opens the confirmation with the drop flag set", func(t *testing.T) {
		payload := reportedPayload(resumeScreenPanel)

		probe := answered(t, payload, "d")

		assertHandOff(t, probe, opened(payload))
		i := slices.Index(probe.execArgs, flagArg(resumeFlagScreen))
		if i < 0 || i+1 >= len(probe.execArgs) || probe.execArgs[i+1] != resumeScreenDiscard {
			t.Errorf("hand-off argv = %q, want --%s %s", probe.execArgs, resumeFlagScreen, resumeScreenDiscard)
		}
		assertArgvCarriesDropInput(t, probe.execArgs, true)
	})

	t.Run("no other hand-off in the waiter carries the drop flag", func(t *testing.T) {
		cases := []struct {
			name string
			run  func(t *testing.T) *resumeWaitProbe
		}{
			{"y on the confirmation", func(t *testing.T) *resumeWaitProbe {
				return answered(t, reportedPayload(resumeScreenDiscard), "y")
			}},
			{"Escape on the confirmation", func(t *testing.T) *resumeWaitProbe {
				return backOut(t, reportedPayload(resumeScreenDiscard))
			}},
			{"Enter whose marker will not clear", func(t *testing.T) *resumeWaitProbe {
				var probe resumeWaitProbe
				probe.clearErr = errors.New("marker refused")
				answerEnter(t, &probe, reportedPayload(resumeScreenPanel))
				return &probe
			}},
			{"a settle redraw of the confirmation", func(t *testing.T) *resumeWaitProbe {
				payload := drawnPayload()
				payload.Screen = resumeScreenDiscard
				h := startResumeResize(t, payload, resizedSize)
				h.elapse(h.resize())
				if err := h.wait(); err != nil {
					t.Fatalf("runResumeWait() error = %v", err)
				}
				return h.probe
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				probe := tc.run(t)
				if probe.execCalls != 1 {
					t.Fatalf("ExecSelf called %d times, want exactly 1", probe.execCalls)
				}
				assertArgvCarriesDropInput(t, probe.execArgs, false)
			})
		}
	})

	t.Run("only the confirmation's opening and the park set the drop flag", func(t *testing.T) {
		var setters []string
		for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
			ast.Inspect(source.File, func(n ast.Node) bool {
				fn, ok := n.(*ast.FuncDecl)
				if !ok {
					return true
				}
				if setsDropInputTrue(fn) {
					setters = append(setters, fn.Name.Name)
				}
				return false
			})
		}
		if want := []string{"parkedPayload", "resumeOpenDiscardConfirm"}; !slices.Equal(setters, want) {
			t.Errorf("functions setting DropInput true = %q, want %q", setters, want)
		}
	})
}

func setsDropInputTrue(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "DropInput" && i < len(node.Rhs) && isTrueIdent(node.Rhs[i]) {
					found = true
				}
			}
		case *ast.KeyValueExpr:
			if key, ok := node.Key.(*ast.Ident); ok && key.Name == "DropInput" && isTrueIdent(node.Value) {
				found = true
			}
		}
		return true
	})
	return found
}

func isTrueIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "true"
}

func TestResumeDropInput_Draw(t *testing.T) {
	t.Run("it drops the input queue after the theme resolves and before it paints", func(t *testing.T) {
		d := runDropDraw(t, openingPayload(), nil)

		want := []string{"appearance-query", "drop", "write", "write", "write", "exec"}
		if !slices.Equal(d.calls, want) {
			t.Errorf("draw sequence = %q, want %q", d.calls, want)
		}
		if d.drops() != 1 {
			t.Errorf("the drop ran %d times, want exactly 1", d.drops())
		}
	})

	t.Run("it drops nothing when the flag is unset", func(t *testing.T) {
		cases := []struct {
			name    string
			payload func() resumeChainPayload
		}{
			{"panel draw", samplePayload},
			{"resize redraw of the confirmation", func() resumeChainPayload {
				p := drawnPayload()
				p.Screen = resumeScreenDiscard
				return p
			}},
			{"report redraw", func() resumeChainPayload { return reportedPayload(resumeScreenPanel) }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := runDropDraw(t, tc.payload(), errors.New("must not be reached"))

				if d.drops() != 0 {
					t.Errorf("the drop ran %d times, want 0", d.drops())
				}
				if !slices.Equal(d.handed, []bool{false}) {
					t.Errorf("theme resolution handed a drop = %v, want one resolution handed nil", d.handed)
				}
			})
		}
	})

	t.Run("it clears the drop flag from the hand-off", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  error
		}{{"drop succeeded", nil}, {"drop failed", errors.New("ioctl refused")}} {
			t.Run(tc.name, func(t *testing.T) {
				d := runDropDraw(t, openingPayload(), tc.err)

				if d.execCalls != 1 {
					t.Fatalf("ExecSelf called %d times, want exactly 1", d.execCalls)
				}
				if len(d.execArgs) < 3 || d.execArgs[2] != resumeWaitSubcommand {
					t.Fatalf("exec argv = %q, want a %s invocation", d.execArgs, resumeWaitSubcommand)
				}
				assertArgvCarriesDropInput(t, d.execArgs, false)
			})
		}
	})

	t.Run("it paints the waiting panel with the reason when the drop fails", func(t *testing.T) {
		const reason = "can't clear pending input: inappropriate ioctl for device"
		d := runDropDraw(t, openingPayload(), fmt.Errorf("could not clear pending input: %w", syscall.ENOTTY))

		want := tui.RenderResumePanel(tui.ResumeScreen{
			Command: samplePayload().Command,
			Report:  reason,
			Width:   100,
			Height:  30,
			Theme:   themetest.DefaultDark(t),
		})
		if got := d.painted(); got != want {
			t.Errorf("painted bytes differ from the reported waiting panel\n got: %q\nwant: %q", got, want)
		}

		exe, err := resumeChainExe()
		if err != nil {
			t.Fatalf("resumeChainExe() error = %v", err)
		}
		next := samplePayload()
		next.Report = reason
		next.Width, next.Height = 100, 30
		next.InputArriving = true
		if wantArgv := resumeChainArgv(exe, resumeWaitSubcommand, next); !slices.Equal(d.execArgs, wantArgv) {
			t.Errorf("exec argv = %q, want a waiter on the panel carrying the report %q", d.execArgs, wantArgv)
		}
	})

	t.Run("it paints the waiting panel with the whole row when input kept arriving", func(t *testing.T) {
		const reason = "can't clear pending input: input kept arriving"
		d := runDropDraw(t, openingPayload(), fmt.Errorf("could not clear pending input: %w", errInputKeptArriving))

		want := tui.RenderResumePanel(tui.ResumeScreen{
			Command: samplePayload().Command,
			Report:  reason,
			Width:   100,
			Height:  30,
			Theme:   themetest.DefaultDark(t),
		})
		if got := d.painted(); got != want {
			t.Errorf("painted bytes differ from the reported waiting panel\n got: %q\nwant: %q", got, want)
		}
		if !strings.Contains(ansi.Strip(d.painted()), reason) {
			t.Errorf("the painted panel does not carry the whole row %q:\n%s", reason, ansi.Strip(d.painted()))
		}
		rec := d.sink.Records().AtOrAboveLevel(slog.LevelWarn).Only(t, "the refused drop's record")
		if rec.Msg != "clear pending input failed" {
			t.Errorf("WARN = %q, want the refused drop's record", rec.Msg)
		}
	})

	t.Run("it records the refused drop once, naming the pane and the whole error", func(t *testing.T) {
		dropErr := fmt.Errorf("could not clear pending input: %w", syscall.ENOTTY)
		d := runDropDraw(t, openingPayload(), dropErr)

		rec := d.sink.Records().AtOrAboveLevel(slog.LevelWarn).Only(t, "the refused drop's record")
		if rec.Msg != "clear pending input failed" {
			t.Errorf("WARN = %q, want the refused drop's record", rec.Msg)
		}
		if got := rec.AttrOrEmpty("session"); got != samplePayload().Session {
			t.Errorf("WARN session = %q, want %q", got, samplePayload().Session)
		}
		if got := rec.ErrorAttr(t, "error"); got.Error() != dropErr.Error() {
			t.Errorf("WARN error = %v, want %v", got, dropErr)
		}
	})

	t.Run("it records nothing when the drop succeeds", func(t *testing.T) {
		d := runDropDraw(t, openingPayload(), nil)

		if warned := d.sink.Records().AtOrAboveLevel(slog.LevelWarn); len(warned) != 0 {
			t.Errorf("records at or above WARN = %v, want none", warned)
		}
	})

	t.Run("it paints no confirmation when the drop fails", func(t *testing.T) {
		d := runDropDraw(t, openingPayload(), errors.New("ioctl refused"))

		confirmation := tui.RenderResumeDiscardConfirm(tui.ResumeScreen{
			Command: samplePayload().Command,
			Width:   100,
			Height:  30,
			Theme:   themetest.DefaultDark(t),
		})
		if d.painted() == confirmation {
			t.Fatal("the confirmation was painted over input the drop could not discard")
		}
		if strings.Contains(ansi.Strip(d.painted()), "Discard resume?") {
			t.Errorf("the painted screen carries the confirmation's title:\n%s", ansi.Strip(d.painted()))
		}
		assertArgvLacks(t, d.execArgs, resumeFlagScreen)
	})

	t.Run("it paints the confirmation unchanged when the drop succeeds", func(t *testing.T) {
		d := runDropDraw(t, openingPayload(), nil)

		want := tui.RenderResumeDiscardConfirm(tui.ResumeScreen{
			Command: samplePayload().Command,
			Width:   100,
			Height:  30,
			Theme:   themetest.DefaultDark(t),
		})
		if got := d.painted(); got != want {
			t.Errorf("painted bytes differ from the confirmation's\n got: %q\nwant: %q", got, want)
		}
	})

	t.Run("it consumes no byte on the drop path", func(t *testing.T) {
		d := runDropDraw(t, openingPayload(), errors.New("ioctl refused"))

		if i := slices.Index(d.calls, "drop"); i != 1 || d.calls[0] != "appearance-query" {
			t.Errorf("draw sequence = %q, want the appearance probe as the only stdin read and ahead of the drop", d.calls)
		}
	})
}

func TestPaneDrawTheme_HandsTheDropThrough(t *testing.T) {
	t.Setenv(xdg.PrefsFile.EnvVar, filepath.Join(t.TempDir(), "prefs.json"))

	t.Run("it runs the drop once and answers its error", func(t *testing.T) {
		refused := errors.New("ioctl refused")
		calls := 0
		_, err := sessionDrawTheme(samplePayload().Session)(true, 0, func() (int, error) {
			calls++
			return 0, refused
		})
		if calls != 1 {
			t.Errorf("the drop ran %d times, want exactly 1", calls)
		}
		if !errors.Is(err, refused) {
			t.Errorf("sessionDrawTheme() error = %v, want the drop's %v", err, refused)
		}
	})

	t.Run("it answers no error for a nil drop", func(t *testing.T) {
		if _, err := sessionDrawTheme(samplePayload().Session)(true, 0, nil); err != nil {
			t.Errorf("sessionDrawTheme() error = %v, want nil", err)
		}
	})
}

func TestStateResumeDrawCommand_DropInput(t *testing.T) {
	t.Run("it parses the drop flag on the draw", func(t *testing.T) {
		payload := openingPayload()
		var got resumeDrawConfig
		withFuncSeam(t, &resumeDrawRunFunc, func(cfg resumeDrawConfig) error {
			got = cfg
			return nil
		})

		resetRootCmd()
		rootCmd.SetOut(new(bytes.Buffer))
		errBuf := new(bytes.Buffer)
		rootCmd.SetErr(errBuf)
		rootCmd.SetArgs(resumeChainArgv("portal", resumeDrawSubcommand, payload)[1:])
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("executing the composed argv: %v\nstderr: %s", err, errBuf)
		}
		if got.resumeChainPayload != payload {
			t.Errorf("payload = %+v, want %+v", got.resumeChainPayload, payload)
		}
		if got.DropInputQueue == nil {
			t.Error("the draw was wired with no drop seam")
		}
	})

	t.Run("the waiter, which drops nothing, ignores the drop flag and still waits", func(t *testing.T) {
		want := openingPayload()
		var got resumeChainPayload
		withFuncSeam(t, &resumeWaitRunFunc, func(cfg resumeWaitConfig) error {
			got = cfg.resumeChainPayload
			return nil
		})

		if _, _, err := runRootCmd(t, resumeChainArgv("portal", resumeWaitSubcommand, want)[1:]...); err != nil {
			t.Fatalf("resume-wait refused --drop-input: %v", err)
		}
		if want.DropInput = false; got != want {
			t.Errorf("payload = %+v, want %+v", got, want)
		}
	})
}

// A second discard site would eat a keystroke the user meant after the
// confirmation went up, so input is discarded from one place in the chain. And
// a flush discards a terminal's reply unseen, leaving its question owed and
// the next hand-off waiting on it, so the one place reads what it discards.
func TestResumeInputDrain_DiscardsInputInExactlyOnePlace(t *testing.T) {
	t.Run("it discards input in exactly one place, and flushes it nowhere", func(t *testing.T) {
		_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources)

		var sites []string
		var flushIoctls []string
		for _, source := range sources {
			declared := map[*ast.Ident]bool{}
			for _, decl := range source.File.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gen.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						for _, name := range v.Names {
							declared[name] = name.Name == "resumeInputDrain"
						}
					}
				}
			}
			ast.Inspect(source.File, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.Ident:
					if node.Name == "resumeInputDrain" && !declared[node] {
						sites = append(sites, positionOf(source, node.Pos()))
					}
				case *ast.SelectorExpr:
					if slices.Contains([]string{"TIOCFLUSH", "TCFLSH", "TCIFLUSH", "TCIOFLUSH"}, node.Sel.Name) {
						flushIoctls = append(flushIoctls, positionOf(source, node.Pos()))
					}
				}
				return true
			})
		}

		if len(sites) != 1 {
			t.Errorf("resumeInputDrain is referenced at %q, want exactly one site", sites)
		}
		if len(flushIoctls) != 0 {
			t.Errorf("a tty input flush is issued at %q, want none: the drain reads what it discards", flushIoctls)
		}
	})
}

func positionOf(source sourceguardtest.ParsedSource, pos token.Pos) string {
	p := source.Position(pos)
	return fmt.Sprintf("%s:%d", p.Filename, p.Line)
}
