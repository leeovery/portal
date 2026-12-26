package tui

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

func preRowBg(th theme.Theme, selected, colourless bool) lipgloss.Style {
	if colourless {
		return lipgloss.NewStyle()
	}
	if selected {
		return lipgloss.NewStyle().Background(th.BgSelection.Color())
	}
	return lipgloss.NewStyle().Background(th.Canvas.Color())
}

func preRowToken(base lipgloss.Style, fg theme.Token, th theme.Theme, selected, colourless bool) lipgloss.Style {
	if colourless {
		return base
	}
	styled := base.Foreground(fg.Color())
	if selected {
		return styled.Background(th.BgSelection.Color())
	}
	return styled.Background(th.Canvas.Color())
}

func preLeftBar(th theme.Theme, selected, colourless bool) string {
	bg := preRowBg(th, selected, colourless)
	if selected {
		return preRowToken(lipgloss.Style{}, th.AccentPrimary, th, true, colourless).Render(selectorBar) +
			bg.Render(padTo("", leftBarColumnWidth-lipgloss.Width(selectorBar)))
	}
	return bg.Render(padTo("", leftBarColumnWidth))
}

func TestRowBgStyle_MatchesPreRefactorGolden(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		for _, selected := range []bool{false, true} {
			for _, colourless := range []bool{false, true} {
				want := preRowBg(th, selected, colourless).Render("  ")
				got := rowBgStyle(th, selected, colourless).Render("  ")
				if got != want {
					t.Errorf("rowBgStyle(th=%v sel=%v col=%v) = %q, want %q", themeLabel(th), selected, colourless, got, want)
				}
			}
		}
	}
}

func TestRowTokenStyle_MatchesPreRefactorGolden(t *testing.T) {
	bases := map[string]lipgloss.Style{
		"zero": lipgloss.Style{},
		"bold": lipgloss.NewStyle().Bold(true),
	}
	roles := []string{"text.primary", "accent.primary", "state.positive"}
	for baseName, base := range bases {
		for _, role := range roles {
			for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
				tok := tokenNamed(t, th, role)
				for _, selected := range []bool{false, true} {
					for _, colourless := range []bool{false, true} {
						want := preRowToken(base, tok, th, selected, colourless).Render("name")
						got := rowTokenStyle(base, tok, th, selected, colourless).Render("name")
						if got != want {
							t.Errorf("rowTokenStyle(base=%s tok=%s th=%v sel=%v col=%v) = %q, want %q",
								baseName, tok.Name, themeLabel(th), selected, colourless, got, want)
						}
					}
				}
			}
		}
	}
}

func TestRenderLeftBarColumn_MatchesPreRefactorGolden(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		for _, selected := range []bool{false, true} {
			for _, colourless := range []bool{false, true} {
				bg := rowBgStyle(th, selected, colourless)
				selectorStyle := rowTokenStyle(lipgloss.Style{}, th.AccentPrimary, th, true, colourless)
				want := preLeftBar(th, selected, colourless)
				got := renderLeftBarColumn(bg, selectorStyle, selected)
				if got != want {
					t.Errorf("renderLeftBarColumn(th=%v sel=%v col=%v) = %q, want %q", themeLabel(th), selected, colourless, got, want)
				}
			}
		}
	}
}
