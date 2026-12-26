package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// boxState is how a box stands: at rest, the one the keys are for, or typed in.
type boxState int

const (
	boxAtRest boxState = iota
	// boxChosen is of the one chosen, while the keys are for something else.
	boxChosen
	boxFocused
	boxTyped
)

// boxPad is the blank either side of what a box holds, and boxEdges what the box
// takes of a row beside that.
const (
	boxPad   = 1
	boxEdges = 2 + 2*boxPad
)

// box is content, already drawn, in an outline width cells wide. The outline
// alone says how the box stands, by its weight and its colour: a border owns its
// whole cell, so a fill would leave a gap or run past it.
func (p cardPen) box(content string, width int, at lipgloss.Border, state boxState) []string {
	outline := plain(borderInk)
	switch state {
	case boxChosen:
		at, outline = lipgloss.ThickBorder(), plain(textMuted)
	case boxFocused:
		at, outline = lipgloss.ThickBorder(), bold(accentPrimary)
	case boxTyped:
		at, outline = lipgloss.ThickBorder(), bold(accentAttention)
	}
	inner := max(width-2, 0)
	content = ansi.Truncate(content, max(inner-2*boxPad, 0), "…")
	blank := headerCanvasBg(p.theme, p.colourless)
	pad, rest := blank.Render(spaces(boxPad)), blank.Render(spaces(inner-lipgloss.Width(content)-boxPad))
	return []string{
		p.inked(outline, at.TopLeft+strings.Repeat(at.Top, inner)+at.TopRight),
		p.inked(outline, at.Left) + pad + content + rest + p.inked(outline, at.Right),
		p.inked(outline, at.BottomLeft+strings.Repeat(at.Bottom, inner)+at.BottomRight),
	}
}

func (p cardPen) inked(i ink, text string) string { return p.row(0, false).style(i).Render(text) }

// typing is what is typed into the box the keys are for. While it is on every key
// goes to it, and otherwise they move between the boxes.
type typing struct {
	on    bool
	input textinput.Model
	// opened is what it held as it opened.
	opened string
}

// start has the box typed in, value in it already.
func (t *typing) start(value string) {
	input := stillInput()
	input.Focus()
	input.SetValue(value)
	input.CursorEnd()
	t.on, t.input = true, input
	t.opened = t.value()
}

// typingStep is what a message did to what is typed.
type typingStep int

const (
	typingGoesOn typingStep = iota
	// typingKept is that Enter ended it, and typingDropped that Esc did, or Enter
	// with nothing in it changed.
	typingKept
	typingDropped
)

// step takes in msg, while the box is typed in.
func (t *typing) step(msg tea.Msg) (typingStep, tea.Cmd) {
	if pressed, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case keyIsCode(pressed, tea.KeyEscape):
			t.on = false
			return typingDropped, nil
		case keyIsCode(pressed, tea.KeyEnter):
			t.on = false
			if t.value() == t.opened {
				return typingDropped, nil
			}
			return typingKept, nil
		}
	}
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	return typingGoesOn, cmd
}

// value is what was typed, but for the spaces around it.
func (t typing) value() string { return strings.TrimSpace(t.input.Value()) }

func (p cardPen) typing(t typing, room int) string {
	return p.typed(t.input.Value(), t.input.Position(), room, bold(accentAttention))
}

// cardField is a field's rows, its label first, and which of them must be in view
// while the keys are for it.
type cardField struct {
	rows     []string
	from, to int
}

// field is rows under label, those from from up to to being the ones the keys are
// for. The label stays in view with the first of them.
func (p cardPen) field(label string, focused bool, rows []string, from, to int) cardField {
	i := plain(textMuted)
	if focused {
		i = bold(accentPrimary)
	}
	f := cardField{rows: []string{p.says(inkedText{i, label})}, from: from + 1, to: to + 1}
	if from == 0 {
		f.from = 0
	}
	for _, row := range rows {
		f.rows = append(f.rows, p.holds(row))
	}
	return f
}

// fields has the card's body be fields, a blank between them, the keys being for
// the one at focus.
func (c *card) fields(p cardPen, fields []cardField, focus int) {
	var rows []string
	for i, f := range fields {
		if i > 0 {
			rows = append(rows, p.says())
		}
		if i == focus {
			c.from, c.to = len(rows)+f.from, len(rows)+f.to
		}
		rows = append(rows, f.rows...)
	}
	c.airy, c.rows, c.row = true, len(rows), func(i int) string { return rows[i] }
}

// typed is value being typed, in room cells, its cursor a block over the letter
// it is on.
func (p cardPen) typed(value string, cursor, room int, at ink) string {
	text, on := windowed(value, cursor, room)
	runes := []rune(text)
	if on == len(runes) {
		return p.inked(bold(textPrimary), text) + p.inked(at, cursorBlock)
	}
	under := p.row(0, false).style(at).Reverse(true).Render(string(runes[on]))
	return p.inked(bold(textPrimary), string(runes[:on])) + under + p.inked(bold(textPrimary), string(runes[on+1:]))
}

const cursorBlock = "█"

// windowed is as much of value as shows in room cells with a cell for the
// cursor, which stays in it, and where in that the cursor is.
func windowed(value string, cursor, room int) (string, int) {
	runes := []rune(value)
	cursor = clampInt(cursor, 0, len(runes))
	from := 0
	for from < cursor && ansi.StringWidth(string(runes[from:cursor])) >= room {
		from++
	}
	to := len(runes)
	for to > cursor && ansi.StringWidth(string(runes[from:to])) >= room {
		to--
	}
	return string(runes[from:to]), cursor - from
}

// chip is one of a row of boxes: three rows, each width cells.
type chip struct {
	rows  []string
	width int
}

// chip is text in a box as wide as it is, or what is typed there, once the box
// the keys are for is typed in.
func (p cardPen) chip(text string, state boxState, t typing) chip {
	i := plain(textTertiary)
	if state != boxAtRest {
		i = bold(textPrimary)
	}
	if state == boxFocused && t.on {
		return p.boxedChip(p.typing(t, p.room()-boxEdges), boxTyped)
	}
	return p.boxedChip(p.inked(i, ansi.Truncate(text, p.room()-boxEdges, "…")), state)
}

// slot is where another is added. It has a box only while the keys are for it.
func (p cardPen) slot(text string, focused bool, t typing) chip {
	if focused {
		return p.chip(text, boxFocused, t)
	}
	width := ansi.StringWidth(text)
	blank := p.inked(plain(textSubtle), spaces(width))
	return chip{rows: []string{blank, p.inked(plain(textSubtle), text), blank}, width: width}
}

func (p cardPen) boxedChip(content string, state boxState) chip {
	width := lipgloss.Width(content) + boxEdges
	return chip{rows: p.box(content, width, lipgloss.NormalBorder(), state), width: width}
}

// lineBox is a box for one line of text, as wide as wanted where the card has the
// room.
func (p cardPen) lineBox(text string, wanted int, focused bool, t typing) []string {
	width, state := min(wanted, p.room()), boxAtRest
	content := p.inked(bold(textPrimary), text)
	switch {
	case focused && t.on:
		state, content = boxTyped, p.typing(t, width-boxEdges)
	case focused:
		state = boxFocused
	}
	return p.box(content, width, lipgloss.RoundedBorder(), state)
}

// flow sets chips side by side, on another row where they outgrow the card, and
// gives the rows that the one at is on.
func (p cardPen) flow(chips []chip, at int) (rows []string, from, to int) {
	gap, room := p.inked(plain(textMuted), " "), p.room()
	used := room
	for i, c := range chips {
		if i == 0 || used+1+c.width > room {
			rows, used = append(rows, c.rows...), c.width
		} else {
			for j, row := range c.rows {
				rows[len(rows)-len(c.rows)+j] += gap + row
			}
			used += 1 + c.width
		}
		if i == at {
			from, to = len(rows)-len(c.rows), len(rows)
		}
	}
	return slices.Clip(rows), from, to
}
