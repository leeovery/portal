package cmd

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/tui"
)

// Left open beside the list, the preview is open in the next picker too, and one
// never opened isn't.
func TestPicker_OpensWithItsPreviewAsItWasLeft(t *testing.T) {
	fake, _, _ := stageSnoozable(t)
	stageRealPickers(t, fake)
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}

	for _, tt := range []struct{ opensWith, then string }{
		{opensWith: "␣ preview", then: "␣ close preview"},
		{opensWith: "␣ close preview", then: "␣ preview"},
		{opensWith: "␣ preview", then: "␣ close preview"},
	} {
		withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
			picker := &playedPicker{said: make(chan tea.Msg, 64)}
			picker.model, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			picker.run(m.Init())
			picker.awaitFrame(t, tt.opensWith)
			picker.said <- space
			picker.awaitFrame(t, tt.then)
			return picker.model, nil
		})
		if _, _, err := runRootCmd(t, "open"); err != nil {
			t.Fatalf("open: %v", err)
		}
	}
}
