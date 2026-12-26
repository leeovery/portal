package tui

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/theme"
)

func keyColumnRowEntries() []keymapEntry {
	scopes := [][]keymapEntry{
		sessionsKeymap(),
		Model{}.previewKeymap(),
		themePanelKeymap(),
	}
	all := make([]keymapEntry, 0)
	for _, scope := range scopes {
		all = append(all, scope...)
	}
	return all
}

func TestKeyColumnRow_BuildsBothSurfacesRows(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		for _, colourless := range []bool{false, true} {
			for _, e := range keyColumnRowEntries() {
				keyTok := th.AccentKey
				if e.Destructive {
					keyTok = th.StateDestructive
				}
				help := keyColumnRow(
					helpKeyGlyph(e), helpActionLabel(e),
					headerStyle(keyTok, th, colourless).Bold(true),
					headerStyle(th.TextSecondary, th, colourless),
					helpKeyColumnWidth, helpColumnGap, th, colourless)
				if got := helpModalRow(e, th, colourless); got != help {
					t.Errorf("[%v col=%v] help row for %q is not the shared builder's row\n got: %q\nwant: %q",
						themeLabel(th), colourless, e.Key, got, help)
				}

				panel := keyColumnRow(
					helpKeyGlyph(e), e.Action,
					headerStyle(th.AccentKey, th, colourless),
					headerStyle(th.TextMuted, th, colourless),
					themePanelFooterKeyColumnWidth, footerKeyLabelGap, th, colourless)
				padded := headerPadRight(panel, lipgloss.Width(panel), themePanelFooterTestWidth, th, colourless)
				if got := themePanelFooterRow(e, themePanelFooterTestWidth, th, colourless); got != padded {
					t.Errorf("[%v col=%v] panel footer row for %q is not the shared builder's row\n got: %q\nwant: %q",
						themeLabel(th), colourless, e.Key, got, padded)
				}
			}
		}
	}
}

func TestKeyColumnRow_PadsOnlyWhenTheGlyphIsNarrowerThanTheColumn(t *testing.T) {
	const columnWidth = 3
	th := testDarkTheme(t)
	keyStyle := headerStyle(th.AccentKey, th, false)
	labelStyle := headerStyle(th.TextMuted, th, false)
	canvas := headerCanvasBg(th, false)

	for _, tc := range []struct {
		name  string
		glyph string
		pad   string
	}{
		{"narrower than the column", "d", spaces(columnWidth - 1)},
		{"exactly the column width", "esc", ""},
		{"wider than the column", "^↑/↓", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			segments := []string{keyStyle.Render(tc.glyph)}
			if tc.pad != "" {
				segments = append(segments, canvas.Render(tc.pad))
			}
			segments = append(segments, canvas.Render(footerKeyLabelGap), labelStyle.Render("close"))
			want := lipgloss.JoinHorizontal(lipgloss.Top, segments...)

			got := keyColumnRow(tc.glyph, "close", keyStyle, labelStyle, columnWidth, footerKeyLabelGap, th, false)
			if got != want {
				t.Errorf("keyColumnRow(%q) = %q, want %q", tc.glyph, got, want)
			}
		})
	}
}
