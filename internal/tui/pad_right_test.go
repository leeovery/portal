package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

func TestPadRightWithStyle_ReturnsSegUnchangedWhenFull(t *testing.T) {
	const seg = "PORTAL"
	segWidth := lipgloss.Width(seg)
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		for _, colourless := range []bool{false, true} {
			fills := map[string]lipgloss.Style{
				"canvas": headerCanvasBg(th, colourless),
				"tint":   noticeBandTintStyle(th.BgSelection, th, colourless),
			}
			for name, fill := range fills {
				if got := padRightWithStyle(seg, segWidth, segWidth, fill); got != seg {
					t.Errorf("padRightWithStyle(%s, w==segWidth, th=%v col=%v) = %q, want unchanged %q",
						name, themeLabel(th), colourless, got, seg)
				}
				if got := padRightWithStyle(seg, segWidth, segWidth-2, fill); got != seg {
					t.Errorf("padRightWithStyle(%s, w<segWidth, th=%v col=%v) = %q, want unchanged %q",
						name, themeLabel(th), colourless, got, seg)
				}
			}
		}
	}
}

func TestPadRightWithStyle_JoinsStyledPadOfCorrectWidth(t *testing.T) {
	const seg = "hi"
	segWidth := lipgloss.Width(seg)
	const w = 10
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		for _, colourless := range []bool{false, true} {
			cases := map[string]lipgloss.Style{
				"canvas": headerCanvasBg(th, colourless),
				"tint":   noticeBandTintStyle(th.BgSelection, th, colourless),
			}
			for name, fill := range cases {
				want := lipgloss.JoinHorizontal(lipgloss.Top, seg, fill.Render(strings.Repeat(" ", w-segWidth)))
				got := padRightWithStyle(seg, segWidth, w, fill)
				if got != want {
					t.Errorf("padRightWithStyle(%s, th=%v col=%v) = %q, want %q",
						name, themeLabel(th), colourless, got, want)
				}
				if width := lipgloss.Width(got); width != w {
					t.Errorf("padRightWithStyle(%s, th=%v col=%v) width = %d, want %d",
						name, themeLabel(th), colourless, width, w)
				}
			}
		}
	}
}
