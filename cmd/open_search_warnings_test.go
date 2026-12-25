package cmd

import (
	"bytes"
	"errors"
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/tui"
	"github.com/leeovery/portal/internal/warning"
)

// soakedWarnings are what a bootstrap warned of, short of failing.
func soakedWarnings() []warning.Warning {
	return []warning.Warning{
		{Lines: []string{"Portal's session saver is not running.", "Run portal doctor for details."}},
		{Lines: []string{"Saved state could not be restored."}},
	}
}

// wantWarningOutput is the CLI path's own rendering of the same warnings, which
// every other route must match byte for byte.
func wantWarningOutput(warnings []warning.Warning) string {
	var buf bytes.Buffer
	warning.WriteLines(&buf, warnings)
	return buf.String()
}

// searchTeardownModel drives a picker-routed search to the gate where its
// decision resolves, carrying the warnings its bootstrap left on the model.
func searchTeardownModel(t *testing.T, decide func() (tui.Session, error), warnings []warning.Warning) tui.Model {
	t.Helper()

	receiver := tea.Cmd(func() tea.Msg { return tui.BootstrapProgressMsg{Index: 1} })
	var model tea.Model = tui.Build(tui.Deps{
		Lister:           fakePickerLister(),
		ProgressReceiver: receiver,
		Search:           &tui.SearchForm{Term: "port", Decide: decide},
	})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model = driveLoadingGates(t, model, warnings)

	m, ok := model.(tui.Model)
	if !ok {
		t.Fatalf("model type = %T, want tui.Model", model)
	}
	return m
}

func TestWarningsOwedAtTeardown(t *testing.T) {
	warnings := soakedWarnings()

	assertOwed := func(t *testing.T, owed, want []warning.Warning, reason string) {
		t.Helper()
		got, wantRendered := wantWarningOutput(owed), wantWarningOutput(want)
		if got != wantRendered {
			t.Errorf("owed = %q, want %q — %s", got, wantRendered, reason)
		}
	}

	t.Run("it owes the buffered set when the loading gate quit on a named session", func(t *testing.T) {
		model := searchTeardownModel(t, func() (tui.Session, error) { return tui.Session{Name: "portal-a1b2"}, nil }, warnings)
		if !model.SearchAttached() {
			t.Fatal("model must record the search attach")
		}

		assertOwed(t, model.WarningsOwedAtTeardown(), warnings, "the attach paints no picker frame")
	})

	t.Run("it owes the buffered set when the loading gate quit on a failed session-list read", func(t *testing.T) {
		readErr := errors.New("no server running")
		model := searchTeardownModel(t, func() (tui.Session, error) { return tui.Session{}, readErr }, warnings)
		if !errors.Is(model.SearchError(), readErr) {
			t.Fatalf("SearchError() = %v, want %v", model.SearchError(), readErr)
		}

		assertOwed(t, model.WarningsOwedAtTeardown(), warnings, "the failed read paints no picker frame")
	})

	t.Run("it owes what the notice band shows until Esc dismisses it", func(t *testing.T) {
		model := searchTeardownModel(t, func() (tui.Session, error) { return tui.Session{}, nil }, warnings)
		if model.SearchAttached() || model.SearchError() != nil {
			t.Fatal("a picker decision records neither an attach nor an error")
		}

		assertOwed(t, model.WarningsOwedAtTeardown(), warnings, "no one has dismissed them")

		dismissed, _ := model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		assertOwed(t, dismissed.(tui.Model).WarningsOwedAtTeardown(), nil, "the user has read them")
	})

	t.Run("it owes nothing when no warnings accumulated", func(t *testing.T) {
		model := searchTeardownModel(t, func() (tui.Session, error) { return tui.Session{Name: "portal-a1b2"}, nil }, nil)

		assertOwed(t, model.WarningsOwedAtTeardown(), nil, "nothing was accumulated to owe")
	})

	t.Run("it owes the buffered set when the loading page was cancelled", func(t *testing.T) {
		receiver := tea.Cmd(func() tea.Msg { return tui.BootstrapProgressMsg{Index: 1} })
		var model tea.Model = tui.Build(tui.Deps{
			Lister:           fakePickerLister(),
			ProgressReceiver: receiver,
			Search:           &tui.SearchForm{Term: "port", Decide: func() (tui.Session, error) { return tui.Session{Name: "portal-a1b2"}, nil }},
		})
		model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model, _ = model.Update(tui.BootstrapCompleteMsg{Warnings: warnings})
		model, _ = model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		m := model.(tui.Model)
		if len(m.BufferedWarnings()) == 0 {
			t.Fatal("the cancelled loading page must still be holding its buffered warnings")
		}
		if m.SearchAttached() || m.SearchError() != nil {
			t.Fatal("a cancelled loading page records neither an attach nor an error")
		}

		assertOwed(t, m.WarningsOwedAtTeardown(), warnings, "no surface ever showed what the gate took")
	})

	t.Run("it owes the buffered set when the loading page was cancelled with the decision still in flight", func(t *testing.T) {
		receiver := tea.Cmd(func() tea.Msg { return tui.BootstrapProgressMsg{Index: 1} })
		var model tea.Model = tui.Build(tui.Deps{
			Lister:           fakePickerLister(),
			ProgressReceiver: receiver,
			Search:           &tui.SearchForm{Term: "port", Decide: func() (tui.Session, error) { return tui.Session{Name: "portal-a1b2"}, nil }},
		})
		model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model, _ = model.Update(tui.LoadingMinElapsedMsg{})
		// The decision command this returns is deliberately left unrun: the escape
		// the user takes from a backend too slow to answer it.
		model, decision := model.Update(tui.BootstrapCompleteMsg{Warnings: warnings})
		if decision == nil || model.(tui.Model).ActivePage() != tui.PageLoading {
			t.Fatal("both gates satisfied must dispatch the decision and hold the loading page")
		}

		model, _ = model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		m := model.(tui.Model)
		if m.SearchAttached() || m.SearchError() != nil {
			t.Fatal("an in-flight decision records neither an attach nor an error")
		}

		assertOwed(t, m.WarningsOwedAtTeardown(), warnings, "no surface ever showed what the gate took")
	})
}

func TestFinishTUI(t *testing.T) {
	t.Run("it writes the owed warnings once, before the connect", func(t *testing.T) {
		warnings := soakedWarnings()
		model := searchTeardownModel(t, func() (tui.Session, error) { return tui.Session{Name: "portal-a1b2"}, nil }, warnings)
		model = withCapturedBackground(t, model)

		var canvas, stderr bytes.Buffer
		var canvasAtConnect, warningsAtConnect string
		connector := &observingConnector{onConnect: func() {
			canvasAtConnect = canvas.String()
			warningsAtConnect = stderr.String()
		}}

		if err := finishTUI(model, connector, &canvas, &stderr); err != nil {
			t.Fatalf("finishTUI: %v", err)
		}

		want := wantWarningOutput(warnings)
		if warningsAtConnect != want {
			t.Errorf("warnings at connect = %q, want %q — the exec'd attach never returns", warningsAtConnect, want)
		}
		if stderr.String() != want {
			t.Errorf("stderr after teardown = %q, want %q — the owed set is written exactly once", stderr.String(), want)
		}
		if canvasAtConnect == "" {
			t.Error("nothing written to the canvas writer at connect, want the set-back — the attach leaves Portal's colour stuck otherwise")
		}
	})
}

// withCapturedBackground gives the model an original background differing from
// its canvas, which is what the restore's echo guard needs before it writes.
func withCapturedBackground(t *testing.T, m tui.Model) tui.Model {
	t.Helper()

	updated, _ := m.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}})
	next, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("model type = %T, want tui.Model", updated)
	}
	if next.OriginalBackground() == "" {
		t.Fatal("model must have captured an original background")
	}
	return next
}

// observingConnector reports what had already been written when the connect
// ran, standing in for the attach handoff that never returns.
type observingConnector struct {
	onConnect func()
}

func (c *observingConnector) Connect(string) error {
	c.onConnect()
	return nil
}

func TestFinishTUI_UnreadWarnings(t *testing.T) {
	t.Run("it writes the warnings a picker still showed at teardown", func(t *testing.T) {
		warnings := soakedWarnings()
		var model tea.Model = tui.Build(tui.Deps{Lister: fakePickerLister(), ProgressReceiver: idleBootstrap})
		model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model, _ = model.Update(tui.LoadingMinElapsedMsg{})
		model, _ = model.Update(tui.BootstrapCompleteMsg{Warnings: warnings})

		updated := model.(tui.Model)
		if updated.ActivePage() == tui.PageLoading {
			t.Fatal("both gates are satisfied; the loading page must have dismissed")
		}

		var canvas, stderr bytes.Buffer
		if err := finishTUI(updated, &observingConnector{onConnect: func() {}}, &canvas, &stderr); err != nil {
			t.Fatalf("finishTUI: %v", err)
		}

		if want := wantWarningOutput(warnings); stderr.String() != want {
			t.Errorf("stderr = %q, want %q — no one dismissed them", stderr.String(), want)
		}
	})

	t.Run("it writes the warnings the gate took when the loading page was cancelled", func(t *testing.T) {
		warnings := soakedWarnings()
		var model tea.Model = tui.Build(tui.Deps{Lister: fakePickerLister(), ProgressReceiver: idleBootstrap})
		model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model, _ = model.Update(tui.BootstrapCompleteMsg{Warnings: warnings})
		model, _ = model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		updated := model.(tui.Model)
		if updated.ActivePage() != tui.PageLoading {
			t.Fatalf("ActivePage() = %d, want PageLoading — the pad has not elapsed", updated.ActivePage())
		}

		var canvas, stderr bytes.Buffer
		if err := finishTUI(updated, &observingConnector{onConnect: func() {}}, &canvas, &stderr); err != nil {
			t.Fatalf("finishTUI: %v", err)
		}

		if want := wantWarningOutput(warnings); stderr.String() != want {
			t.Errorf("stderr = %q, want %q — the cancel left them on no surface", stderr.String(), want)
		}
	})
}
