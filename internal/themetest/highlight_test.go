package themetest_test

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/themetest"
)

func TestHighlightText(t *testing.T) {
	th := themetest.DefaultDark(t)
	on := lipgloss.NewStyle().Background(th.BgSelection.Color()).Foreground(th.TextOnSelection.Color()).Render
	off := lipgloss.NewStyle().Background(th.Canvas.Color()).Render
	for name, tt := range map[string]struct{ frame, want string }{
		"tinted":                       {off("  ") + on("  api") + on("   ") + off("  "), "  ▌ api     "},
		"not tinted":                   {off("    api"), "    api"},
		"tinted in part":               {off("  ") + on("  api") + off(" 4m"), "    api 4m"},
		"with a gap in its tint":       {on("  api") + off(" ") + on(" 4m"), "  api  4m"},
		"begun off it":                 {off(" ?") + on(" api"), " ? api"},
		"its first cell taken":         {on("□ api"), "□ api"},
		"in a box beside what isn't":   {off("  web │ ") + on("  api") + off(" │"), "  web │ ▌ api │"},
		"beside a box":                 {on("  api") + off(" ╭─ preview"), "▌ api ╭─ preview"},
		"after one, on the line below": {on("  api") + "\n" + off("  web"), "▌ api\n  web"},
		"with what takes no cell":      {off("a\u202eb"), "a\u202eb"},
		"with no colour":               {"▌ api\n  web", "▌ api\n  web"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := themetest.HighlightText(tt.frame, th); got != tt.want {
				t.Errorf("HighlightText(%q) = %q, want %q", tt.frame, got, tt.want)
			}
		})
	}
}
