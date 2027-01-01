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
	goneFloor = 2.8
)

var trueColours = regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)(?:;48;2;(\d+);(\d+);(\d+))`)

// drawnText is a run of text drawn in one style.
type drawnText struct {
	text     string
	contrast float64
	bold     bool
}

func (d drawnText) floor() float64 {
	if d.bold || ansi.StringWidth(d.text) == 1 {
		return markFloor
	}
	return readFloor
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
// not. A session gone is told in the colour of what is lost whatever it stands on, as its
// mark and the band over the list are, so there it is held to less.
func TestAllTheListSaysCanBeReadInEveryTheme(t *testing.T) {
	stopped := func(name string, mark agents.Mark) Session {
		s := doing(name, mark, time.Hour)
		s.Asleep = true
		return s
	}
	sessions := append(orderedSessions(), Session{Name: "mute", NotAnswering: true}, Session{Name: "gone", Doing: agents.Doing{Mark: agents.Shell, Since: testNow.Add(-time.Hour)}},
		unheard("prog", "npm", time.Hour), stopped("halted", agents.Asking), stopped("rested", agents.Waiting), Session{Name: "early", Asleep: true})
	for i := range sessions {
		sessions[i].Attached = !sessions[i].Asleep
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
					m.themeState.active, m.goneFlagged = th, markedSet("gone")
					m.multiSelectMode, m.selectedSessions = true, markedSet("ledger")
					every := m
					every.selectedSessions = map[string]struct{}{}
					for _, s := range sessions {
						every.selectedSessions[s.Name] = struct{}{}
					}
					found, _ := pressKeys(finding(m, "e"), keyEnter)
					everyFound, _ := pressKeys(finding(every, "e"), keyEnter)
					for _, m := range []Model{m, finding(m, "e"), found, every, everyFound} {
						for i := range m.sessionList.VisibleItems() {
							m.sessionList.Select(i)
							for _, d := range drawnTexts(t, listView(m)) {
								seen[d.text] = true
								gone := d.text == goneBadge || d.text == flashWarningGlyph
								if floor := d.floor(); d.contrast < floor && !gone {
									t.Fatalf("%s, %s, %d by %d: %q stands out by %.2f, want %.1f", slug, o.name, width, height, d.text, d.contrast, floor)
								}
								if gone && d.contrast < goneFloor {
									t.Fatalf("%s: %q stands out by %.2f, want %.1f", slug, d.text, d.contrast, goneFloor)
								}
							}
						}
					}
				}
			}
		}
	}
	for _, want := range []string{"asking", "working", "asleep", "not answering", "session gone", "npm", "⏾", "●", "■", "□"} {
		if !seen[want] {
			t.Errorf("no row drawn said %q", want)
		}
	}
}

// A state's word on the highlighted row keeps the colour it has on any other.
func TestAStatesWordKeepsItsColourUnderTheCursor(t *testing.T) {
	for _, tt := range []struct {
		mark agents.Mark
		word string
		ink  func(theme.Theme) theme.Token
	}{{agents.Asking, "asking", accentAttention}, {agents.Waiting, "waiting", statePositive}, {agents.Working, "working", accentMode}} {
		m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("alpha", tt.mark, time.Hour), doing("bravo", tt.mark, time.Hour)}, project.Catalog{})
		for _, name := range []string{"alpha", "bravo"} {
			if got := inkedAs(t, inkedRow(t, m, name), tt.ink(m.themeState.active)); !strings.Contains(got, tt.word) {
				t.Errorf("%s: on %s's row %q is in its colour, want its word", tt.word, name, got)
			}
		}
	}
}

func TestASessionGoneIsInTheColourOfWhatIsLost(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("alpha", agents.Asking, time.Hour), doing("bravo", agents.Asking, time.Hour)}, project.Catalog{})
	m.goneFlagged = markedSet("alpha", "bravo")
	for _, name := range []string{"alpha", "bravo"} {
		if got := inkedAs(t, inkedRow(t, m, name), m.themeState.active.StateDestructive); !strings.HasPrefix(got, flashWarningGlyph) || !strings.HasSuffix(got, goneBadge) {
			t.Errorf("on %s's row %q is, want its mark and its badge", name, got)
		}
	}
}

// What the cards list can be read in every theme Portal comes with. What isn't theirs to
// clear is what nothing says anything by, a placeholder and + add.
func TestAllTheCardsListCanBeReadInEveryTheme(t *testing.T) {
	cards := map[string]Model{
		"new session": newCardStage().open(t),
		"typed in":    typeInCard(t, newCardStage().open(t), "o"),
		"groups":      groupsStage().openGroups(t, "invoices"),
	}
	want := map[string]string{"new session": "~/code/loom", "typed in": "~/code/loom", "groups": "hidden"}
	for name, m := range cards {

		for _, slug := range theme.BuiltinSlugs() {
			m.themeState.active = themetest.Builtin(t, slug)
			seen := false
			for range 6 {
				for _, d := range drawnTexts(t, m.View().Content) {
					seen = seen || d.text == want[name]
					framed := strings.Trim(d.text, "╭╮╰╯─│├┤ ") == ""
					if floor := d.floor(); d.contrast < floor && !framed && d.text != newSessionPlaceholder {
						t.Errorf("%s, %s: %q stands out by %.2f, want %.1f", slug, name, d.text, d.contrast, floor)
					}
				}
				m, _ = pressKeys(m, keyDown)
			}
			if !seen {
				t.Errorf("%s, %s: nothing drawn said %q", slug, name, want[name])
			}
		}
	}
}

func TestTheHighlightedNameIsInItsOwnColour(t *testing.T) {
	m := listModel(t, prefs.ModeAll, 120, 30, []Session{doing("alpha", agents.Shell, time.Hour), doing("bravo", agents.Shell, time.Hour)}, project.Catalog{})
	if got := inkedAs(t, inkedRow(t, m, "alpha"), m.themeState.active.TextOnSelection); got != "alpha" {
		t.Errorf("on the highlighted row %q is in text.on-selection, want its name", got)
	}
	if got := inkedAs(t, inkedRow(t, m, "bravo"), m.themeState.active.TextOnSelection); got != "" {
		t.Errorf("on another %q is", got)
	}
}
