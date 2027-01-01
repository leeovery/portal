package capture

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/theme"
)

// pickedThemeSlug is the theme the design was drawn in.
const pickedThemeSlug = "nord-wave"

// picked are the frames the list and its cards were signed off by, each kept as the
// design drew it. Unlike a golden frame, none is ever drawn again: a screen
// that comes to differ from one has left the design. By group, finding and a session just
// snoozed were since decided anew from top to bottom, so their golden frames alone hold them.
var picked = []string{
	"sessions-by-state", "sessions-by-state-phone", "sessions-one-group", "sessions-most-recent",
	"new-session", "new-session-typing", "project-card", "groups", "group-card",
	"preview-beside", "preview-beside-tablet", "preview-phone",
}

// redrawn are the rows of each that a later decision changed, held by their golden frames
// alone: the header, which names every session too; a heading, which has an arrow and
// folds; what is typed in a box, and what more it finds; the footer, which names
// other keys; and by group and by most recent, what an idle session has a part in, which
// waits now. By state such a session has moved besides, as merged has it.
var redrawn = map[string][]int{
	"sessions-by-state":       {2, 5, 10, 20, 26, 29, 44},
	"sessions-by-state-phone": {2, 5, 10, 20, 26, 29, 36},
	"sessions-one-group":      {2, 7, 10, 14, 18, 44},
	"sessions-most-recent":    {2, 15, 18, 19, 20, 44},
	"groups":                  {21, 23},
	"new-session":             {14},
	"new-session-typing":      {14, 32},
	"preview-beside":          {2, 10, 20, 26, 29, 53},
	"preview-beside-tablet":   {2, 10, 20, 26, 29, 44},
	"preview-phone":           {36},
}

// reframed are those with a preview, whose box has since gone back to 1.1.5's colour and
// marker, by the row its title is on, from 1. That is held by their golden frames alone,
// and the rest of its edge to be as it was but for its colour.
var reframed = map[string]int{"preview-beside": 5, "preview-beside-tablet": 5, "preview-phone": 1}

// ofTheNewFrame is whether diff is of the preview's box having gone back so.
func ofTheNewFrame(diff difference, title int, mode colour) bool {
	recoloured := diff.frame
	recoloured.fg = mode
	return diff.row == title || strings.Contains("│╰─╯", diff.frame.glyph) && diff.drawn == recoloured
}

// ofANewColour is whether diff is only of a colour since changed: text that was too faint to
// read, a highlighted name, and a highlighted row's mark, each to the token its
// row's golden frame holds it to.
func ofANewColour(diff difference, th theme.Theme) bool {
	became := func(was, is theme.Token) bool {
		return diff.frame.fg == colourOf(was.Color()) && diff.drawn.fg == colourOf(is.Color())
	}
	was := diff.frame
	was.fg = diff.drawn.fg
	return was == diff.drawn && (became(th.TextSubtle, th.TextMuted) || became(th.TextPrimary, th.TextOnSelection) ||
		became(th.TextMuted, th.TextTertiary))
}

// ages is the column each list's ages end in, from 1. They have since moved a cell to the
// left, for the dot of a session open in a terminal, two cells past them.
var ages = map[string]int{
	"sessions-by-state": 105, "sessions-by-state-phone": 70, "sessions-one-group": 105, "sessions-most-recent": 105,
	"preview-beside": 63, "preview-beside-tablet": 45,
}

func ofTheAge(diff difference, ends int) bool { return diff.col > ends-4 && diff.col <= ends+1 }

// rebanded are those with a band that warns of nothing, whose colours have since gone back
// to 1.1.5's, by the row it is on, from 1. Its text stays as it was, and its golden frame
// alone holds its colours.
var rebanded = map[string]int{"sessions-one-group": 5}

func ofTheNewBand(diff difference, band int) bool {
	return diff.row == band && diff.drawn.glyph == diff.frame.glyph
}

// reboxed are the cards whose boxes have since gone back to 1.1.5's, the outline of each
// light however it stands, and its text and the title in the tokens they had. What they
// say stays as it was, and their golden frames alone hold their colours.
var reboxed = []string{"project-card", "group-card"}

var light = strings.NewReplacer("┏", "┌", "┓", "┐", "┗", "└", "┛", "┘", "━", "─", "┃", "│")

func ofTheNewBoxes(diff difference) bool {
	return diff.drawn.glyph == light.Replace(diff.frame.glyph) && diff.drawn.bg == diff.frame.bg
}

// ofTheSpinner is whether diff is only of the mark of a session working, which has since
// come to spin, on its first frame.
func ofTheSpinner(diff difference) bool {
	was := diff.frame
	was.glyph = firstSpun
	return diff.frame.glyph == "…" && diff.drawn == was
}

// ofTheBar is whether diff is only of the bar a highlighted row has since lost, which its
// tint alone tells.
func ofTheBar(diff difference, selection colour) bool {
	return diff.frame.glyph == "▌" && diff.drawn.glyph == " " && diff.frame.bg == selection && diff.drawn.bg == selection
}

// remarked is frame with what two states have since come to be marked and called: a
// finished session waits, in the same colour, and one asleep has the symbol for sleep.
func remarked(frame grid) grid {
	now := make(grid, len(frame))
	for r, row := range frame {
		now[r] = slices.Clone(row)
		for c := range row {
			switch {
			case row[c].glyph == "✓":
				now[r][c].glyph = "←"
			case spells(row, c, " z "):
				now[r][c+1].glyph = "⏾"
			case spells(row, c, "finished"):
				for i, letter := range "waiting " {
					now[r][c+i].glyph = string(letter)
				}
			}
		}
	}
	return now
}

// spells is whether the cells of row from col read text, a cell to each of its letters.
func spells(row []cell, col int, text string) bool {
	for i, letter := range text {
		if col+i >= len(row) || row[col+i].glyph != string(letter) {
			return false
		}
	}
	return true
}

// byName are those by state, whose sessions, by the newest change under each heading as
// they were picked, have since stood by name there.
var byName = []string{
	"sessions-by-state", "sessions-by-state-phone", "sessions-one-group",
	"preview-beside", "preview-beside-tablet",
}

// sessionLine is a row of the list that is a session's, no heading: its mark, then its name.
var sessionLine = regexp.MustCompile(`^  [ ▌] [^\s▼▶] (\S+(?: \S+)*)`)

// sessionsAt is the row each session in g stands on, from 0, by which run of rows it is
// in, the list's width cut to wide, and its name.
func sessionsAt(g grid, wide int) map[string]int {
	at, run := map[string]int{}, 0
	for r, row := range g {
		text := strings.Join(grid{row[:min(wide, len(row))]}.text(), "")
		if text == "" {
			run++
		} else if m := sessionLine.FindStringSubmatch(text); m != nil {
			at[fmt.Sprint(run, " ", m[1])] = r
		}
	}
	return at
}

// freed is how many rows a list by state has more room in with no heading for the idle:
// that one and the blank under its sessions.
const freed = 2

// merged is frame, by state, with its idle sessions under those that wait, as they have
// since come to: in the wide cells of the list, what was under them stands freed rows
// higher. The rows they have now and those freed, from 1, are restated, so their golden
// frame alone holds them.
func merged(t *testing.T, frame grid, wide int) (now grid, restated []int) {
	t.Helper()
	const markAt = 4
	marked := func(glyph string) (rows []int) {
		for r, row := range frame {
			if len(row) > markAt && row[markAt].glyph == glyph {
				rows = append(rows, r)
			}
		}
		return rows
	}
	waiting, idle := marked("←"), marked("·")
	if len(waiting) == 0 || len(idle) == 0 {
		t.Fatalf("the frame has %d sessions waiting and %d idle, want some of each", len(waiting), len(idle))
	}
	lastWaiting, heading, blank := waiting[len(waiting)-1], idle[0]-1, idle[len(idle)-1]+1
	last := slices.Max(slices.Collect(maps.Values(sessionsAt(frame, wide))))

	now = slices.Clone(frame)
	at := lastWaiting + 1
	put := func(rows ...int) {
		for _, r := range rows {
			width := len(frame[at])
			now[at] = slices.Concat(filled(frame[r], width)[:wide], filled(frame[at], width)[wide:])
			at++
		}
	}
	restate := func(rows ...int) {
		for i := range rows {
			restated = append(restated, at+i+1)
		}
		put(rows...)
	}
	restate(idle...)
	for r := lastWaiting + 1; r <= last; r++ {
		if r < heading || r > blank {
			put(r)
		}
	}
	restate(slices.Repeat([]int{blank}, freed)...)
	return now, restated
}

// asPicked is drawn with each session's row, wide cells of it, where frame has it, under
// the same heading. Those that frame shows and drawn has no room to are off, by the
// row they were on, from 1, and may be of the last run alone.
func asPicked(t *testing.T, frame, drawn grid, wide int) (moved grid, off []int) {
	t.Helper()
	was, is := sessionsAt(frame, wide), sessionsAt(drawn, wide)
	if len(was) == 0 || len(is) < len(was) || len(is) > len(was)+freed {
		t.Fatalf("%d sessions are drawn, where the frame has %d and room for %d more", len(is), len(was), freed)
	}
	last := slices.Max(slices.Collect(maps.Values(was)))
	moved = slices.Clone(drawn)
	for session, r := range was {
		from, there := is[session]
		if there {
			moved[r] = slices.Concat(filled(drawn[from], len(frame[r]))[:wide], filled(drawn[r], len(frame[r]))[wide:])
			continue
		}
		for below := r; below <= last; below++ {
			if !slices.Contains(slices.Collect(maps.Values(was)), below) {
				t.Errorf("%q is no longer under its heading", session)
				break
			}
		}
		off = append(off, r+1)
	}
	return moved, off
}

func TestEachScreenIsAsItWasPicked(t *testing.T) {
	result, rejection, found := theme.NewSilentLoader().LoadBuiltin(pickedThemeSlug)
	if !found || rejection != nil {
		t.Fatalf("the design's theme %q: found %v, rejected %v", pickedThemeSlug, found, rejection)
	}
	for _, name := range picked {
		t.Run(name, func(t *testing.T) {
			kept, err := os.ReadFile(filepath.Join("testdata", "picked", name+ansiExt))
			if err != nil {
				t.Fatal(err)
			}
			frame, err := parse(strings.TrimSuffix(string(kept), "\n"))
			if err != nil {
				t.Fatalf("parsing the picked frame: %v", err)
			}
			frame = remarked(frame)
			d := drawingNamed(t, name)
			drawn, background := drawnIn(t, d, result.Theme)
			var off, restated []int
			wide := d.Size().Width
			if slices.Contains(byName, name) {
				if _, beside := reframed[name]; beside {
					wide = ages[name] + 2
				}
				frame, restated = merged(t, frame, wide)
				drawn, off = asPicked(t, frame, drawn, wide)
			}
			diffs := comparedTo(t, d, frame, drawn, background)
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return slices.Contains(off, diff.row) })
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool {
				return diff.col <= wide && slices.Contains(restated, diff.row)
			})
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return slices.Contains(redrawn[name], diff.row) })
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofANewColour(diff, result.Theme) })
			diffs = slices.DeleteFunc(diffs, ofTheSpinner)
			selection := colourOf(result.Theme.BgSelection.Color())
			diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheBar(diff, selection) })
			if ends, ok := ages[name]; ok {
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheAge(diff, ends) })
			}
			if title, ok := reframed[name]; ok {
				mode := colourOf(result.Theme.AccentMode.Color())
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheNewFrame(diff, title, mode) })
			}
			if band, ok := rebanded[name]; ok {
				diffs = slices.DeleteFunc(diffs, func(diff difference) bool { return ofTheNewBand(diff, band) })
			}
			if slices.Contains(reboxed, name) {
				diffs = slices.DeleteFunc(diffs, ofTheNewBoxes)
			}
			if len(diffs) > 0 {
				t.Error(describe(d.Stem(), diffs))
			}
		})
	}
}
