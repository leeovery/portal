package cmd

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/tui"
)

func TestBuildTUIModel_ThreadsDetectionSeams(t *testing.T) {
	deps := testPickerDeps()
	deps.Detector = fakeTerminalDetector{id: spawn.NewIdentity("com.mitchellh.ghostty", "Ghostty")}
	deps.Resolve = spawn.NewResolver(spawn.TerminalsConfig{}).Resolve

	m := buildTUIModel(deps, pickerLanding{}, nil)

	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model, _ = model.Update(tui.SessionsMsg{Sessions: []tui.Session{{Name: "alpha"}}})

	if !model.(tui.Model).DetectDispatched() {
		t.Error("buildTUIModel must thread deps.Detector/deps.Resolve so reaching PageSessions dispatches detection")
	}
}
