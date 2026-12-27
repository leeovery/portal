package tui

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// readFloor is what text must stand out by to be read, and markFloor a glyph alone or
// anything bold (WCAG AA).
const (
	readFloor = 4.5
	markFloor = 3.0
)

var trueColours = regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)(?:;48;2;(\d+);(\d+);(\d+))`)

// drawnText is a run of text drawn in one style.
type drawnText struct {
	text     string
	contrast float64
	bold     bool
}

func drawnTexts(t *testing.T, drawn string) []drawnText {
	t.Helper()
	luminance := func(rgb []string) float64 {
		sum := 0.0
		for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
			n, err := strconv.Atoi(rgb[i])
			if err != nil {
				t.Fatal(err)
			}
			c := float64(n) / 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			sum += weight * c
		}
		return sum
	}
	var texts []drawnText
	for run := range strings.SplitSeq(drawn, "\x1b[") {
		style, text, _ := strings.Cut(run, "m")
		rgb := trueColours.FindStringSubmatch(style)
		if text = strings.TrimSpace(text); text == "" || rgb == nil {
			continue
		}
		fg, bg := luminance(rgb[1:4]), luminance(rgb[4:7])
		texts = append(texts, drawnText{text, (max(fg, bg) + 0.05) / (min(fg, bg) + 0.05), strings.HasPrefix(style, "1;")})
	}
	return texts
}

// Everything the list says can be read in every theme Portal comes with, highlighted or
// not. What is bold is held to the lower floor, but for a state's word, which is small and
// says what a row is for.
func TestAllTheListSaysCanBeReadInEveryTheme(t *testing.T) {
	stopped := func(name string, mark agents.Mark) Session {
		s := doing(name, mark, time.Hour)
		s.Asleep, s.Slept = true, SleptAtStop
		return s
	}
	sessions := append(orderedSessions(), Session{Name: "mute", NotAnswering: true}, Session{Name: "gone", Doing: agents.Doing{Mark: agents.Idle, Since: testNow.Add(-time.Hour)}},
		unheard("prog", "npm", time.Hour), stopped("halted", agents.Asking), stopped("rested", agents.Idle), Session{Name: "early", Asleep: true, Slept: SleptBefore})
	for i := range sessions {
		sessions[i].Attached = !sessions[i].Asleep
	}
	words := map[string]bool{"npm": true, "session gone": true}
	for state := range stateCount {
		words[state.look().word], words[state.was()] = true, true
	}
	slugs := theme.BuiltinSlugs()
	if len(slugs) < 2 {
		t.Fatalf("setup: only %q come with Portal", slugs)
	}
	seen := map[string]bool{}
	for _, slug := range slugs {
		th := themetest.Builtin(t, slug)
		for _, o := range orderNames {
			for _, width := range []int{50, 80, 120} {
				for _, height := range []int{12, 60} {
					m := listModel(t, o.order, width, height, sessions, orderedCatalog("Lumen"))
					m.themeState.active, m.goneFlagged, m.selectedSessions = th, markedSet("gone"), markedSet("ledger")
					found, _ := pressKeys(finding(m, "e"), keyEnter)
					for _, m := range []Model{m, finding(m, "e"), found} {
						for i := range m.sessionList.VisibleItems() {
							m.sessionList.Select(i)
							shown := listView(m)
							if m.namesColumns() {
								shown += "\n" + m.columnNamesRow()
							}
							for _, d := range drawnTexts(t, shown) {
								floor := readFloor
								if ansi.StringWidth(d.text) == 1 || d.bold && !words[d.text] {
									floor = markFloor
								}
								if seen[d.text] = true; d.contrast < floor {
									t.Fatalf("%s, %s, %d by %d: %q stands out by %.2f, want %.1f", slug, o.name, width, height, d.text, d.contrast, floor)
								}
							}
						}
					}
				}
			}
		}
	}
	for _, want := range []string{"asking", "working", "asleep", "not answering", "session gone", "was asking", "npm", "z", "●", "state"} {
		if !seen[want] {
			t.Errorf("no row drawn said %q", want)
		}
	}
}

func TestTheHighlightedNameIsInItsOwnColour(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("alpha", agents.Idle, time.Hour), doing("bravo", agents.Idle, time.Hour)}, project.Catalog{})
	if got := inkedAs(t, inkedRow(t, m, "alpha"), m.themeState.active.TextOnSelection); got != "alpha" {
		t.Errorf("on the highlighted row %q is in text.on-selection, want its name", got)
	}
	if got := inkedAs(t, inkedRow(t, m, "bravo"), m.themeState.active.TextOnSelection); got != "" {
		t.Errorf("on another %q is", got)
	}
}
