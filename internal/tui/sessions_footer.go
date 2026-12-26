package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// The keys the list's footer names, most wanted first, since they go from the
// right where they don't fit. Each is worded by the page's keymap.
var (
	footerKeys        = []string{"⏎", previewKeyGlyph, "s", groupsKey, "n", "z", "/", "m"}
	groupedFooterKeys = []string{"⏎", previewKeyGlyph, "s", foldKeyGlyph, groupsKey, hideKey, "e", "n", "/"}
	// foundKeys are for the matches a filter was left on, its box closed.
	foundKeys     = []string{"⏎", previewKeyGlyph, "z", "/", "esc", "r", "k", "m"}
	emptyListKeys = []string{"n", groupsKey, "t", "q"}
	// emptyGroupKeys are those that work with one group shown alone that has no
	// session, though others do.
	emptyGroupKeys = []string{"s", groupsKey, "n", "/", "t", "q"}
)

// Within a filter or a pick, a key does what these say, whatever it does on the
// list.
var (
	noMatchKeys     = []keymapEntry{{Key: "esc", Action: "clear"}}
	findingKeys     = []keymapEntry{{Key: "⏎", Action: "open"}, {Key: "⇥", Action: "more keys"}, {Key: "esc", Action: "clear"}, {Key: "↑↓", Action: "move"}}
	pickFindingKeys = []keymapEntry{{Key: "⏎", Action: "browse"}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "clear"}}
	pickingNoneKeys = []keymapEntry{{Key: "⏎", Action: "open"}, {Key: "esc", Action: "cancel"}}
	pickingKeys     = []keymapEntry{{Key: "⏎", Action: "open"}, {Key: "m", Action: "pick", OfSession: true}, {Key: previewKeyGlyph, Action: "preview", OfSession: true}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "cancel"}}
)

// foundWords are what two of foundKeys are called there.
var foundWords = map[string]string{"/": "type again", "esc": "clear"}

// footerEntries are the keys the footer names now.
func (m Model) footerEntries() []keymapEntry {
	entries := m.keysForNow()
	if m.previewForm() != previewBeside {
		return entries
	}
	return reworded(entries, map[string]string{previewKeyGlyph: "close preview"})
}

// reworded is entries with what each key of words does called what words has.
func reworded(entries []keymapEntry, words map[string]string) []keymapEntry {
	entries = slices.Clone(entries)
	for i, e := range entries {
		if word, ok := words[e.Key]; ok {
			entries[i].Action = word
		}
	}
	return entries
}

// The box owns the keyboard while it is open, so it comes before a pick under way.
func (m Model) keysForNow() []keymapEntry {
	switch {
	case m.sessionListNoMatches():
		return noMatchKeys
	case m.sessionListEmpty():
		return keysNamed(m.sessionsHelpKeymap(), emptyListKeys)
	case m.emptyAlone() != "":
		return m.keysForNoRow()
	case m.sessionList.SettingFilter() && m.multiSelectMode:
		return pickFindingKeys
	case m.multiSelectMode:
		return m.workingHere(pickingKeys)
	case m.sessionList.SettingFilter():
		return findingKeys
	case m.finding():
		return reworded(keysNamed(m.sessionsHelpKeymap(), foundKeys), foundWords)
	case m.sessionListMode == prefs.ModeByGroup:
		return m.workingHere(keysNamed(m.sessionsHelpKeymap(), groupedFooterKeys))
	}
	return m.workingHere(keysNamed(m.sessionsHelpKeymap(), footerKeys))
}

// workingHere is entries but for those that do nothing on the line under the cursor.
// On one that is no session's, a heading or a group's asleep sessions, → comes first,
// for what it does there.
func (m Model) workingHere(entries []keymapEntry) []keymapEntry {
	entries = slices.DeleteFunc(slices.Clone(entries), func(e keymapEntry) bool { return !m.worksHere(e) })
	f, folds := m.foldOf(m.highlighted())
	if _, onSession := m.previewed(); !folds || onSession {
		return entries
	}
	entries = dropKeymapKey(entries, foldKeyGlyph)
	return slices.Insert(entries, 0, keymapEntry{Key: foldKeyGlyph, Action: f.word()})
}

// worksHere reports whether e does anything of use on the line under the cursor. The
// preview of any but a session is empty, though one open there still closes.
func (m Model) worksHere(e keymapEntry) bool {
	switch {
	case e.Key == hideKey:
		return m.hides(m.highlighted()) != ""
	case e.Key == previewKeyGlyph && m.previewForm() == previewBeside:
		return true
	}
	_, onSession := m.previewed()
	return !e.OfSession || onSession
}

// keysForNoRow are those of the ones keysForNow would name that do anything where the
// one group shown has no session.
func (m Model) keysForNoRow() []keymapEntry {
	switch {
	case m.sessionList.SettingFilter():
		return noMatchKeys
	case m.multiSelectMode:
		return pickingNoneKeys
	}
	return keysNamed(m.sessionsHelpKeymap(), emptyGroupKeys)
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
