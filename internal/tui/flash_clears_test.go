package tui

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/spawn"
)

// Each way the picker comes to raise a flash, by the message or key that does.
func TestEveryFlashClearsAfterThreeSeconds(t *testing.T) {
	opened := func(t *testing.T) Model {
		m := New(&rowActionLister{sessions: []Session{{Name: "alpha"}, {Name: "bravo"}}}, WithProjectStore(stubProjectStore{}))
		m = resizedTo(t, m, 100, 30)
		return ingestLanding(t, m, []Session{{Name: "alpha"}, {Name: "bravo"}}, oneProjectLoaded())
	}
	marked := func(t *testing.T) Model {
		m, _ := pressKeys(opened(t), press('m'), tea.KeyPressMsg{Code: tea.KeyDown}, press('m'))
		return m
	}
	unsupported := func(t *testing.T, m Model) Model {
		m.resolve = func(spawn.Identity) (spawn.Adapter, spawn.Resolution) { return nil, spawn.ResolutionUnsupported }
		return resolveDetection(t, m, appleTerminalIdentity())
	}
	failed := []spawn.WindowResult{{Session: "alpha", Ack: spawn.AckFailed, Result: spawn.SpawnFailed("boom")}}

	for name, raise := range map[string]func(t *testing.T) (tea.Model, tea.Cmd){
		"a mint that failed": func(t *testing.T) (tea.Model, tea.Cmd) {
			return opened(t).Update(sessionCreateErrMsg{Err: errors.New("boom")})
		},
		"a burst that never started": func(t *testing.T) (tea.Model, tea.Cmd) {
			return marked(t).Update(spawnCompleteMsg{Err: errors.New("boom")})
		},
		"a window that failed to open": func(t *testing.T) (tea.Model, tea.Cmd) {
			return marked(t).Update(spawnCompleteMsg{Results: failed})
		},
		"a burst on a terminal Portal can't open windows in": func(t *testing.T) (tea.Model, tea.Cmd) {
			return unsupported(t, marked(t)).Update(spawnUnsupportedMsg{})
		},
		"m on such a terminal": func(t *testing.T) (tea.Model, tea.Cmd) {
			return unsupported(t, opened(t)).Update(press('m'))
		},
		"a listing that failed": func(t *testing.T) (tea.Model, tea.Cmd) {
			return opened(t).Update(SessionsMsg{Err: errors.New("boom")})
		},
		"a project delete that failed": func(t *testing.T) (tea.Model, tea.Cmd) {
			return opened(t).Update(ProjectsLoadedMsg{Projects: oneProjectLoaded(), actionErr: errors.New("boom")})
		},
		"projects that can't be read again": func(t *testing.T) (tea.Model, tea.Cmd) {
			return opened(t).Update(ProjectsLoadedMsg{Err: project.ErrMalformed})
		},
		"t with no room for the theme panel": func(t *testing.T) (tea.Model, tea.Cmd) {
			return resizedTo(t, opened(t), 20, 10).Update(press('t'))
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				model, clear := raise(t)
				if model.(Model).flashText == "" || clear == nil {
					t.Fatalf("flash %q, clear %v; want a flash and what clears it", model.(Model).flashText, clear != nil)
				}
				raised := time.Now()
				msg := clear()
				if took := time.Since(raised); took != 3*time.Second {
					t.Errorf("the clear came after %v, want 3s", took)
				}
				if got := deliver(t, model.(Model), msg).flashText; got != "" {
					t.Errorf("the flash still says %q", got)
				}
			})
		})
	}
}
