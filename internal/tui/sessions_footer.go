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
	footerKeys        = []string{openKeyGlyph, previewKeyGlyph, "s", groupsKey, "n", snoozeKey, "/", "m"}
	groupedFooterKeys = []string{openKeyGlyph, previewKeyGlyph, "s", groupsKey, hideKey, "e", "n", "/"}
	// foundKeys are for the matches a filter was left on, its box closed.
	foundKeys     = []string{openKeyGlyph, previewKeyGlyph, snoozeKey, "/", "esc", renameKey, killKey, "m"}
	emptyListKeys = []string{"n", groupsKey, "t", "q"}
	// emptyGroupKeys are those that work with one group shown alone that has no
	// session, though others do.
	emptyGroupKeys = []string{"s", groupsKey, "n", "/", "t", "q"}
)

// Within a filter or a pick, a key does what these say, whatever it does on the
// list.
var (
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
	words := map[string]string{previewKeyGlyph: "close preview"}
	if m.escClosesPreview() {
		words["esc"] = "close preview"
	}
	return reworded(entries, words)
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

func (m Model) keysForNow() []keymapEntry {
	switch {
	case m.sessionListEmpty():
		return keysNamed(m.sessionsHelpKeymap(), emptyListKeys)
	case m.emptyAlone() != "":
		return m.keysForNoRow()
	case m.multiSelectMode:
		return m.workingHere(pickingKeys)
	case m.finding():
		return reworded(m.working(keysNamed(m.sessionsHelpKeymap(), foundKeys)), foundWords)
	case m.sessionListMode == prefs.ModeByGroup:
		return m.workingHere(keysNamed(m.sessionsHelpKeymap(), groupedFooterKeys))
	}
	return m.workingHere(keysNamed(m.sessionsHelpKeymap(), footerKeys))
}

// working is entries but for those that do nothing on the line under the cursor.
func (m Model) working(entries []keymapEntry) []keymapEntry {
	return slices.DeleteFunc(slices.Clone(entries), func(e keymapEntry) bool { return !m.worksHere(e) })
}

// workingHere is working where the line may be a heading, which ⏎ folds or opens.
func (m Model) workingHere(entries []keymapEntry) []keymapEntry {
	entries = m.working(entries)
	heading, ok := m.highlighted().(HeadingItem)
	if !ok || m.multiSelectMode {
		return entries
	}
	does := "fold"
	if heading.folded {
		does = "open"
	}
	return slices.Insert(dropKeymapKey(entries, openKeyGlyph), 0, keymapEntry{Key: openKeyGlyph, Action: does})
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
	if !e.OfSession {
		return true
	}
	s, onSession := m.previewed()
	return onSession && m.ending(s.Name, e.Key) == nil && (e.Key != snoozeKey || !s.Asleep)
}

// keysForNoRow are those of the ones keysForNow would name that do anything where the
// one group shown has no session.
func (m Model) keysForNoRow() []keymapEntry {
	if m.multiSelectMode {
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

// sessionsFooter is the footer: the keys of the list, or while the find box is open its
// own, since every key that types goes in that, the help's among them.
func (m Model) sessionsFooter() string {
	w, th := m.contentWidth(), m.themeState.active
	if !m.sessionList.SettingFilter() {
		return renderSessionsFooter(m.footerEntries(), w, th, m.colourless)
	}
	var said []inkedText
	for _, next := range m.typingHints() {
		if len(said) > 0 {
			next = slices.Concat([]inkedText{{plain(textMuted), " · "}}, next)
		}
		if cellsOf(said)+cellsOf(next) > w {
			break
		}
		said = append(said, next...)
	}
	return lipgloss.JoinVertical(lipgloss.Left, footerTopRule(w, th, m.colourless), headerRow(m.inHeader(said), "", w, th, m.colourless))
}

// typingHints are what the footer says while the find box is open, but for the way to
// the results where there are none.
func (m Model) typingHints() [][]inkedText {
	hints := [][]inkedText{
		{{bold(accentAttention), "type"}, {plain(textMuted), " to filter"}},
		{{bold(accentKey), "↵"}, {plain(textMuted), " / "}, {bold(accentKey), "↓"}, {plain(textMuted), " browse results"}},
		{{plain(textMuted), "esc clear"}},
	}
	if len(m.sessionList.VisibleItems()) == 0 {
		return slices.Delete(hints, 1, 2)
	}
	return hints
}

// renderSessionsFooter is the footer's rule and its row of keys, what each does
// beside it. Those that don't fit w go from the right, the help key staying.
func renderSessionsFooter(entries []keymapEntry, w int, th theme.Theme, colourless bool) string {
	help := boldKeyHint(keymapEntry{Key: "?", Action: "help"}, th, colourless)
	helpWidth := lipgloss.Width(help)
	var hints []string
	for _, e := range footerFitting(entries, w-helpWidth-footerHelpGap) {
		hints = append(hints, boldKeyHint(e, th, colourless))
	}
	row := strings.Join(hints, headerCanvasBg(th, colourless).Render(spaces(footerKeyGap)))
	keys := assembleRightAnchoredRow(row, lipgloss.Width(row), help, helpWidth, w, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, footerTopRule(w, th, colourless), keys)
}

// footerFitting are the first of entries, as many as room has the cells for.
func footerFitting(entries []keymapEntry, room int) []keymapEntry {
	at := -footerKeyGap
	for i, e := range entries {
		if at += footerKeyGap + lipgloss.Width(e.Key+" "+e.Action); at > room {
			return entries[:i]
		}
	}
	return entries
}

func boldKeyHint(e keymapEntry, th theme.Theme, colourless bool) string {
	return headerStyle(th.AccentKey, th, colourless).Bold(true).Render(e.Key) +
		headerStyle(th.TextMuted, th, colourless).Render(" "+e.Action)
}
