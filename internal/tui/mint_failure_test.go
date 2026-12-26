package tui_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/tui"
)

// userMessage is an error that is its user-facing text, as cmd's fatals are.
type userMessage string

func (m userMessage) Error() string { return string(m) }

// errUnsupportedFatal stands in for the fatal cmd maps a refused create to.
var errUnsupportedFatal error = userMessage("Portal can't use this zmx: the sessions it makes speak a protocol Portal doesn't")

// unsupportedFatal is the CreateFatal seam as cmd wires it: a create the backend
// refused as unsupported is the fatal, and nothing else is.
func unsupportedFatal(err error) error {
	if errors.Is(err, backend.ErrUnsupportedProtocol) {
		return errUnsupportedFatal
	}
	return nil
}

var errRefusedCreate = fmt.Errorf("create session %q: %w", "alpha-x", backend.ErrUnsupportedProtocol)

// warmCard is a picker past its bootstrap with the new-session card open, its mints
// failing with createErr.
func warmCard(t *testing.T, createErr error) tea.Model {
	t.Helper()
	return cardOver(t, tui.Deps{
		Lister:      &mockSessionLister{sessions: []tui.Session{}},
		Creator:     &mockSessionCreator{err: createErr},
		CreateFatal: unsupportedFatal,
		CWD:         "/tmp/cwd",
	})
}

// cardOver is a picker of deps told msgs and then the projects, with the
// new-session card opened over its list.
func cardOver(t *testing.T, deps tui.Deps, msgs ...tea.Msg) tea.Model {
	t.Helper()
	msgs = slices.Concat([]tea.Msg{tea.WindowSizeMsg{Width: 100, Height: 30}}, msgs,
		[]tea.Msg{tui.ProjectsLoadedMsg{Projects: twoProjects}, tea.KeyPressMsg{Code: 'n', Text: "n"}})
	model, _ := update(tui.Build(deps), msgs...)
	if !model.(tui.Model).StartingSession() {
		t.Fatal("n didn't open the new-session card")
	}
	return model
}

// mint presses Enter on the first folder and delivers the mint's answer.
func mint(t *testing.T, model tea.Model) (tea.Model, tea.Cmd) {
	t.Helper()
	model, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msg := runCmd(cmd)
	if msg == nil {
		t.Fatal("Enter issued no mint")
	}
	return model.Update(msg)
}

func visible(model tea.Model) string { return ansi.Strip(model.(tui.Model).View().Content) }

// A mint a zmx Portal can't talk to refused ends the run on the error frame,
// as a bootstrap's fatal does; any other failure is said in the card.
func TestMintFailure(t *testing.T) {
	// No loading step ran in a warm picker's process, so none is shown.
	t.Run("a refused create in a warm picker shows the fatal alone, and ends the run with it", func(t *testing.T) {
		model, _ := mint(t, warmCard(t, errRefusedCreate))

		got := model.(tui.Model)
		if got.ActivePage() != tui.PageLoading || !errors.Is(got.FatalError(), errUnsupportedFatal) {
			t.Fatalf("page %d, FatalError %v; want the error frame carrying the fatal", got.ActivePage(), got.FatalError())
		}
		assertFatalAlone(t, model)
		if _, cmd := model.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); runCmd(cmd) == nil {
			t.Error("q on the error frame issued nothing, want the quit")
		}
		if _, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); runCmd(cmd) != nil {
			t.Error("Enter on the error frame minted again")
		}
	})

	t.Run("a refused create in a picker whose loading page ran keeps its steps", func(t *testing.T) {
		deps := tui.Deps{
			Lister:           &mockSessionLister{sessions: []tui.Session{}},
			Creator:          &mockSessionCreator{err: errRefusedCreate},
			CreateFatal:      unsupportedFatal,
			CWD:              "/tmp/cwd",
			ProgressReceiver: tea.Cmd(func() tea.Msg { return tui.BootstrapProgressMsg{Index: 1} }),
		}
		var ran []tea.Msg
		for step := 1; step <= 6; step++ {
			if step == 5 {
				ran = append(ran, tui.BootstrapProgressMsg{Index: step, RestoreN: 1, RestoreM: 1})
			}
			ran = append(ran, tui.BootstrapProgressMsg{Index: step})
		}
		ran = append(ran, tui.LoadingMinElapsedMsg{}, tui.BootstrapCompleteMsg{})

		model, _ := mint(t, cardOver(t, deps, ran...))

		view := visible(model)
		for _, want := range []string{errUnsupportedFatal.Error(), "✓   " + tui.LabelCheckingZmx, "✓   " + tui.LabelStartingTheSaver, "✓   " + tui.LabelRestoringSessions} {
			if !strings.Contains(view, want) {
				t.Errorf("frame lacks %q:\n%s", want, view)
			}
		}
	})

	// A cold picker that waited out another Portal's bootstrap and owed none
	// of its own ran no step either.
	t.Run("a refused create in a picker whose loading page only waited shows the fatal alone", func(t *testing.T) {
		deps := tui.Deps{
			Lister:           &mockSessionLister{sessions: []tui.Session{}},
			Creator:          &mockSessionCreator{err: errRefusedCreate},
			CreateFatal:      unsupportedFatal,
			CWD:              "/tmp/cwd",
			ProgressReceiver: tea.Cmd(func() tea.Msg { return tui.BootstrapProgressMsg{Waiting: true} }),
		}
		model, _ := mint(t, cardOver(t, deps, tui.BootstrapProgressMsg{Waiting: true}, tui.LoadingMinElapsedMsg{}, tui.BootstrapCompleteMsg{}))

		assertFatalAlone(t, model)
	})

	t.Run("any other failure is said in the card, and the picker stays open", func(t *testing.T) {
		model, _ := mint(t, warmCard(t, errors.New("boom")))

		got := model.(tui.Model)
		if got.FatalError() != nil || !got.StartingSession() || got.Selected() != "" {
			t.Fatalf("FatalError %v, the card open %v, selected %q; want no fatal, the card, nothing attached", got.FatalError(), got.StartingSession(), got.Selected())
		}
		if want := "Portal couldn't start that session: boom"; !strings.Contains(visible(model), want) {
			t.Errorf("the card lacks %q:\n%s", want, visible(model))
		}
	})

	t.Run("with no fatal mapped, a refused create is said there too", func(t *testing.T) {
		deps := tui.Deps{Lister: &mockSessionLister{sessions: []tui.Session{}}, Creator: &mockSessionCreator{err: errRefusedCreate}}
		model, _ := mint(t, cardOver(t, deps))

		if got := model.(tui.Model).FatalError(); got != nil {
			t.Errorf("FatalError = %v, want none with no mapping", got)
		}
		if want := "Portal couldn't start that session: "; !strings.Contains(visible(model), want) {
			t.Errorf("the card lacks %q:\n%s", want, visible(model))
		}
	})

	t.Run("a refused create from the card ends the run on the fatal, the card gone", func(t *testing.T) {
		model := opened(t, cardFatalDeps(errRefusedCreate))
		model, _ = model.Update(pressEnter)
		model, cmd := model.Update(tui.BootstrapCompleteMsg{})
		model, _ = model.Update(runCmd(cmd))

		if got := model.(tui.Model); !errors.Is(got.FatalError(), errUnsupportedFatal) || got.StartingSession() {
			t.Errorf("FatalError = %v with the card open %v, want the fatal alone", got.FatalError(), got.StartingSession())
		}
		if view := visible(model); !strings.Contains(view, errUnsupportedFatal.Error()) {
			t.Errorf("the error frame lacks the fatal:\n%s", view)
		}
	})

	t.Run("any other from the card is said in it", func(t *testing.T) {
		model := opened(t, cardFatalDeps(errors.New("boom")))
		model, _ = model.Update(pressEnter)
		model, cmd := model.Update(tui.BootstrapCompleteMsg{})
		model, _ = model.Update(runCmd(cmd))

		if got := model.(tui.Model); got.FatalError() != nil || !got.StartingSession() {
			t.Errorf("FatalError = %v with the card open %v, want the card and no fatal", got.FatalError(), got.StartingSession())
		}
		if want := "Portal couldn't start that session: boom"; !strings.Contains(visible(model), want) {
			t.Errorf("the card lacks %q:\n%s", want, visible(model))
		}
	})
}

// cardFatalDeps opens the card over a bootstrap, each session it starts failing
// with err.
func cardFatalDeps(err error) tui.Deps {
	deps := commandDeps(&mockSessionCreator{err: err}, bootstrapping)
	deps.CreateFatal = unsupportedFatal
	return deps
}

// assertFatalAlone holds model's frame to the wordmark over the fatal and the
// quit hint: no progress bar and no step list.
func assertFatalAlone(t *testing.T, model tea.Model) {
	t.Helper()
	var rows []string
	for line := range strings.SplitSeq(visible(model), "\n") {
		if row := strings.TrimSpace(line); row != "" {
			rows = append(rows, row)
		}
	}
	if len(rows) < 3 {
		t.Fatalf("frame rows = %q, want the wordmark, the fatal and the quit hint", rows)
	}
	wordmark, footer := rows[:len(rows)-2], rows[len(rows)-2:]
	if footer[0] != errUnsupportedFatal.Error() || !strings.HasPrefix(footer[1], "q quit") {
		t.Errorf("frame ends %q, want the fatal, then the quit hint", footer)
	}
	if len(wordmark) != 5 {
		t.Errorf("frame draws %d rows above the fatal, want the wordmark's 5 alone:\n%s", len(wordmark), strings.Join(rows, "\n"))
	}
}
