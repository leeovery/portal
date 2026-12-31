package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// Each state is told by its glyph and its word, so both must be its own.
func TestEveryStateHasAMarkOfItsOwn(t *testing.T) {
	glyphs, words := map[string]sessionState{}, map[string]sessionState{}
	for state := range stateCount {
		look := state.look()
		if other, taken := glyphs[look.glyph]; taken || ansi.StringWidth(look.glyph) != 1 {
			t.Errorf("state %d's mark %q is state %d's too, or not one cell", state, look.glyph, other)
		}
		if other, taken := words[look.word]; taken {
			t.Errorf("state %d's word %q is state %d's too", state, look.word, other)
		}
		glyphs[look.glyph], words[look.word] = state, state
	}
}

// With no colour the page is glyphs, words and weight, and says the same.
func TestWithoutColourARowSaysAllItDoesInColour(t *testing.T) {
	for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
		m := listModel(t, order, 120, 40, orderedSessions(), orderedCatalog("Lumen"))
		coloured := listText(m)
		m.colourless = true
		if got := listText(m); got != coloured {
			t.Errorf("%s without colour reads\n%s\nwant\n%s", order, got, coloured)
		}
		if drawn := listView(m) + m.sessionsHeader(); frameHasAnyForegroundSGR(t, drawn) || frameHasAnyBackgroundSGR(t, drawn) {
			t.Errorf("%s without colour carries some: %q", order, escSeq(drawn))
		}
		if !strings.Contains(headerText(m), "["+orderNames[orderIndex(t, order)].name+"]") {
			t.Errorf("%s without colour isn't told from the others: %q", order, headerText(m))
		}
	}
}

func orderIndex(t *testing.T, order prefs.SessionListMode) int {
	t.Helper()
	for i, o := range orderNames {
		if o.order == order {
			return i
		}
	}
	t.Fatalf("no order %q", order)
	return 0
}

// A row of a hundred days or more moves nothing, on it or any other: its age takes a cell
// of the gap before it.
func TestAnAgeOfAHundredDaysMovesNothing(t *testing.T) {
	const day = 24 * time.Hour
	for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState} {
		for width := 30; width <= 173; width++ {
			rowOf := func(age time.Duration) string {
				s := in(acmeAPI, doing(strings.Repeat("long-name-", 8), agents.Working, age))
				s.Attached = true
				m := listModel(t, order, width, 30, []Session{s}, orderedCatalog())
				for row := range strings.SplitSeq(ansi.Strip(listView(m)), "\n") {
					if strings.Contains(row, "long-") {
						return row
					}
				}
				t.Fatalf("%s at %d cells: no row names it", order, width)
				return ""
			}
			older, newer := rowOf(123*day), rowOf(99*day)
			if strings.Replace(older, " 123d", "  99d", 1) != newer || !strings.Contains(older, " 123d ●") {
				t.Fatalf("%s at %d cells: the rows are\n%q\n%q\nwant them alike but for the age", order, width, older, newer)
			}
		}
	}
}

func TestARowSaysMoreTheWiderTheTerminal(t *testing.T) {
	sessions := []Session{in(acmeAPI, doing("schema", agents.Working, 9*time.Minute))}
	for _, tt := range []struct {
		width       int
		place, word bool
	}{{40, false, false}, {55, false, false}, {56, true, false}, {99, true, false}, {100, true, true}, {173, true, true}} {
		m := listModel(t, prefs.ModeMostRecent, tt.width, 30, sessions, orderedCatalog())
		row := rowWith(t, m, "schema")
		if got := strings.Contains(row, "acme/api"); got != tt.place {
			t.Errorf("at %d cells the row says where: %v, want %v: %q", tt.width, got, tt.place, row)
		}
		if got := strings.Contains(row, "working"); got != tt.word {
			t.Errorf("at %d cells the row says its state: %v, want %v: %q", tt.width, got, tt.word, row)
		}
		if got := strings.Contains(headerText(m), "running"); got != tt.word {
			t.Errorf("at %d cells the header counts the sessions: %v, want %v", tt.width, got, tt.word)
		}
		if !strings.HasSuffix(row, "9m") {
			t.Errorf("at %d cells the row is %q, want its age at the right", tt.width, row)
		}
	}

	m := listModel(t, prefs.ModeByState, 173, 30, sessions, orderedCatalog())
	if row := rowWith(t, m, "schema"); strings.Contains(row, "working") {
		t.Errorf("the row is %q, want no word its heading says already", row)
	}
}

// Whatever its label and its project are called, a row is exactly the list's
// width, its age whole, and no character on it cut in two.
func TestARowFitsWhateverItsNamesAre(t *testing.T) {
	labels := []string{
		strings.Repeat("a very long name of a session ", 8),
		strings.Repeat("設計書の見直し", 12),
		strings.Repeat("👩‍💻🇯🇵é", 20),
		"é",
	}
	for _, label := range labels {
		s := in(acmeAPI, doing("one", agents.Working, 9*time.Minute))
		s.Label = label
		catalog := project.Catalog{
			Projects: []project.Project{{Path: acmeAPI, Name: label, Group: label}}, Groups: []project.Group{{Name: label}},
		}
		for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
			for width := 40; width <= 180; width++ {
				m := listModel(t, order, width, 20, []Session{s}, catalog)
				for line := range strings.SplitSeq(listView(m), "\n") {
					if line != "" && lipgloss.Width(line) != m.contentWidth() {
						t.Fatalf("%s at %d: a line of %d cells, want %d: %q", order, width, lipgloss.Width(line), m.contentWidth(), ansi.Strip(line))
					}
				}
				text := listText(m)
				if strings.ContainsRune(text, '�') || !strings.Contains(text, "9m") {
					t.Fatalf("%s at %d reads\n%s\nwant its age whole and no character cut", order, width, text)
				}
			}
		}
	}
}

// The heading says a session runs a program, so its row says which, where there is
// room for a word, cut to its column, with every other cell where it stands for
// one at a shell.
func TestARowNamesTheProgramItsSessionRuns(t *testing.T) {
	long := strings.Repeat("設計", 60)
	for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeMostRecent} {
		for width := 40; width <= 180; width++ {
			row := func(program string) string {
				s := in(acmeAPI, unheard("one", program, 9*time.Minute))
				s.Label = strings.Repeat("ledger ", 20)
				m := listModel(t, order, width, 20, []Session{s}, orderedCatalog())
				row := rowWith(t, m, "ledger")
				if got := lipgloss.Width(row); got != m.contentWidth()-dotCells {
					t.Fatalf("%s at %d: a row of %d cells, want %d: %q", order, width, got, m.contentWidth(), row)
				}
				return row
			}
			said, cut := row("npm"), row(long)
			if got := strings.Contains(said, " npm "); got != (width >= wordWidth) {
				t.Errorf("%s at %d cells the row names the program: %v, in %q", order, width, got, said)
			}
			if width < wordWidth {
				continue
			}
			before, after, _ := strings.Cut(said, "npm")
			if !strings.HasPrefix(cut, before+"設") || !strings.HasSuffix(cut, "9m") || !strings.Contains(cut, "…  ") {
				t.Errorf("%s at %d cells the row is\n%q, want the name cut to where %q has it, before %q", order, width, cut, said, after)
			}
		}
	}
}

func TestALongNameIsCutWithAnEllipsis(t *testing.T) {
	s := in(acmeAPI, doing("one", agents.Working, 9*time.Minute))
	s.Label = strings.Repeat("設計", 40)
	for _, width := range []int{40, 56, 120} {
		m := listModel(t, prefs.ModeByState, width, 20, []Session{s}, orderedCatalog())
		row := rowWith(t, m, "設計")
		name, rest, cut := strings.Cut(row[strings.Index(row, "設"):], "…")
		if !cut || strings.Trim(name, "設計") != "" || !strings.HasPrefix(rest, "  ") {
			t.Errorf("at %d cells the row is %q, want its name cut with … and parted from what follows", width, row)
		}
	}
}

func TestTheRowsOfAPick(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 120, 30, orderedSessions(), orderedCatalog())
	m.multiSelectMode, m.selectedSessions = true, markedSet("draft", "chart")
	m.goneFlagged = markedSet("chart")
	th := m.themeState.active
	for _, tt := range []struct {
		cursor, name string
		box          string
		ink          theme.Token
		tinted       bool
		colourless   string
	}{
		{"ledger", "draft", pickedBox, th.AccentPrimary, false, "■ ? draft"},
		{"ledger", "ledger", unpickedBox, th.TextTertiary, true, "▌□"},
		{"draft", "ledger", unpickedBox, th.TextMuted, false, "□ "},
		{"draft", "draft", pickedBox, th.AccentPrimary, true, "▌■? draft"},
	} {
		t.Run(tt.name+" with the cursor on "+tt.cursor, func(t *testing.T) {
			m := m
			m.moveSessionCursor(tt.cursor)
			row := inkedRow(t, m, tt.name)
			if text := ansi.Strip(row); !strings.HasPrefix(text, tt.box+" ") {
				t.Errorf("the row is %q, want it to begin with %s", text, tt.box)
			}
			if got := inkedAs(t, row, tt.ink); !strings.HasPrefix(got, tt.box) {
				t.Errorf("%q is in the box's colour, want its box", got)
			}
			if got := strings.Contains(row, tokenBgSeq(t, th.BgSelection)); got != tt.tinted {
				t.Errorf("the row has the highlight's tint %v, want %v", got, tt.tinted)
			}
			m.colourless = true
			if got := ansi.Strip(inkedRow(t, m, tt.name)); !strings.HasPrefix(got, tt.colourless) {
				t.Errorf("with no colour the row is %q, want it to begin %q", got, tt.colourless)
			}
		})
	}
	row := rowWith(t, m, "chart")
	if !strings.Contains(row, flashWarningGlyph) || !strings.HasSuffix(row, goneBadge) || strings.Contains(row, "…") {
		t.Errorf("the row of one a pre-flight found gone is %q, want ⚠ for its mark and %q for its age", row, goneBadge)
	}
}

// While sessions are picked every one listed has a box and nothing else does, and no cell
// past the box moves as a pick begins, goes on or ends.
func TestEverySessionHasABoxOnlyWhilePicking(t *testing.T) {
	boxes := strings.NewReplacer(pickedBox, " ", unpickedBox, " ", selectorBar, " ")
	sessions := append(orderedSessions(), Session{Name: "mute", NotAnswering: true}, Session{Name: "early", Asleep: true})
	for _, o := range orderNames {
		for _, colourless := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, colourless %v", o.name, colourless), func(t *testing.T) {
				m := listModel(t, o.order, 120, 60, sessions, orderedCatalog())
				m.colourless = colourless
				beingKilled("ledger")(&m)
				m.moveSessionCursor("ledger")
				before := listText(m)
				boxed := func(m Model, picked ...string) {
					t.Helper()
					rows := strings.Split(ansi.Strip(listView(m)), "\n")
					for i, line := range m.sessionList.lines() {
						want := ""
						if line.lineKind == lineSession {
							want = unpickedBox
							if slices.Contains(picked, m.sessionList.VisibleItems()[line.item].(SessionItem).Session.Name) {
								want = pickedBox
							}
						}
						start := ansi.Cut(rows[i], 0, markColumn)
						if got := strings.Trim(start, " "+selectorBar); got != want {
							t.Errorf("row %q has the box %q, want %q", rows[i], got, want)
						}
					}
					if got := boxes.Replace(listText(m)); got != boxes.Replace(before) {
						t.Errorf("more than the boxes changed:\n%s\nwas\n%s", got, before)
					}
				}
				m, _ = pressKeys(m, press('m'))
				boxed(m, "ledger")
				m, _ = pressKeys(m, press('m'))
				boxed(m)
				m, _ = pressKeys(m, press('m'))
				boxed(m, "ledger")
				m, _ = pressKeys(m, keyEsc)
				if got := listText(m); got != before {
					t.Errorf("with the pick over the list is\n%s\nwant it as it was\n%s", got, before)
				}
			})
		}
	}
}

// A picked session's name is bold and in its box's colour whatever its state, highlighted
// or not, and nothing else on its row changes. With no colour the box alone says it.
func TestThePickedNameHasTheBoxesColour(t *testing.T) {
	sessions := append(orderedSessions(), Session{Name: "mute", NotAnswering: true}, Session{Name: "early", Asleep: true})
	m := listModel(t, prefs.ModeAll, 120, 60, sessions, orderedCatalog())
	m.multiSelectMode, m.selectedSessions = true, map[string]struct{}{}
	th := m.themeState.active
	pickedOf := func(m Model, name string) Model { m.selectedSessions = markedSet(name); return m }
	for _, s := range sessions {
		for _, cursor := range []string{s.Name, "ledger", "draft"} {
			m.moveSessionCursor(cursor)
			row, was := inkedRow(t, pickedOf(m, s.Name), s.Name), inkedRow(t, m, s.Name)
			if got, want := inkedAs(t, row, th.AccentPrimary), pickedBox+"|"+s.Name; got != want {
				t.Errorf("%s with the cursor on %s: %q is in the box's colour, want %q", s.Name, cursor, got, want)
			}
			if !strings.Contains(row, "\x1b[1;"+tokenFgSeq(t, th.AccentPrimary)) {
				t.Errorf("%s's name isn't bold: %q", s.Name, row)
			}
			_, rest, _ := strings.Cut(row, s.Name)
			if _, wasRest, _ := strings.Cut(was, s.Name); rest != wasRest {
				t.Errorf("past %s's name the row is %q, want it as it was, %q", s.Name, rest, wasRest)
			}
			plain := m
			plain.colourless = true
			got := strings.Replace(inkedRow(t, pickedOf(plain, s.Name), s.Name), "\x1b[1m"+pickedBox+"\x1b[m", unpickedBox, 1)
			if want := inkedRow(t, plain, s.Name); got != want {
				t.Errorf("with no colour %s's row is %q but for its box, want it as it was, %q", s.Name, got, want)
			}
		}
	}
}

// What a filter found in a picked name keeps its mark there.
func TestWhatWasFoundInAPickedNameIsMarked(t *testing.T) {
	for _, slug := range theme.BuiltinSlugs() {
		th := themetest.Builtin(t, slug)
		m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("ledger", agents.Shell, time.Hour), doing("ledges", agents.Shell, time.Hour)}, project.Catalog{})
		m.themeState.active = th
		m, _ = pressKeys(finding(m, "edg"), keyEnter)
		m.multiSelectMode, m.selectedSessions = true, markedSet("ledger", "ledges")
		for _, tt := range []struct{ name, marked, rest string }{{"ledger", "edg", "l|er"}, {"ledges", "edg", "l|es"}} {
			row := inkedRow(t, m, tt.name)
			if got := inkedAs(t, row, th.AccentAttention); got != tt.marked {
				t.Errorf("%s: in %s %q is marked, want %q", slug, tt.name, got, tt.marked)
			}
			if got := inkedAs(t, row, th.AccentPrimary); got != pickedBox+"|"+tt.rest {
				t.Errorf("%s: in %s %q is in the box's colour, want the box and %q", slug, tt.name, got, tt.rest)
			}
		}
	}
}

func TestABoxIsOneCell(t *testing.T) {
	for _, box := range []string{pickedBox, unpickedBox} {
		if got := ansi.StringWidth(box); got != 1 {
			t.Errorf("%s takes %d cells, want 1", box, got)
		}
	}
}

// One a pre-flight found gone ends in that, though the listing had a terminal on it.
func TestASessionGoneHasNoDot(t *testing.T) {
	s := doing("alpha", agents.Waiting, time.Hour)
	s.Attached = true
	for _, width := range []int{50, 73, 120} {
		m := listModel(t, prefs.ModeAll, width, 30, []Session{s}, project.Catalog{})
		m.goneFlagged = markedSet("alpha")
		if row := rowWith(t, m, "alpha"); !strings.HasSuffix(row, goneBadge) || strings.Contains(row, openDot) {
			t.Errorf("at %d cells the row is %q, want no dot", width, row)
		}
	}
}

// A session that isn't answering says so at every width, where a heading doesn't: with no
// column for it, at the right, where the place gives way.
func TestASessionNotAnsweringSaysSoAtEveryWidth(t *testing.T) {
	const name = "a name long enough to be cut before the words that follow it are"
	mute := in(acmeAPI, Session{Name: name, NotAnswering: true})
	for width := 40; width <= 173; width++ {
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByGroup, prefs.ModeMostRecent} {
			m := listModel(t, order, width, 30, []Session{mute}, orderedCatalog())
			row := rowWith(t, m, "a name")
			if strings.Count(row, "not answering") != 1 || width < wordWidth && !strings.HasSuffix(row, "  not answering") {
				t.Fatalf("%s at %d cells: the row is %q, want the words once, at its right", order, width, row)
			}
			if cells := lipgloss.Width(strings.TrimRight(ansi.Strip(inkedRow(t, m, "a name")), " ")); cells > m.contentWidth() {
				t.Fatalf("%s at %d cells: the row is %d wide", order, width, cells)
			}
		}
	}
	short := in(acmeAPI, Session{Name: "one", NotAnswering: true})
	for width := placeWidth; width < wordWidth; width++ {
		row := rowWith(t, listModel(t, prefs.ModeAll, width, 30, []Session{short}, orderedCatalog()), "one")
		_, place, _ := strings.Cut(strings.TrimSuffix(row, "not answering"), "one")
		if place = strings.TrimSpace(place); place != "" && ansi.StringWidth(place) < leastFolderCells {
			t.Errorf("at %d cells the row is %q, want its place given way", width, row)
		}
	}
	if row := rowWith(t, listModel(t, prefs.ModeByState, 73, 30, []Session{mute}, orderedCatalog()), "a name"); strings.Contains(row, "answering") {
		t.Errorf("under the heading that says so the row is %q", row)
	}
}

func TestAges(t *testing.T) {
	for age, want := range map[time.Duration]string{
		0: "now", 59 * time.Second: "now", -time.Minute: "now", time.Minute: "1m", 59*time.Minute + 59*time.Second: "59m",
		time.Hour: "1h", 23*time.Hour + 59*time.Minute: "23h", 24 * time.Hour: "1d", 400 * 24 * time.Hour: "400d",
	} {
		if got := ageLabel(doing("one", agents.Waiting, age), testNow); got != want {
			t.Errorf("an age of %v reads %q, want %q", age, got, want)
		}
	}
	for name, s := range map[string]Session{"not known": {Name: "one"}, "not answering": func() Session {
		s := doing("one", agents.Waiting, time.Hour)
		s.NotAnswering = true
		return s
	}()} {
		if got := ageLabel(s, testNow); got != "" {
			t.Errorf("an age %s reads %q, want nothing", name, got)
		}
	}
}

// The moment nextAge names is the first at which an age drawn reads otherwise.
func TestNextAge(t *testing.T) {
	for _, age := range []time.Duration{0, 30 * time.Second, 59 * time.Minute, 90 * time.Minute, 23*time.Hour + time.Minute, 50 * time.Hour} {
		s := doing("one", agents.Waiting, age)
		at := nextAge([]Session{{Name: "untold"}, s, doing("two", agents.Waiting, 400*24*time.Hour)}, testNow)
		if !at.After(testNow) || ageLabel(s, at) == ageLabel(s, testNow) || ageLabel(s, at.Add(-time.Nanosecond)) != ageLabel(s, testNow) {
			t.Errorf("an age of %v next changes at %v, want the first moment it reads otherwise", age, at.Sub(testNow))
		}
	}
	if at := nextAge([]Session{{Name: "untold"}}, testNow); !at.IsZero() {
		t.Errorf("with no age drawn the next changes at %v, want never", at)
	}
}

// The highlighted row is told by its tint alone, in all its cells whatever it says, and
// with no colour by the bar at its left.
func TestTheCursorsRowIsTintedFromEdgeToEdge(t *testing.T) {
	row := func(t *testing.T, m Model) string {
		t.Helper()
		l := m.sessionList
		lines := l.lines()
		at := slices.IndexFunc(lines, func(line listLine) bool { return line.item == l.cursor })
		return m.sessionRows().draw(l)[at-l.view(lines).from]
	}
	stages := map[string]func(m Model) Model{
		"on the list": func(m Model) Model { return m },
		"in a pick":   func(m Model) Model { m, _ = pressKeys(m, press('m')); return m },
		"found":       func(m Model) Model { m, _ = pressKeys(finding(m, "e"), keyEnter); return m },
		"on their way out": func(m Model) Model {
			for _, s := range m.sessions {
				beingKilled(s.Name)(&m)
			}
			return m
		},
		"gone": func(m Model) Model { m.goneFlagged = markedSet("ledger", "draft"); return m },
	}
	forEachBuiltinTheme(t, func(t *testing.T, th theme.Theme) {
		for name, stage := range stages {
			for _, width := range []int{20, 40, 73, 120} {
				for _, o := range orderNames {
					m := listModel(t, o.order, width, 30, orderedSessions(), orderedCatalog())
					m.themeState.active = th
					m = stage(m)
					for range len(m.sessionList.VisibleItems()) {
						drawn := row(t, m)
						for col, cell := range scanCellBackgrounds(drawn) {
							if want := selectionBgParams(t, th); cell.params != want {
								t.Fatalf("%s, %s at %d: cell %d of the cursor's row is on %q, want %q: %q", name, o.name, width, col, cell.params, want, ansi.Strip(drawn))
							}
						}
						if strings.Contains(drawn, selectorBar) {
							t.Fatalf("%s, %s at %d: the cursor's row has a bar beside its tint: %q", name, o.name, width, ansi.Strip(drawn))
						}
						plain := m
						plain.colourless = true
						if drawn := ansi.Strip(row(t, plain)); !strings.HasPrefix(drawn, selectorBar) {
							t.Fatalf("%s, %s at %d: with no colour the cursor's row is %q, want its bar", name, o.name, width, drawn)
						}
						m, _ = pressKeys(m, keyDown)
					}
				}
			}
		}
	})
}

// A session open in a terminal has a green dot at the far right of its row, past its age,
// whose column is the same on every row; without colour it is a letter.
func TestASessionOpenInATerminalHasADotAtItsRight(t *testing.T) {
	sessions := []Session{doing("alpha", agents.Working, 3*time.Minute), doing("bravo", agents.Shell, 3*time.Minute), doing("carol", agents.Shell, 3*time.Minute)}
	sessions[0].Attached, sessions[2].Attached, sessions[2].NotAnswering = true, true, true
	for _, width := range []int{40, 73, 120} {
		for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState} {
			m := listModel(t, order, width, 30, sessions, project.Catalog{})
			open, shut := strings.TrimRight(rowWith(t, m, "alpha"), " "), strings.TrimRight(rowWith(t, m, "bravo"), " ")
			if !strings.HasSuffix(open, "3m ●") || !strings.HasSuffix(shut, "3m") {
				t.Errorf("%d cells, %s: the rows read %q and %q, want the dot past the age of the one open", width, order, open, shut)
			}
			if got, want := ansi.StringWidth(open), ansi.StringWidth(shut)+dotCells; got != want {
				t.Errorf("%d cells, %s: the ages of %q and %q don't line up", width, order, open, shut)
			}
			if silent := rowWith(t, m, "carol"); strings.Contains(silent, "●") {
				t.Errorf("%d cells, %s: one that isn't answering reads %q", width, order, silent)
			}
			for name, row := range map[string]string{"highlighted": inkedRow(t, m, "alpha"), "not": inkedRow(t, moved(t, m, "bravo"), "alpha")} {
				if got := inkedAs(t, row, m.themeState.active.StatePositive); got != "●" {
					t.Errorf("%d cells, %s, %s: %q is green, want the dot", width, order, name, got)
				}
			}
			m.colourless = true
			if row := strings.TrimRight(rowWith(t, m, "alpha"), " "); !strings.HasSuffix(row, "3m A") {
				t.Errorf("%d cells, %s: without colour the row reads %q", width, order, row)
			}
		}
	}
}

func moved(t *testing.T, m Model, to string) Model {
	t.Helper()
	if !m.highlight(lineID{lineSession, to}) {
		t.Fatalf("%s isn't listed", to)
	}
	return m
}
