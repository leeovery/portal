package tui

import (
	"slices"
	"strings"
	"time"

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

// What marks a box without colour, each a boxPad wide.
const (
	boxFocusedMark = "▌"
	boxChosenMark  = "●"
)

// box is content, already drawn, in an outline width cells wide. Its colour alone says
// how the box stands: a border owns its whole cell, so a fill would leave a gap or run
// past it. Without colour a mark in the box's own blank says it, or the cursor of one
// typed in.
func (p cardPen) box(content string, width int, at lipgloss.Border, state boxState) []string {
	outline, mark := plain(borderInk), spaces(boxPad)
	switch state {
	case boxChosen:
		outline, mark = plain(textMuted), boxChosenMark
	case boxFocused:
		outline, mark = plain(accentPrimary), boxFocusedMark
	case boxTyped:
		outline = plain(accentAttention)
	}
	if !p.colourless {
		mark = spaces(boxPad)
	}
	inner := max(width-2, 0)
	content = cutCells(content, max(inner-2*boxPad, 0), "…")
	blank := headerCanvasBg(p.theme, p.colourless)
	pad, rest := blank.Render(mark), blank.Render(spaces(inner-lipgloss.Width(content)-boxPad))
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
	// saving is that what was typed is a group's name being saved, which the box
	// shows until that is over, the keys moving on from it meanwhile.
	saving bool
	// refusal is why a name typed in it couldn't be saved. asRefused is that it holds
	// that name still, and told when the card said what Enter on it now does.
	refusal   error
	asRefused bool
	told      time.Time
}

// reopen has what it holds typed in again.
func (t *typing) reopen() { t.on, t.saving = true, false }

// refused has a name that couldn't be saved, why saying so, typed in again.
func (t *typing) refused(why error) {
	t.reopen()
	t.refusal, t.asRefused, t.told = why, true, time.Time{}
}

// unanswered reports whether Enter, at now, may have been pressed before the user
// could read what it does to a name refused.
func (t *typing) unanswered(now time.Time) bool {
	if t.asRefused && t.told.IsZero() {
		t.told = now
	}
	return t.asRefused && now.Before(t.told.Add(moveSettle))
}

// atRest is what the box holds while no key goes to it: text, or a name being saved.
func (t typing) atRest(text string) string {
	if t.saving {
		return t.value()
	}
	return text
}

// start has the box typed in, value in it already.
func (t *typing) start(value string) {
	input := stillInput()
	input.Focus()
	input.SetValue(value)
	input.CursorEnd()
	*t = typing{on: true, input: input}
	t.opened = t.value()
}

const promptMark = "/ "

// promptBox is a card's one line typed into, over the list it narrows, placeholder
// standing in it while it is empty, in the find box's own colour.
func (p cardPen) promptBox(input textinput.Model, placeholder string) string {
	row := p.row(p.room(), false)
	row.put(plain(accentAttention), promptMark)
	row.cells.WriteString(p.typed(input.Value(), input.Position(), p.room()-row.at, plain(accentAttention), plain(accentAttention)))
	if input.Value() == "" {
		row.put(plain(textSubtle), " "+placeholder)
	}
	return p.holds(cutCells(row.cells.String(), p.room(), ""))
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
	was := t.input.Value()
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	t.asRefused = t.asRefused && t.input.Value() == was
	return typingGoesOn, cmd
}

// value is what was typed, but for the spaces around it.
func (t typing) value() string { return strings.TrimSpace(t.input.Value()) }

func (p cardPen) typing(t typing, room int) string {
	return p.typed(t.input.Value(), t.input.Position(), room, plain(textPrimary), bold(accentAttention))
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
func (p cardPen) typed(value string, cursor, room int, letters, at ink) string {
	text, on := windowed(value, cursor, room)
	runes := []rune(text)
	if on == len(runes) {
		return p.inked(letters, text) + p.inked(at, cursorBlock)
	}
	under := p.row(0, false).style(at).Reverse(true).Render(string(runes[on]))
	return p.inked(letters, string(runes[:on])) + under + p.inked(letters, string(runes[on+1:]))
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
	if state == boxFocused && t.on {
		return p.boxedChip(p.typing(t, p.room()-boxEdges), boxTyped)
	}
	if state == boxFocused {
		text = t.atRest(text)
	}
	return p.boxedChip(p.inked(plain(textPrimary), cutCells(text, p.room()-boxEdges, "…")), state)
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
	content := p.inked(plain(textPrimary), text)
	switch {
	case focused && t.on:
		state, content = boxTyped, p.typing(t, width-boxEdges)
	case focused:
		state, content = boxFocused, p.inked(plain(textPrimary), t.atRest(text))
	}
	return p.box(content, width, lipgloss.RoundedBorder(), state)
}

// chipRow is a field of values, each in a box, with a slot past the last where
// another is added.
type chipRow struct {
	values []string
	// at is the value the keys are for, one past the last being the slot.
	at int
}

func (r chipRow) onSlot() bool { return r.at == len(r.values) }

func (r *chipRow) toSlot() { r.at = len(r.values) }

func (r *chipRow) move(delta int) { r.at = clampInt(r.at+delta, 0, len(r.values)) }

// follow has the row hold values, the keys staying for the one they are for, or once
// that has gone, for the slot.
func (r *chipRow) follow(values []string) {
	at := slices.Index(values, r.value())
	r.values = values
	if r.at = at; at < 0 {
		r.toSlot()
	}
}

// value is what the box the keys are for opens on, empty for the slot.
func (r chipRow) value() string {
	if r.onSlot() {
		return ""
	}
	return r.values[r.at]
}

// keep has the box the keys are for hold value. An empty one goes, and so does one
// that repeats another. store and remove make each change where the values are
// kept, reporting whether they could, and the row has what they left there: the old
// value goes only once the new one is stored, so a failure between leaves both.
func (r *chipRow) keep(value string, store, remove func(value string) bool) {
	was := r.value()
	switch {
	case value == was:
	case value == "" || slices.Contains(r.values, value):
		if was == "" || r.drop(remove) {
			r.toSlot()
		}
	case store(value):
		r.values = slices.Insert(slices.Clone(r.values), r.at, value)
		if was == "" {
			r.toSlot()
			return
		}
		r.dropAt(r.at+1, remove)
	}
}

// drop takes out the value the keys are for, reporting whether remove could.
func (r *chipRow) drop(remove func(value string) bool) bool { return r.dropAt(r.at, remove) }

func (r *chipRow) dropAt(i int, remove func(value string) bool) bool {
	if !remove(r.values[i]) {
		return false
	}
	r.values = slices.Delete(slices.Clone(r.values), i, i+1)
	return true
}

// chipRow is r's rows, slot its slot's text, and those that must be in view.
func (p cardPen) chipRow(r chipRow, slot string, focused bool, t typing) (rows []string, from, to int) {
	chips := make([]chip, 0, len(r.values)+1)
	for i, value := range r.values {
		state := boxAtRest
		if focused && i == r.at {
			state = boxFocused
		}
		chips = append(chips, p.chip(value, state, t))
	}
	chips = append(chips, p.slot(slot, focused && r.onSlot(), t))
	return p.flow(chips, r.at)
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
