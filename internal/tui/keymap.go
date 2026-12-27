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
	// Core has the theme panel's footer name the key.
	Core        bool
	Destructive bool
}

// groupsKey opens the groups card. The list's last line names it too while a group is
// hidden.
const groupsKey = "g"

// helpKey opens help, and closes it.
const helpKey = "?"

// previewKeyGlyph is the key that opens the preview, and closes it.
const previewKeyGlyph = "␣"

const (
	// openKeyGlyph opens the session under the cursor.
	openKeyGlyph = "⏎"
	// foldKeyGlyph folds what the cursor is on, or opens it.
	foldKeyGlyph = "→"
	// hideKey hides the group the cursor is in.
	hideKey = "h"
	// snoozeKey, renameKey and killKey are for the session under the cursor.
	snoozeKey = "z"
	renameKey = "r"
	killKey   = "k"
)

// Stays a pure static function: the `t`/`m` blocked-key filters are applied at
// the call site, so the descriptor stays a complete statement of the bindings.
// The footer names some of these, in an order of its own (sessions_footer.go).
func sessionsKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: "↑↓", HelpKey: "↑/↓", Action: "move", HelpAction: "Move between sessions"},
		{Key: "^↑/↓", Action: "page", HelpAction: "Page the list, or the preview if open"},
		{Key: openKeyGlyph, Action: "open", HelpAction: "Open the session", OfSession: true},
		{Key: previewKeyGlyph, Action: "preview", HelpAction: "Open or close the preview", OfSession: true},
		{Key: "⇧↑/↓", Action: "scroll", HelpAction: "Scroll the preview, Home/End to its ends"},
		{Key: "PgUp/PgDn", Action: "page preview", HelpAction: "Page the preview: b/f too, u/d by half"},
		{Key: "s", Action: "order", HelpAction: "Order by state, group or most recent"},
		{Key: "⇥", Action: "more keys", HelpAction: "Next order, or act on a match found"},
		{Key: foldKeyGlyph, Action: "fold", HelpAction: "Fold or open a group, or its asleep"},
		{Key: hideKey, Action: "hide", HelpAction: "Hide the group, when by group"},
		{Key: groupsKey, Action: "groups", HelpAction: "Show one group, hide or edit them"},
		{Key: "n", Action: "new", HelpAction: "Start a new session"},
		{Key: "/", Action: "find", HelpAction: "Find a session"},
		{Key: snoozeKey, Action: "snooze", HelpAction: "Snooze the session", OfSession: true},
		{Key: renameKey, Action: "rename", HelpAction: "Rename the session", OfSession: true},
		{Key: killKey, Action: "kill", HelpAction: "Kill the session", OfSession: true, Destructive: true},
		{Key: "e", Action: "edit project", HelpAction: "Edit the session's project", OfSession: true},
		{Key: "m", Action: "pick several", HelpAction: "Pick several to open", OfSession: true},
		{Key: "t", Action: "theme", HelpAction: "Theme picker"},
		{Key: "q", Action: "quit", HelpAction: "Quit"},
		{Key: "esc", Action: "back", HelpAction: "Close the preview, clear, cancel or quit"},
		{Key: helpKey, Action: "help", HelpAction: "Show this help"},
	}
}

// Complete scope — every key the panel dispatches, arrows and paging included.
// Do not trim it to the Core keys the footer shows.
func themePanelKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: "↑↓", HelpKey: "↑/↓", Action: "navigate", HelpAction: "Move selection"},
		{Key: "^↑/↓", Action: "page", HelpAction: "Next / prev page"},
		{Key: "⏎", Action: "set theme", HelpAction: "Set as the theme", Core: true},
		{Key: "d", Action: "set as dark", HelpAction: "Assign to the dark slot", Core: true},
		{Key: "l", Action: "set as light", HelpAction: "Assign to the light slot", Core: true},
		{Key: "esc", Action: "close", HelpAction: "Close the theme picker", Core: true},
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
// A narrow or short terminal is deliberately not filtered: that is a space
// shortage the panel degrades for, not a capability absence.
func (m Model) sessionsHelpKeymap() []keymapEntry {
	entries := sessionsKeymap()
	if m.multiKeyBlocked() {
		entries = dropKeymapKey(entries, "m")
	}
	if m.themeKeyBlocked() {
		entries = dropKeymapKey(entries, "t")
	}
	return entries
}

// Detection resolving unsupported while the mode is open still leaves `m` a live
// row-toggle, hence the second leg.
func (m Model) multiKeyBlocked() bool {
	return m.DetectUnsupported() && !m.multiSelectMode
}

// Under NO_COLOR the panel previews nothing and a commit would persist a choice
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
