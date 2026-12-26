package tui

import "github.com/charmbracelet/x/ansi"

// Text a session or a user wrote is cut here alone, by the cells it is drawn
// in. ansi.Truncate and ansi.TruncateLeft count a character that starts with an
// ASCII one, as a keycap such as 1️⃣ does, by its first byte: one cell, where
// ansi.StringWidth and the terminal give it two.

// cutCells is text cut to room cells, tail among them where any was cut. No
// character is cut in two, and the escape sequences past the cut are kept, so a
// style it falls in still ends.
func cutCells(text string, room int, tail string) string {
	if ansi.StringWidth(text) <= room {
		return text
	}
	room -= ansi.StringWidth(tail)
	if room < 0 {
		return ""
	}
	at := splitCells(text, room)
	return text[:at] + tail + escapesOf(text[at:])
}

// dropCells is text without the characters that fit in its first cells, the
// escape sequences among them kept.
func dropCells(text string, cells int) string {
	at := splitCells(text, cells)
	return escapesOf(text[:at]) + text[at:]
}

// splitCells is where in text the first character starts that doesn't fit in
// room cells, its end where all do.
func splitCells(text string, room int) int {
	var state byte
	at := 0
	for at < len(text) {
		seq, width, n, next := ansi.DecodeSequence(text[at:], state, nil)
		if !isEscape(seq) && width > 0 {
			// DecodeSequence, too, parts an ASCII character from what joins it.
			seq, width = ansi.FirstGraphemeCluster(text[at:], ansi.GraphemeWidth)
			n = len(seq)
		}
		if width > room {
			break
		}
		at, room, state = at+n, room-width, next
	}
	return at
}
