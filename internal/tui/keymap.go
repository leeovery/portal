package tui

// Descriptors drive display only, not dispatch — a binding change must also be
// made in updateSessionList's switch.
type keymapEntry struct {
	Key string
	// HelpKey is the help-modal key form; empty falls back to Key.
	HelpKey string
	Action  string
	// HelpAction is the help-modal label; empty falls back to Action.
	HelpAction string
	// OfSession is that the key is for the session under the cursor, so on any other
	// line it is of no use.
	OfSession bool
	// Attention has the list's footer draw the key in the accent of what wants the user.
	Attention   bool
	Destructive bool
}

// groupsKey opens the groups card.
const groupsKey = "g"

// helpKey opens help, and closes it.
const helpKey = "?"

// previewKeyGlyph is the key that opens the preview, and closes it. On a heading it does
// as openKeyGlyph.
const previewKeyGlyph = "␣"

const (
	// openKeyGlyph opens the session under the cursor, and folds or opens a heading.
	openKeyGlyph = "⏎"
	// hideKey hides the group the cursor is in, or shows it again.
	hideKey = "h"
	// snoozeKey, renameKey and killKey are for the session under the cursor. The first
	// wakes one asleep.
	snoozeKey = "z"
	renameKey = "r"
	killKey   = "k"
	// editKey edits the project of the session under the cursor, and pickKey picks it.
	editKey = "e"
	pickKey = "m"
)

// Stays a pure static function: the blocked-key filter of `t` is applied at
// the call site, so the descriptor stays a complete statement of the bindings.
// The footer names some of these, in an order of its own (sessions_footer.go).
func sessionsKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: "↑↓", HelpKey: "↑/↓", Action: "move", HelpAction: "Move selection"},
		{Key: "^↑/↓", Action: "page", HelpAction: "Next / prev page, or the preview's"},
		{Key: openKeyGlyph, Action: "attach", HelpAction: "Open / attach session, fold a heading", OfSession: true},
		{Key: previewKeyGlyph, Action: "preview", HelpAction: "Preview scrollback, fold a heading", OfSession: true},
		{Key: "⇧↑/↓", Action: "scroll", HelpAction: "Scroll the preview, Home/End to its ends"},
		{Key: "PgUp/PgDn", Action: "page preview", HelpAction: "Page the preview: b/f too, u/d by half"},
		{Key: "s", Action: "switch view", HelpAction: "Switch view — all / state / group / recent"},
		{Key: "⇥", Action: "next", HelpAction: "Next order, or go to the matches"},
		{Key: hideKey, Action: "hide", HelpAction: "Hide or show the group, when by group"},
		{Key: groupsKey, Action: "groups", HelpAction: "Show one group, hide or edit them"},
		{Key: "n", Action: "new", HelpAction: "Start a new session"},
		{Key: "/", Action: "filter", HelpAction: "Filter sessions"},
		{Key: snoozeKey, Action: "snooze", HelpAction: "Snooze session, or wake one asleep", OfSession: true},
		{Key: renameKey, Action: "rename", HelpAction: "Rename session", OfSession: true},
		{Key: killKey, Action: "kill", HelpAction: "Kill session, or delete one killed", OfSession: true, Destructive: true},
		{Key: editKey, Action: "edit project", HelpAction: "Set project name, aliases, group", OfSession: true},
		{Key: pickKey, Action: "multi", HelpAction: "Multi-select mode", OfSession: true},
		{Key: "t", Action: "theme", HelpAction: "Pick themes for dark and light, or keep one fixed"},
		{Key: "q", Action: "quit", HelpAction: "Quit"},
		{Key: "esc", Action: "back", HelpAction: "Close the preview, clear, cancel or quit"},
		{Key: helpKey, Action: "help", HelpAction: "Show this help"},
	}
}

// helpScrollKey is the help modal's scroll binding, which its title names
// only while the body is taller than the room.
const helpScrollKey = "↑↓"

// The help modal's own keys, which its title names. `?` closes it too, as the
// key that opened it.
func helpModalKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: helpScrollKey, Action: "scroll", HelpAction: "Scroll the keys"},
		{Key: "esc", Action: "close", HelpAction: "Close this help"},
	}
}

// previewKeymap is every key the preview has over the whole screen: those its
// footer names, and those that move it, as they do beside the list.
func (m Model) previewKeymap() []keymapEntry {
	var entries []keymapEntry
	for _, k := range m.wholePreviewKeys() {
		entries = append(entries, k.keymapEntry)
	}
	return append(entries,
		keymapEntry{Key: "⇧↑/↓", Action: "scroll", HelpAction: "Scroll up / down"},
		keymapEntry{Key: "^↑/↓", Action: "page", HelpAction: "Page up / down"},
		keymapEntry{Key: "PgUp/PgDn", Action: "page", HelpAction: "Page up / down, as b/f do"},
		keymapEntry{Key: "u/d", Action: "half page", HelpAction: "Half a page up / down"},
		keymapEntry{Key: "Home/End", Action: "top/bottom", HelpAction: "Jump to top / bottom"},
		keymapEntry{Key: "esc", Action: "back", HelpAction: "Back"},
	)
}

// Filters the copy only, so the footer cannot advertise a key that can only flash.
func (m Model) sessionsHelpKeymap() []keymapEntry {
	entries := sessionsKeymap()
	if m.themeKeyBlocked() {
		entries = dropKeymapKey(entries, "t")
	}
	return entries
}

// Under NO_COLOR the themes card previews nothing and a commit would persist a choice
// with no visible feedback.
func (m Model) themeKeyBlocked() bool {
	return m.colourless
}

// Preserves order; only the blocked path pays the allocation.
func dropKeymapKey(entries []keymapEntry, key string) []keymapEntry {
	filtered := make([]keymapEntry, 0, len(entries))
	for _, e := range entries {
		if e.Key == key {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered
}
