package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

var starters = theme.RawKeys{Light: theme.StarterLightSlug, Dark: theme.StarterDarkSlug}

func TestTheThemesStandUnderTheModeEachSuits(t *testing.T) {
	p := themeStage{keys: starters, own: map[string]string{
		"zz-night": ownDark, "aa-night": ownDark, "aa-day": ownLight, "zz-broken": "nonsense", "aa-broken": "nonsense",
	}}.card(t)

	var dark, light []string
	for _, slug := range theme.BuiltinSlugs() {
		if themetest.Builtin(t, slug).Mode() == theme.MemberLight {
			light = append(light, slug)
		} else {
			dark = append(dark, slug)
		}
	}
	dark = slices.Sorted(slices.Values(append(dark, "aa-night", "zz-night")))
	light = slices.Sorted(slices.Values(append(light, "aa-day")))
	want := slices.Concat([]string{darkHeading}, dark, []string{"", lightHeading}, light, []string{"", "aa-broken", "zz-broken"})

	var got []string
	for _, line := range p.themes.lines() {
		if line.theme != nil {
			got = append(got, line.theme.Slug)
		} else {
			got = append(got, line.heading)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the lines are\n%q\nwant\n%q", got, want)
	}
}

func TestAHeadingWithNoThemesIsntDrawn(t *testing.T) {
	night := theme.Row{Slug: "night", Theme: testDarkTheme(t)}
	day := theme.Row{Slug: "day", Theme: testLightTheme(t)}
	for heading, only := range map[string]theme.Row{darkHeading: night, lightHeading: day} {
		lines := themesCard{union: theme.Union{Rows: []theme.Row{only}}}.lines()
		if len(lines) != 2 || lines[0].heading != heading || lines[1].theme.Slug != only.Slug {
			t.Errorf("with %s alone the lines are %+v, want it under %s", only.Slug, lines, heading)
		}
	}
}

func TestTheThemesOpenOnTheOneInForce(t *testing.T) {
	for name, tt := range map[string]struct {
		keys  theme.RawKeys
		reply *tea.BackgroundColorMsg
		want  string
	}{
		"one fixed":                       {theme.RawKeys{Theme: "nord"}, &lightBg, "nord"},
		"the dark one of a pair":          {theme.RawKeys{Light: "own", Dark: "nord"}, &darkBg, "nord"},
		"the light one of a pair":         {theme.RawKeys{Light: "own", Dark: "nord"}, &lightBg, "own"},
		"a silent terminal is dark":       {theme.RawKeys{Light: "own", Dark: "nord"}, nil, "nord"},
		"one that can't be used":          {theme.RawKeys{Theme: "broken"}, nil, theme.StarterDarkSlug},
		"one for light that can't be":     {theme.RawKeys{Light: "broken", Dark: "nord"}, &lightBg, theme.StarterLightSlug},
		"the same theme for both of them": {theme.RawKeys{Light: "nord", Dark: "nord"}, &lightBg, "nord"},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: tt.keys, reply: tt.reply, own: map[string]string{"own": ownLight, "broken": "nonsense"}}.card(t)
			if p.on() != tt.want {
				t.Errorf("the highlight is on %q, want %q", p.on(), tt.want)
			}
			if row, _ := p.themes.highlighted(); p.themeState.active != row.Theme {
				t.Error("the screen isn't in the theme highlighted")
			}
		})
	}
}

// The directory is read as the card opens and at no other time, so an edit shows there
// and what is highlighted never waits on the disk.
func TestTheThemesAreReadAfreshAsTheyOpenAndNotAgain(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Theme: "own"}, own: map[string]string{"own": ownDark}}.open(t)
	themetest.WriteWithCanvas(t, p.source.Dir, "own.theme", "#202020")
	themetest.WriteWithCanvas(t, p.source.Dir, "new.theme", ownLight)

	p.press(press('t'))
	if got := p.themeState.active.Canvas.Value; got != "#202020" {
		t.Errorf("the screen's canvas is %s, want the file's as it is now", got)
	}
	if !p.says("new") {
		t.Errorf("the theme added isn't listed:\n%s", drawn(p.Model))
	}
	p.press(down(), up(), keyEnter, keyEnter, keyEsc)
	if p.source.opens != 1 {
		t.Errorf("the directory was read %d times, want once", p.source.opens)
	}
	p.press(press('t'))
	if p.source.opens != 2 {
		t.Errorf("opened again, the directory has been read %d times, want twice", p.source.opens)
	}
}

func TestMovingShowsEachThemeOnTheWholeScreenAndSetsNone(t *testing.T) {
	p := themeStage{keys: starters, own: map[string]string{"own": ownDark}}.card(t)
	startup := p.themeState.startupCanvasHex
	seen := map[string]bool{}
	for range len(p.themes.lines()) {
		p.press(down())
		row, ok := p.themes.highlighted()
		if !ok {
			t.Fatal("nothing is highlighted")
		}
		seen[row.Slug] = true
		if p.themeState.active != row.Theme {
			t.Errorf("on %s the screen is in another theme", row.Slug)
		}
		if view := p.View(); view.BackgroundColor != row.Theme.Canvas.Color() || !strings.Contains(view.Content, tokenBgSeq(t, row.Theme.Canvas)) {
			t.Errorf("on %s the terminal's background or the page isn't its canvas", row.Slug)
		}
	}
	if want := len(theme.BuiltinSlugs()) + 1; len(seen) != want {
		t.Errorf("stepping reached %d themes, want all %d", len(seen), want)
	}
	if p.persister.saves > 0 || p.themeState.keys != starters {
		t.Errorf("moving set %v", p.file(t))
	}
	if p.themeState.startupCanvasHex != startup {
		t.Error("moving changed the canvas the exit's guard goes by")
	}
}

func TestEscGoesBackToWhatIsSet(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Theme: "nord"}}.card(t)
	p.press(down(), down())
	if p.wears(t, "nord") {
		t.Fatal("setup: moving showed no other theme")
	}
	if cmd := p.press(keyEsc); quits(cmd) || p.modal != modalNone || !p.wears(t, "nord") {
		t.Errorf("%v is open in %s, want the list in nord", p.modal, themeLabel(p.themeState.active))
	}
	if len(p.themes.enumeration.Entries)+len(p.themes.union.Rows) > 0 || p.persister.saves > 0 {
		t.Error("the card left something behind")
	}
}

// A built-in that can't be read is a broken Portal, which still has sessions to open.
func TestABrokenBuiltInLeavesTheScreenAsItIs(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Theme: "nord"}}.open(t)
	p.source.broken = errors.New("broken")
	p.press(press('t'))
	if p.modal != modalThemes || p.on() == "" || !p.wears(t, "nord") {
		t.Fatalf("%v is open on %q", p.modal, p.on())
	}
	p.to(t, "horizon")
	if cmd := p.press(keyEnter); quits(cmd) || p.modal != modalThemes {
		t.Error("a theme set closed the card, or Portal")
	}
	if cmd := p.press(keyEsc); quits(cmd) || p.modal != modalNone {
		t.Error("Esc didn't close the card alone")
	}
}

func TestTheThemesOpenOverWhatTheListIsAt(t *testing.T) {
	t.Run("a pick, which stands after it", func(t *testing.T) {
		p := themeStage{keys: starters}.open(t)
		p.moveSessionCursor("alpha")
		p.press(press('m'), press('t'))
		if p.modal != modalThemes {
			t.Fatal("t opened no themes")
		}
		if p.press(keyEsc); !p.multiSelectMode || len(p.selectedSessions) != 1 {
			t.Errorf("Esc left the pick %v with %d in it", p.multiSelectMode, len(p.selectedSessions))
		}
	})
	t.Run("a filter, which stands after it", func(t *testing.T) {
		p := themeStage{keys: starters}.open(t)
		p.press(keySlash, press('b'), press('r'), keyEnter, press('t'))
		if p.modal != modalThemes {
			t.Fatal("t opened no themes")
		}
		if p.press(keyEsc); p.sessionList.FilterState() != list.FilterApplied || p.sessionList.FilterValue() != "br" {
			t.Errorf("Esc left the filter %v on %q", p.sessionList.FilterState(), p.sessionList.FilterValue())
		}
	})
	t.Run("the preview beside it, which stands after it", func(t *testing.T) {
		m := besideStage(t)
		m.themeState.source = themesIn(t, t.TempDir())
		m, _ = pressKeys(m, press('t'))
		if view := drawn(m); m.modal != modalThemes || !strings.Contains(view, "◉ preview") {
			t.Fatalf("%v is open, the preview gone:\n%s", m.modal, view)
		}
		if m, _ = pressKeys(m, keyEsc); !m.preview.shown {
			t.Error("Esc closed the preview too")
		}
	})
	t.Run("nothing without colour, saying why", func(t *testing.T) {
		p := themeStage{keys: starters, deps: func(d *Deps) { d.NoColor = true }}.open(t)
		if cmd := p.press(press('t')); cmd == nil || p.modal != modalNone || p.flashText != themesNoColourFlash || p.source.opens > 0 {
			t.Errorf("without colour t opened %v, saying %q", p.modal, p.flashText)
		}
	})
}

// The card clears nothing: every cell of the page beside it is what it was.
func TestTheThemesStandOverThePageAsItIs(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 40}, {Width: 73, Height: 36}, {Width: 50, Height: 30}, {Width: 24, Height: 12}} {
		p := themeStage{keys: theme.RawKeys{Theme: "nord"}, w: size.Width, h: size.Height}.open(t)
		before := strings.Split(p.View().Content, "\n")
		p.press(press('t'))
		after := strings.Split(p.View().Content, "\n")
		left, _, top, _ := gutterPadding(size.Width, size.Height, p.contentWidth(), p.contentHeight())
		at := p.placedThemes()
		covered := 0
		for y := range before {
			was, is := ansi.Strip(before[y]), ansi.Strip(after[y])
			for x := range size.Width {
				if at.covers(x-left, y-top) {
					covered++
				} else if ansi.Cut(was, x, x+1) != ansi.Cut(is, x, x+1) {
					t.Fatalf("%dx%d: column %d of row %d changed:\n%s\nwas\n%s", size.Width, size.Height, x, y, is, was)
				}
			}
		}
		if covered == 0 {
			t.Errorf("%dx%d: the card covers nothing", size.Width, size.Height)
		}
	}
}

func TestAThemePortalCantUseSaysWhy(t *testing.T) {
	stage := themeStage{keys: theme.RawKeys{Light: "own", Dark: "broken"}, own: map[string]string{"own": ownLight, "broken": "nonsense"}}
	t.Run("beside the mark of one that's set", func(t *testing.T) {
		if p := stage.card(t); !p.says("broken ⚠ bad colour ● dark") {
			t.Errorf("want its reason and its mark:\n%s", drawn(p.Model))
		}
	})
	t.Run("its glyph and its mark where that's all there's room for", func(t *testing.T) {
		narrow := stage
		narrow.w = 34
		if p := narrow.card(t); !p.says("broken ⚠ ● dark") {
			t.Errorf("want its glyph and its mark:\n%s", drawn(p.Model))
		}
	})
	t.Run("a long name is cut and its reason isn't", func(t *testing.T) {
		long := strings.Repeat("wide-", 20) + "x"
		p := themeStage{keys: starters, own: map[string]string{long: "nonsense"}}.card(t)
		if !p.says("wide-wide-") || !p.says("… ⚠ bad colour") {
			t.Errorf("want the name cut:\n%s", drawn(p.Model))
		}
	})
	t.Run("a directory that can't be read", func(t *testing.T) {
		p := stage.open(t)
		_ = themetest.DenyDir(t, p.source.Dir)
		p.press(press('t'))
		if !p.says("⚠ " + themesDirUnread) {
			t.Errorf("want it said:\n%s", drawn(p.Model))
		}
	})
}

// The highlight rests on one Portal can't use, or more of them than fit could never all be
// read, but nothing is done with it there.
func TestAThemePortalCantUseIsHighlightedAndNoMore(t *testing.T) {
	own := map[string]string{}
	for i := range 40 {
		own["zz-"+nameN(i)] = "nonsense"
	}
	keys := theme.RawKeys{Light: theme.StarterLightSlug, Dark: "zz-" + nameN(39)}
	p := themeStage{keys: keys, own: own, w: 73, h: 20}.card(t)
	for i := range 40 {
		p.to(t, "zz-"+nameN(i))
		if !p.says(p.on() + " ⚠ bad colour") {
			t.Fatalf("%s is highlighted out of view:\n%s", p.on(), drawn(p.Model))
		}
	}
	if p.bottom() != "↑↓ move esc done" || !p.wears(t, theme.StarterDarkSlug) {
		t.Errorf("the bottom line is %q in %s, want nothing of Return, in the one in force", p.bottom(), themeLabel(p.themeState.active))
	}
	before := p.View().Content
	if p.press(keyEnter); p.persister.saves > 0 || p.View().Content != before {
		t.Errorf("Return saved %+v:\n%s", p.file(t), drawn(p.Model))
	}
	p.turned(t)
	if !p.wears(t, theme.StarterLightSlug) || p.modal != modalThemes {
		t.Error("nothing being tried on, the screen didn't turn with the terminal")
	}
}

// A file by a built-in's name is a row of its own, which is neither set nor gone to for it.
func TestAFileByABuiltInsNameIsNotTheOneSet(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Light: theme.StarterLightSlug, Dark: "nord"}, own: map[string]string{"nord": ownDark}}.card(t)
	marks := 0
	for _, row := range p.rows() {
		if strings.Contains(row, pickedMark+" dark") {
			marks++
		}
	}
	if marks != 1 || !p.says("nord "+pickedMark+" dark") || !p.says("nord.theme ⚠ reserved name") {
		t.Errorf("%d rows are marked dark:\n%s", marks, drawn(p.Model))
	}
	if row, _ := p.themes.highlighted(); !row.Selectable() {
		t.Error("it opens on the file")
	}
	for range len(p.themes.lines()) {
		p.press(down())
		if row, _ := p.themes.highlighted(); !row.Selectable() {
			return
		}
	}
	t.Error("no step goes to the file")
}

func TestAFilesNameIsDrawnWithoutWhatIsntText(t *testing.T) {
	const name = "bad\nname\x1b[31m.theme"
	p := themeStage{keys: starters, own: map[string]string{strings.TrimSuffix(name, theme.FileExtension): ownDark}}.card(t)
	if !p.says("badname.theme ⚠ bad name") {
		t.Errorf("want its name on the one row:\n%s", drawn(p.Model))
	}
	view := p.View().Content
	if strings.Contains(view, "bad\n") || strings.Contains(view, "name\x1b[31m.theme") || strings.Count(view, "\n") != 39 {
		t.Error("what is in its name reaches the terminal")
	}
}

func TestTheThemesScrollWithTheirHeadings(t *testing.T) {
	own := map[string]string{}
	for i := range 40 {
		own["aa-"+nameN(i)] = ownDark
	}
	p := themeStage{keys: theme.RawKeys{Theme: "nord"}, own: own, w: 73, h: 20}.card(t)
	for range len(own) + len(theme.BuiltinSlugs()) {
		p.press(down())
		if !p.says(p.on()) {
			t.Fatalf("%s is highlighted out of view:\n%s", p.on(), drawn(p.Model))
		}
	}
	lines := p.themes.lines()
	first := lines[slices.IndexFunc(lines, func(l themeLine) bool { return l.key() != "" })].theme.Slug
	p.to(t, first)
	if !p.says(darkHeading) {
		t.Errorf("at the first theme its heading is out of view:\n%s", drawn(p.Model))
	}
}

func TestATapOnATheme(t *testing.T) {
	tapped := func(t *testing.T, x int) *themePicker {
		t.Helper()
		p := themeStage{keys: theme.RawKeys{Theme: "nord"}}.card(t)
		p.Model, _ = tapAtColumn(t, p.Model, x, screenRowOf(t, p.Model, "horizon"))
		return p
	}
	t.Run("highlights it, and sets nothing", func(t *testing.T) {
		if p := tapped(t, 60); p.on() != "horizon" || !p.wears(t, "horizon") || p.persister.saves > 0 || p.modal != modalThemes {
			t.Errorf("the highlight is on %q, %v saved", p.on(), p.file(t))
		}
	})
	t.Run("beside the card does nothing", func(t *testing.T) {
		if p := tapped(t, 5); p.on() != "nord" || p.modal != modalThemes {
			t.Errorf("the highlight is on %q in %v", p.on(), p.modal)
		}
	})
}

func TestSwipingTheThemesMovesTheHighlightWithTheFinger(t *testing.T) {
	stage := themeStage{keys: starters}
	byKey, bySwipe := stage.card(t), stage.card(t)
	clock := stageWheelClock(&bySwipe.Model)
	byKey.press(down())
	if bySwipe.Model = swipe(t, bySwipe.Model, clock, 1); bySwipe.on() != byKey.on() || bySwipe.themeState.active != byKey.themeState.active {
		t.Errorf("a swipe goes to %q, want %q, where ↓ does, and shown", bySwipe.on(), byKey.on())
	}
}

func TestTheKeysTheThemesDontTake(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Theme: "nord"}}.card(t)
	before := p.View().Content
	p.press(press('?'), press('q'), press('s'), press('n'), press('k'), press('t'), press('d'), press('l'), press('y'), keySlash)
	if p.View().Content != before {
		t.Errorf("a key it doesn't take changed something:\n%s", drawn(p.Model))
	}
}

// The canvas the terminal's own background is judged against as Portal goes is the one
// it started in, whatever has been set since.
func TestTheBackgroundIsSetBackByTheCanvasPortalStartedIn(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Theme: "own"}, own: map[string]string{"own": ownDark}}.card(t)
	p.to(t, "nord")
	p.press(keyEnter)
	assertSkipped(t, withCapturedOriginal(p.Model, ownDark))
	assertSetBack(t, withCapturedOriginal(p.Model, themetest.Builtin(t, "nord").Canvas.Value))
}
