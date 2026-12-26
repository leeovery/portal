package tui

import (
	"slices"
)

// Descriptors drive display only, not dispatch — a binding change must also be
// made in the per-page Update switch.
type keymapEntry struct {
	Key string
	// HelpKey is the help-modal key form; empty falls back to Key.
	HelpKey string
	Action  string
	// HelpAction is the help-modal label; empty falls back to Action.
	HelpAction string
	Core       bool
	// RightAligned pins the entry to the footer's right edge; at most one
	// entry sets it.
	RightAligned bool
	Destructive  bool
}

// Shared so the arrow glyphs and help labels cannot diverge between descriptors.
func navKeymapEntries() []keymapEntry {
	return []keymapEntry{
		{Key: "↑↓", HelpKey: "↑/↓", Action: "navigate", HelpAction: "Move selection"},
		{Key: "^↑/↓", Action: "page", HelpAction: "Next / prev page"},
	}
}

// groupsKey is the key the list's last line names while a group is hidden.
const groupsKey = "g"

// previewKeyGlyph is the key that opens the preview, and closes it.
const previewKeyGlyph = "␣"

// Stays a pure static function: the `t`/`m` blocked-key filters are applied at
// the call site, so the descriptor stays a complete statement of the bindings.
// The footer names some of these, in an order of its own (sessions_footer.go).
func sessionsKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: "↑↓", HelpKey: "↑/↓", Action: "move", HelpAction: "Move between sessions"},
		{Key: "^↑/↓", Action: "page", HelpAction: "Page the list, or the preview if open"},
		{Key: "⏎", Action: "open", HelpAction: "Open the session"},
		{Key: previewKeyGlyph, Action: "preview", HelpAction: "Open or close the preview"},
		{Key: "⇧↑/↓", Action: "scroll", HelpAction: "Scroll the preview"},
		{Key: "Home/End", Action: "top/foot", HelpAction: "Go to the preview's top or foot"},
		{Key: "s", Action: "order", HelpAction: "Order by state, group or most recent"},
		{Key: "→", Action: "fold", HelpAction: "Fold or open a group, or its asleep"},
		{Key: "h", Action: "hide", HelpAction: "Hide the group, when by group"},
		{Key: groupsKey, Action: "show hidden", HelpAction: "Show hidden groups"},
		{Key: "n", Action: "new", HelpAction: "New session in this folder"},
		{Key: "/", Action: "find", HelpAction: "Find a session"},
		{Key: "z", Action: "snooze", HelpAction: "Snooze the session"},
		{Key: "r", Action: "rename", HelpAction: "Rename the session"},
		{Key: "k", Action: "kill", HelpAction: "Kill the session", Destructive: true},
		{Key: "e", Action: "edit project", HelpAction: "Edit the session's project"},
		{Key: "m", Action: "pick several", HelpAction: "Pick several to open"},
		{Key: "x", Action: "projects", HelpAction: "Switch to Projects"},
		{Key: "t", Action: "theme", HelpAction: "Theme picker"},
		{Key: "q", Action: "quit", HelpAction: "Quit"},
		{Key: "esc", Action: "back", HelpAction: "Clear, cancel or quit"},
		{Key: "?", Action: "help", HelpAction: "Show this help", RightAligned: true},
	}
}

// Stays a pure static function: the `t` blocked-key filter is applied at the call site.
func projectsKeymap() []keymapEntry {
	return slices.Concat(navKeymapEntries(), []keymapEntry{
		{Key: "⏎", Action: "new session", HelpAction: "New session from project", Core: true},
		{Key: "x", Action: "sessions", HelpAction: "Switch to Sessions", Core: true},
		{Key: "e", Action: "edit", HelpAction: "Edit project", Core: true},
		{Key: "/", Action: "filter", HelpAction: "Filter projects", Core: true},
		{Key: "t", Action: "theme", HelpAction: "Theme picker", Core: true},
		{Key: "d", Action: "delete", HelpAction: "Delete project", Destructive: true},
		{Key: "n", Action: "new in cwd", HelpAction: "New session in cwd"},
		{Key: "q", Action: "quit", HelpAction: "Quit"},
		{Key: "esc", Action: "back", HelpAction: "Back / quit"},
		{Key: "?", Action: "help", HelpAction: "Show this help", Core: true, RightAligned: true},
	})
}

// Complete scope — every key the panel dispatches, arrows and paging included.
// Do not trim it to the Core keys the footer shows.
func themePanelKeymap() []keymapEntry {
	return slices.Concat(navKeymapEntries(), []keymapEntry{
		{Key: "⏎", Action: "set theme", HelpAction: "Set as the theme", Core: true},
		{Key: "d", Action: "set as dark", HelpAction: "Assign to the dark slot", Core: true},
		{Key: "l", Action: "set as light", HelpAction: "Assign to the light slot", Core: true},
		{Key: "esc", Action: "close", HelpAction: "Close the theme picker", Core: true},
	})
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

// A footer-copy source, not a help reference — no Core/RightAligned flags.
func commandPendingKeymap() []keymapEntry {
	return []keymapEntry{
		{Key: "enter", HelpKey: "⏎", Action: "run here"},
		{Key: "n", Action: "run in cwd"},
		{Key: "esc", Action: "cancel"},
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
		keymapEntry{Key: "⇧↑/↓", Action: "scroll", HelpAction: "Scroll"},
		keymapEntry{Key: "^↑/↓", Action: "page", HelpAction: "Page up or down"},
		keymapEntry{Key: "Home/End", Action: "top/foot", HelpAction: "Go to the top or foot"},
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
	if len(m.hiddenGroups()) == 0 {
		entries = dropKeymapKey(entries, groupsKey)
	}
	return entries
}

// Filters `t` alone — `m` is a Sessions binding this page never lists.
func (m Model) projectsHelpKeymap() []keymapEntry {
	entries := projectsKeymap()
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
