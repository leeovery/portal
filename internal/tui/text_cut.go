package tui

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/resolver"
)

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

// excerpt is the part of a text there is room for, from the byte from up to to, more of
// it being cut on a side that isn't the text's own end.
type excerpt struct {
	text     string
	from, to int
}

func (e excerpt) cutBefore() bool { return e.from > 0 }
func (e excerpt) cutAfter() bool  { return e.to < len(e.text) }

const cutMark = "…"

// startOf is the start of text that room cells have room for, as cutCells has it.
func startOf(text string, room int) excerpt {
	if ansi.StringWidth(text) <= room {
		return excerpt{text: text, to: len(text)}
	}
	return excerpt{text: text, to: splitCells(text, max(room-ansi.StringWidth(cutMark), 0))}
}

// endingIn is the end of text that room cells have room for.
func endingIn(text string, room int) excerpt {
	if ansi.StringWidth(text) <= room {
		return excerpt{text: text, to: len(text)}
	}
	return excerpt{text: text, from: lastCells(text, max(room-ansi.StringWidth(cutMark), 0)), to: len(text)}
}

// around is the part of text that room cells have room for with span in it, or the
// start of that: all of it, else its end, which says the most of a path, else its start,
// else span with as much on either side of it.
func around(text string, room int, span resolver.Span) excerpt {
	mark := ansi.StringWidth(cutMark)
	whole := startOf(text, room)
	if !whole.cutAfter() || room <= 2*mark {
		return whole
	}
	if from := lastCells(text, room-mark); from <= span.From {
		return excerpt{text: text, from: from, to: len(text)}
	}
	if span.To <= whole.to {
		return whole
	}
	room -= 2 * mark
	spare := max(room-ansi.StringWidth(text[span.From:span.To]), 0)
	from := lastCells(text[:span.From], spare/2)
	return excerpt{text: text, from: from, to: from + splitCells(text[from:], room)}
}

// lastCells is where in text the last of its characters start that fit in cells.
func lastCells(text string, cells int) int {
	at := splitCells(text, max(ansi.StringWidth(text)-cells, 0))
	for ansi.StringWidth(text[at:]) > cells {
		cluster, _ := ansi.FirstGraphemeCluster(text[at:], ansi.GraphemeWidth)
		at += len(cluster)
	}
	return at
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
