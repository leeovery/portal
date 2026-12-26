package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// The keys the sessions page's footer names, most wanted first, since they go
// from the right where they don't fit. Each is worded by the page's keymap.
var (
	footerKeys        = []string{"⏎", previewKeyGlyph, "s", groupsKey, "n", "z", "/", "m"}
	groupedFooterKeys = []string{"⏎", previewKeyGlyph, "s", "→", groupsKey, "h", "e", "n", "/"}
	emptyListKeys     = []string{"n", "t", "q"}
)

// Within a filter or a pick, a key does what these say, whatever it does on the
// list.
var (
	typingFilterKeys = []keymapEntry{{Key: "⏎", Action: "browse"}, {Key: "esc", Action: "clear"}}
	noMatchKeys      = []keymapEntry{{Key: "esc", Action: "clear"}}
	filteredKeys     = []keymapEntry{{Key: "⏎", Action: "open"}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "clear"}}
	pickingKeys      = []keymapEntry{{Key: "⏎", Action: "open"}, {Key: "m", Action: "pick"}, {Key: previewKeyGlyph, Action: "preview"}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "cancel"}}
)

// footerEntries are the keys the footer names now.
func (m Model) footerEntries() []keymapEntry {
	entries := m.keysForNow()
	if m.previewForm() != previewBeside {
		return entries
	}
	entries = slices.Clone(entries)
	for i := range entries {
		if entries[i].Key == previewKeyGlyph {
			entries[i].Action = "close preview"
		}
	}
	return entries
}

// A filter being typed owns the keyboard, so it comes before a pick under way.
func (m Model) keysForNow() []keymapEntry {
	switch {
	case m.sessionListNoMatches():
		return noMatchKeys
	case m.sessionListEmpty():
		return keysNamed(m.sessionsHelpKeymap(), emptyListKeys)
	case m.sessionList.SettingFilter():
		return typingFilterKeys
	case m.multiSelectMode:
		return pickingKeys
	case m.sessionList.FilterState() == list.FilterApplied:
		return filteredKeys
	case m.sessionListMode == prefs.ModeByGroup:
		return keysNamed(m.sessionsHelpKeymap(), groupedFooterKeys)
	}
	return keysNamed(m.sessionsHelpKeymap(), footerKeys)
}

// keysNamed are the entries of keymap for keys, in the order of keys. One the
// keymap has no entry for is left out: it is blocked just now.
func keysNamed(keymap []keymapEntry, keys []string) []keymapEntry {
	var named []keymapEntry
	for _, key := range keys {
		for _, e := range keymap {
			if e.Key == key {
				named = append(named, e)
			}
		}
	}
	return named
}

const (
	footerKeyGap = 3
	// footerHelpGap parts the help key from the last key before it.
	footerHelpGap = 2
)

// renderSessionsFooter is the footer's rule and its row of keys, what each does
// beside it. Those that don't fit w go from the right, the help key staying.
func renderSessionsFooter(entries []keymapEntry, w int, th theme.Theme, colourless bool) string {
	help := boldKeyHint(keymapEntry{Key: "?", Action: "help"}, th, colourless)
	helpWidth := lipgloss.Width(help)
	var row strings.Builder
	at := 0
	for i, e := range entries {
		hint := boldKeyHint(e, th, colourless)
		if i > 0 {
			hint = headerCanvasBg(th, colourless).Render(spaces(footerKeyGap)) + hint
		}
		width := lipgloss.Width(hint)
		if at+width > w-helpWidth-footerHelpGap {
			break
		}
		row.WriteString(hint)
		at += width
	}
	keys := assembleRightAnchoredRow(row.String(), at, help, helpWidth, w, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, footerTopRule(w, th, colourless), keys)
}

func boldKeyHint(e keymapEntry, th theme.Theme, colourless bool) string {
	return headerStyle(th.AccentKey, th, colourless).Bold(true).Render(e.Key) +
		headerStyle(th.TextMuted, th, colourless).Render(" "+e.Action)
}
