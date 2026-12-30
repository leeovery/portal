package capture_test

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/capture"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

func TestFakeSeamsAreInert(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-few")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-few): %v", err)
	}
	d := fx.Deps(darkBuiltinTheme(t))

	if err := d.Killer.KillSession(tui.Session{Name: "anything"}, false); err != nil {
		t.Errorf("Killer.KillSession returned %v, want nil (no-op)", err)
	}
	if err := d.Killer.DeleteKilled(tui.Session{Name: "anything"}); err != nil {
		t.Errorf("Killer.DeleteKilled returned %v, want nil (no-op)", err)
	}
	if err := d.AskedKiller.KillSession(tui.Session{Name: "anything"}, false); err != nil {
		t.Errorf("AskedKiller.KillSession returned %v, want nil (no-op)", err)
	}
	if err := d.Labeller.SetLabel("a", "b"); err != nil {
		t.Errorf("Labeller.SetLabel returned %v, want nil (no-op)", err)
	}
	if _, err := d.Creator.CreateFromDir("/x", nil); err != nil {
		t.Errorf("Creator.CreateFromDir returned %v, want nil (no-op)", err)
	}

	if body, err := d.History.History(context.Background(), "orchard-pipeline-code-based", 0); err != nil || len(body) == 0 {
		t.Errorf("History returned (%q, %v), want canned data", body, err)
	}
}

// The refusal wording is never seeded: the fixture types into the real rename
// modal, so the frame carries whatever the production band composes.
func TestSessionsRenameRefusedLabelFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-rename-refused-label")
	if err != nil {
		t.Fatalf("FixtureByName: %v", err)
	}
	if got := fx.Deps(darkBuiltinTheme(t)).Capture.Flash; got != "" {
		t.Errorf("Deps().Capture.Flash = %q, want empty — the refusal must be typed, not seeded", got)
	}

	m := fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
	frame := ansi.Strip(m.View().Content)
	if want := sessionindex.ErrLabelUnprintable.Error(); !strings.Contains(frame, want) {
		t.Errorf("captured frame is missing the refusal %q:\n%s", want, frame)
	}
	if !strings.Contains(frame, "orchard-pipeline-code-based") || strings.Contains(frame, "Rename session") {
		t.Errorf("want the rows back under the band with the modal closed:\n%s", frame)
	}
}

func searchResultsFrame(t *testing.T, keys ...tea.KeyPressMsg) string {
	t.Helper()
	frame, _ := searchResultsFrameModel(t, keys...)
	return frame
}

// searchResultsFrameModel returns the settled model beside its frame, so an
// assertion about the state a keystroke reached is not left to the frame text,
// which under a committed filter carries no mode indicator.
func searchResultsFrameModel(t *testing.T, keys ...tea.KeyPressMsg) (string, tui.Model) {
	t.Helper()

	fx, err := capture.FixtureByName("sessions-search-results")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-search-results): %v", err)
	}

	var model tea.Model = fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
	for _, key := range keys {
		var cmd tea.Cmd
		model, cmd = model.Update(key)
		model = settleCommands(model, cmd, 0)
	}
	settled := model.(tui.Model)
	return ansi.Strip(settled.View().Content), settled
}

// settleCommands drives a command and whatever it returns back through Update,
// so a regroup whose filter pass is an async command is settled before the rows
// are read — as the running tea program settles it for the live capture.
func settleCommands(model tea.Model, cmd tea.Cmd, depth int) tea.Model {
	if cmd == nil || depth >= 8 {
		return model
	}
	msg := cmd()
	if msg == nil {
		return model
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			model = settleCommands(model, c, depth+1)
		}
		return model
	}
	model, next := model.Update(msg)
	return settleCommands(model, next, depth+1)
}

func TestSessionsSearchResultsFixture(t *testing.T) {
	t.Run("it builds a search-opened model landing on the list with the term committed", func(t *testing.T) {
		fx, err := capture.FixtureByName("sessions-search-results")
		if err != nil {
			t.Fatalf("FixtureByName(sessions-search-results): %v", err)
		}

		deps := fx.Deps(darkBuiltinTheme(t))
		if deps.Search == nil {
			t.Fatal("Deps().Search is nil; the fixture does not open the picker through a search form")
		}
		if got, want := deps.Search.Term, "port"; got != want {
			t.Errorf("Deps().Search.Term = %q, want %q", got, want)
		}

		m := fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
		}
		if deps.InitialMode != prefs.ModeByState {
			t.Errorf("the fixture opens %q, want %q", deps.InitialMode, prefs.ModeByState)
		}
	})

	t.Run("it narrows the list to the containment set", func(t *testing.T) {
		frame := searchResultsFrame(t)
		for _, name := range []string{"portal-a1b2", "api-work", "legacy-port-shim", "portal-notes"} {
			if !strings.Contains(frame, name) {
				t.Errorf("the frame is missing the matching session %q:\n%s", name, frame)
			}
		}
		if strings.Contains(frame, "lumen-sync-engine") {
			t.Errorf("the frame carries lumen-sync-engine, which matches neither field — the list is not narrowed:\n%s", frame)
		}
	})

	t.Run("it draws the same frame whatever the process's home directory", func(t *testing.T) {
		want := searchResultsFrame(t)
		for _, home := range []string{t.TempDir(), "", "/", "/home/user/", "/home/user"} {
			t.Setenv("HOME", home)
			if got := searchResultsFrame(t); got != want {
				t.Errorf("under HOME=%q the frame differs — the fixture's home must come through Deps, never the environment:\n%s", home, got)
			}
		}
	})

	t.Run("it keeps one list in every order", func(t *testing.T) {
		want := searchResultsFrame(t)
		for range 2 {
			if got := searchResultsFrame(t, tea.KeyPressMsg{Code: 's', Text: "s"}); got != want {
				t.Errorf("another order drew the results\n%s\nwant them as they were\n%s", got, want)
			}
		}
	})
}
