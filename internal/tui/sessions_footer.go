package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/theme"
)

// The keys the list's footer names, in every order alike, but for the two that are for
// a group. They go from the right where they don't fit. Each is worded by the page's
// keymap.
var (
	footerKeys        = []string{openKeyGlyph, "/", previewKeyGlyph, "s", "n", "t", "m", groupsKey, snoozeKey}
	groupedFooterKeys = []string{openKeyGlyph, "/", previewKeyGlyph, "s", "n", "t", "m", "e", groupsKey, hideKey, snoozeKey}
	// killedFooterKeys are those on a killed session.
	killedFooterKeys = []string{openKeyGlyph, previewKeyGlyph, killKey, "/", "s", "n", "t", groupsKey}
	emptyListKeys    = []string{"n", groupsKey, "t", "q"}
	// emptyGroupKeys are those that work with one group shown alone that has no
	// session, though others do.
	emptyGroupKeys = []string{"/", "s", "n", "t", groupsKey, "q"}
)

// Within a filter or a pick, a key does what these say, whatever it does on the
// list.
var (
	// foundKeys are for the matches a filter was left on, its box closed.
	foundKeys = []keymapEntry{
		{Key: foundKeyGlyph, Action: "attach", OfSession: true}, {Key: "↑↓", Action: "navigate"}, {Key: "esc", Action: "clear filter", Attention: true},
		{Key: snoozeKey, Action: "snooze", OfSession: true},
	}
	pickingKeys = []keymapEntry{
		{Key: openKeyGlyph, Action: "open"}, {Key: snoozeKey, Action: "snooze"}, {Key: killKey, Action: "kill"},
		{Key: "m", Action: "toggle", OfSession: true}, {Key: previewKeyGlyph, Action: "preview", OfSession: true},
		{Key: "esc", Action: "cancel"}, {Key: "↑↓", Action: "navigate"},
	}
	// pickingNoRowKeys are those of them for where the one group shown has no session.
	pickingNoRowKeys = []string{openKeyGlyph, snoozeKey, killKey, "esc"}
)

// pickedKeys are those that act on the sessions picked, whatever the line.
var pickedKeys = []string{openKeyGlyph, snoozeKey, killKey}

// foundKeyGlyph is openKeyGlyph as the lines of a filter have it.
const foundKeyGlyph = "↵"

// footerEntries are the keys the footer names now.
func (m Model) footerEntries() []keymapEntry {
	words := map[string]string{}
	if m.previewForm() == previewBeside {
		words[previewKeyGlyph] = "close preview"
	}
	if word := m.escDoes().word(); word != "" {
		words["esc"] = word
	}
	return reworded(m.keysForNow(), words)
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
	case m.sessionListEmpty() && m.multiSelectMode:
		return keysNamed(pickingKeys, []string{"esc"})
	case m.sessionListEmpty():
		return keysNamed(m.sessionsHelpKeymap(), emptyListKeys)
	case m.emptyAlone() != "":
		return m.keysForNoRow()
	case m.multiSelectMode:
		return m.counted(m.workingHere(pickingKeys))
	case m.finding():
		return m.working(foundKeys)
	case idOf(m.highlighted()).kind == lineKilledSession:
		return reworded(m.working(keysNamed(m.sessionsHelpKeymap(), killedFooterKeys)), map[string]string{killKey: deleting.words().does})
	case m.sessionListMode == prefs.ModeByGroup:
		return m.groupedKeys()
	}
	return m.workingHere(keysNamed(m.sessionsHelpKeymap(), footerKeys))
}

// groupedKeys are the list's by group. On a hidden group's heading the key that shows it
// comes first after ⏎, so a narrow footer has it: nothing else there says how.
func (m Model) groupedKeys() []keymapEntry {
	keys, words := groupedFooterKeys, map[string]string{editKey: "set group"}
	if _, hidden := m.hides(m.highlighted()); hidden {
		words[hideKey] = "show"
	}
	if heading, ok := m.highlighted().(HeadingItem); ok && heading.hidden {
		keys = slices.Concat([]string{hideKey}, slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return key == hideKey }))
	}
	return reworded(m.workingHere(keysNamed(m.sessionsHelpKeymap(), keys)), words)
}

// counted is entries with how many of the sessions picked each key for them acts on.
func (m Model) counted(entries []keymapEntry) []keymapEntry {
	words := map[string]string{}
	for _, e := range entries {
		if slices.Contains(pickedKeys, e.Key) && len(m.selectedSessions) > 0 {
			words[e.Key] = fmt.Sprintf("%s %d", e.Action, m.worksOnPicked(e.Key))
		}
	}
	return reworded(entries, words)
}

// working is entries but for those that do nothing on the line under the cursor, the
// snooze's called what it does there.
func (m Model) working(entries []keymapEntry) []keymapEntry {
	entries = slices.DeleteFunc(slices.Clone(entries), func(e keymapEntry) bool { return !m.worksHere(e) })
	if m.wakesHere() {
		entries = reworded(entries, map[string]string{snoozeKey: wakeWord})
	}
	return entries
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
		does = "unfold"
	}
	return slices.Insert(dropKeymapKey(entries, openKeyGlyph), 0, keymapEntry{Key: openKeyGlyph, Action: does})
}

// worksHere reports whether e does anything of use on the line under the cursor. An
// open preview closes from any but a heading, on no line at all too. In a pick the keys
// for those marked go by them, whatever the line.
func (m Model) worksHere(e keymapEntry) bool {
	switch {
	case e.Key == hideKey:
		group, _ := m.hides(m.highlighted())
		return group != ""
	case e.Key == previewKeyGlyph && m.previewForm() == previewBeside:
		_, onHeading := m.highlighted().(HeadingItem)
		return !onHeading
	case m.multiSelectMode && slices.Contains(pickedKeys, e.Key):
		// With none picked ⏎ ends the pick.
		return m.worksOnPicked(e.Key) > 0 || e.Key == openKeyGlyph && len(m.selectedSessions) == 0
	}
	if !e.OfSession {
		return true
	}
	key := e.Key
	if key == foundKeyGlyph {
		key = openKeyGlyph
	}
	s, onSession := m.previewed()
	return onSession && m.worksOn(key, s)
}

// keysForNoRow are those of the ones keysForNow would name that do anything where the
// one group shown has no session.
func (m Model) keysForNoRow() []keymapEntry {
	if m.multiSelectMode {
		return m.counted(m.working(keysNamed(pickingKeys, pickingNoRowKeys)))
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

// sessionsFooter is the footer: the keys of the list, or of the find box while it is
// open or of a pick, neither of which names help.
func (m Model) sessionsFooter() string {
	w, th := m.contentWidth(), m.themeState.active
	if m.sessionList.SettingFilter() {
		return renderFooter(m.typingHints(), nil, m.ruleColour(), w, th, m.colourless)
	}
	entries := m.footerEntries()
	if m.multiSelectMode {
		return renderFooter(hintsOf(entries), nil, m.ruleColour(), w, th, m.colourless)
	}
	hints := hintsOf(entries)
	if m.noGroupsYet() {
		// The band says there are none, and only this key makes one.
		for i, e := range entries {
			hints[i].stays = hints[i].stays || e.Key == groupsKey
		}
	}
	return renderSessionsFooter(hints, m.ruleColour(), w, th, m.colourless)
}

// renderSessionsFooter is the footer of hints, the help key at its right.
func renderSessionsFooter(hints []footerHint, rule theme.Token, w int, th theme.Theme, colourless bool) string {
	help := []inkedText{{plain(accentPrimary), helpKey}, {plain(textMuted), " help"}}
	return renderFooter(hints, help, rule, w, th, colourless)
}

// footerHint is a key and what it does as the footer draws them. One that stays, as the
// way out does, goes only once the others have made room.
type footerHint struct {
	parts []inkedText
	stays bool
}

func hintsOf(entries []keymapEntry) []footerHint {
	hints := make([]footerHint, len(entries))
	for i, e := range entries {
		key := plain(accentKey)
		if e.Attention {
			key = plain(accentAttention)
		}
		hints[i] = footerHint{parts: []inkedText{{key, e.Key}, {plain(textMuted), " " + e.Action}}, stays: e.Key == "esc"}
	}
	return hints
}

// typingHints are what the footer says while the find box is open, but for the way to
// the results where there are none.
func (m Model) typingHints() []footerHint {
	hints := []footerHint{
		{parts: []inkedText{{plain(accentAttention), "type"}, {plain(textMuted), " to filter"}}},
		{parts: []inkedText{{plain(accentKey), "↵"}, {plain(textMuted), " / "}, {plain(accentKey), "↓"}, {plain(textMuted), " browse results"}}},
		{parts: []inkedText{{plain(textMuted), "esc clear"}}, stays: true},
	}
	if len(m.sessionList.VisibleItems()) == 0 {
		return slices.Delete(hints, 1, 2)
	}
	return hints
}

// renderFooter is a footer's rule, coloured rule, and its row, hints from its left as far
// as there is room, and help at its right, which is the last to go.
func renderFooter(hints []footerHint, help []inkedText, rule theme.Token, w int, th theme.Theme, colourless bool) string {
	drawn := func(parts []inkedText) string {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(headerStyle(p.ink.token(th), th, colourless).Render(p.text))
		}
		return b.String()
	}
	room := w
	if len(help) > 0 {
		room -= cellsOf(help) + 1
	}
	said := footerFitting(hints, room)
	row := assembleRightAnchoredRow(drawn(said), cellsOf(said), drawn(help), cellsOf(help), w, th, colourless)
	return lipgloss.JoinVertical(lipgloss.Left, footerTopRule(w, rule, th, colourless), row)
}

// footerFitting is hints with a dot between them, where room has the cells for them all.
// Otherwise they go from the right, those that stay last, and what is left says so.
func footerFitting(hints []footerHint, room int) []inkedText {
	const cut = "…"
	hints = slices.Clone(hints)
	said := joinedHints(hints)
	for cellsOf(said) > room {
		if len(hints) == 0 {
			return nil
		}
		last := len(hints) - 1
		for i := last; i >= 0; i-- {
			if !hints[i].stays {
				last = i
				break
			}
		}
		hints = slices.Delete(hints, last, last+1)
		said = joinedHints(append(slices.Clone(hints), footerHint{parts: []inkedText{{plain(textMuted), cut}}}))
	}
	return said
}

func joinedHints(hints []footerHint) []inkedText {
	var said []inkedText
	for i, h := range hints {
		if i > 0 {
			said = append(said, inkedText{plain(textMuted), footerEntrySeparator})
		}
		said = append(said, h.parts...)
	}
	return said
}

// footerKeyGap parts the keys at a card's foot, where boldKeyHint draws each.
const footerKeyGap = 3

func boldKeyHint(e keymapEntry, th theme.Theme, colourless bool) string {
	return headerStyle(th.AccentKey, th, colourless).Bold(true).Render(e.Key) +
		headerStyle(th.TextMuted, th, colourless).Render(" "+e.Action)
}
