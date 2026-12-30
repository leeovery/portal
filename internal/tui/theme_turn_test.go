package tui

import (
	"image/color"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

var (
	saysDark  = uv.DarkColorSchemeEvent{}
	saysLight = uv.LightColorSchemeEvent{}

	// nowDark and nowLight answer a question with a background of the terminal's own.
	nowDark  = tea.BackgroundColorMsg{Color: color.RGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff}}
	nowLight = tea.BackgroundColorMsg{Color: color.RGBA{R: 0xfa, G: 0xfb, B: 0xfc, A: 0xff}}

	knowsTurns = tea.ModeReportMsg{Mode: ansi.ModeLightDark, Value: ansi.ModeSet}
)

// inPair is m in a pair of themes, on a terminal that opened dark.
func inPair(t *testing.T, m Model) Model {
	t.Helper()
	m.themeState.nomination = testBuiltinPair(t)
	m.syncResolvedMode()
	return told(t, m, nowDark)
}

func told(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		m = asModel(t, dropCmd(m.Update(msg)))
	}
	return m
}

func TestTheScreenUpTurnsWithTheTerminal(t *testing.T) {
	taken := workingSessions(3)
	loading := New(fakeLister{}, WithBootstrapping(idleBootstrap))
	loading.termWidth, loading.termHeight = 100, 30
	whole, _ := wholeList(t, workingSessions(3)...)
	whole.keys(keySpace)
	card, prompt := listWithCards(t), listWithCards(t)
	card.keys(press('n'))
	prompt.keys(press('k'))

	for name, up := range map[string]struct {
		screen Model
		shows  string
	}{
		"the list":                     {listWithCards(t).Model, "by state"},
		"a card":                       {card.Model, "Start a new session"},
		"a prompt":                     {prompt.Model, "Kill"},
		"the preview, the whole of it": {whole.Model, "◉ preview"},
		"the loading page":             {loading, "zmx"},
		"a signpost":                   {takenModel(t, Signpost{Session: taken[1].Name, By: "SSH from 192.168.1.20"}, taken), "SSH from"},
	} {
		t.Run(name, func(t *testing.T) {
			m := inPair(t, up.screen)
			opened, stands := m.View(), m.look()
			if said := ansi.Strip(opened.Content); !strings.Contains(said, up.shows) {
				t.Fatalf("setup: the screen lacks %q\n%s", up.shows, said)
			}

			light := told(t, m, saysLight, nowLight)
			requireDrawnIn(t, light, testLightTheme(t), testDarkTheme(t))
			if got, want := ansi.Strip(light.View().Content), ansi.Strip(opened.Content); got != want {
				t.Errorf("turning changed what is said, from\n%s\nto\n%s", want, got)
			}
			if !reflect.DeepEqual(light.look(), stands) || len(light.pictures) != len(m.pictures) || light.resting != m.resting || light.unheard != m.unheard || light.begun != m.begun {
				t.Error("turning moved the list, left a picture, rested the keys or counted as the user's act")
			}

			dark := told(t, light, saysDark, nowDark)
			if got := dark.View(); got.Content != opened.Content || got.BackgroundColor != opened.BackgroundColor {
				t.Error("turned back, the screen isn't the one it opened on")
			}
		})
	}
}

// requireDrawnIn is that the screen, and the terminal's own background, are in's and
// nothing on it is out's.
func requireDrawnIn(t *testing.T, m Model, in, out theme.Theme) {
	t.Helper()
	view := m.View()
	if !strings.Contains(view.Content, canvasSeq(t, in)) || strings.Contains(view.Content, canvasSeq(t, out)) {
		t.Errorf("the screen isn't drawn on %s alone", in.Canvas.Value)
	}
	if view.BackgroundColor != in.Canvas.Color() {
		t.Errorf("the terminal's background is %v, want %s", view.BackgroundColor, in.Canvas.Value)
	}
}

// A terminal answers in order, so the first answer is the first question's.
func TestOnlyAnAnswerAfterTheFirstTurnsThePicker(t *testing.T) {
	late := appearanceTimeoutMsg{}
	canvas := func(th theme.Theme) tea.Msg { return tea.BackgroundColorMsg{Color: th.Canvas.Color()} }
	for name, tt := range map[string]struct {
		told []tea.Msg
		want theme.Member
	}{
		"a report alone turns nothing":                    {[]tea.Msg{nowDark, saysLight}, theme.MemberDark},
		"nor does one the background hasn't changed with": {[]tea.Msg{nowDark, saysLight, nowDark}, theme.MemberDark},
		"one it has changed with turns it":                {[]tea.Msg{nowDark, saysLight, nowLight}, theme.MemberLight},
		"and back":                                        {[]tea.Msg{nowDark, saysLight, nowLight, saysDark, nowDark}, theme.MemberDark},
		"whichever the report says":                       {[]tea.Msg{nowDark, saysDark, nowLight}, theme.MemberLight},
		"an answer to no question turns nothing":          {[]tea.Msg{nowDark, nowLight}, theme.MemberDark},
		"the first answer, late, turns nothing":           {[]tea.Msg{late, nowLight}, theme.MemberDark},
		"nor does it after a report":                      {[]tea.Msg{late, saysLight, nowLight}, theme.MemberDark},
		"the report's own, behind it, does":               {[]tea.Msg{late, saysLight, nowDark, nowLight}, theme.MemberLight},
		"two reports end on the last answer":              {[]tea.Msg{nowDark, saysLight, saysDark, nowLight, nowDark}, theme.MemberDark},
		"and the other way":                               {[]tea.Msg{nowLight, saysDark, saysLight, nowDark, nowLight}, theme.MemberLight},
		"the canvas for an answer says nothing":           {[]tea.Msg{nowLight, saysDark, nowDark, saysLight, canvas(testDarkTheme(t))}, theme.MemberDark},
		"nor does no colour":                              {[]tea.Msg{nowLight, saysDark, tea.BackgroundColorMsg{}}, theme.MemberLight},
		"before the first paint, an answer settles it":    {[]tea.Msg{saysLight, nowLight}, theme.MemberLight},
		"and the report's own then turns it":              {[]tea.Msg{saysLight, nowDark, nowLight}, theme.MemberLight},
		"with no answer it opens dark":                    {[]tea.Msg{saysLight, late}, theme.MemberDark},
	} {
		t.Run(name, func(t *testing.T) {
			assertPaintedCanvas(t, told(t, detectModel(t, testBuiltinPair(t)), tt.told...), tt.want)
		})
	}
}

// A theme tried on can be of the other mode, so its canvas would turn the picker were it
// taken for the terminal's own.
func TestTheCanvasTriedOnIsNoAnswer(t *testing.T) {
	m := inPair(t, detectModel(t, testBuiltinPair(t)))
	m.ApplyTheme(testLightTheme(t))
	m = told(t, m, saysLight, tea.BackgroundColorMsg{Color: testLightTheme(t).Canvas.Color()})
	if got := m.themeState.inForceMode(); got != theme.MemberDark {
		t.Errorf("the mode in force is %v, want dark still", got)
	}
}

func TestAReportHasTheTerminalAsked(t *testing.T) {
	past := func(th theme.Theme) []tea.Msg { return []tea.Msg{tea.RawMsg{Msg: pastCanvas(th.Canvas.Value)}} }
	const again = time.Duration(-1)
	dark := detectModel(t, testBuiltinPair(t))
	colourless := Build(Deps{Lister: fakeLister{}, NoColor: true})
	for name, tt := range map[string]struct {
		m     Model
		after time.Duration // since the last report asked, which said light, again for none
		says  tea.Msg
		want  []tea.Msg
	}{
		"past the canvas":                              {told(t, dark, nowDark), again, saysLight, past(testDarkTheme(t))},
		"past the canvas in force":                     {told(t, dark, nowLight), again, saysLight, past(testLightTheme(t))},
		"whatever it says":                             {told(t, dark, nowDark), again, saysDark, past(testDarkTheme(t))},
		"with no canvas yet, for its background alone": {dark, again, saysLight, []tea.Msg{tea.RequestBackgroundColor()}},
		"not without colour":                           {colourless, again, saysLight, nil},
		"not by what may be the question's own doing":  {told(t, dark, nowDark), ownReports - 1, saysLight, nil},
		"by the same said once that can't be":          {told(t, dark, nowDark), ownReports, saysLight, past(testDarkTheme(t))},
		"by the other said, however soon":              {told(t, dark, nowDark), 0, saysDark, past(testDarkTheme(t))},
	} {
		t.Run(name, func(t *testing.T) {
			now := testNow
			tt.m.now = func() time.Time { return now }
			if tt.after != again {
				tt.m = told(t, tt.m, saysLight)
				now = now.Add(tt.after)
			}
			_, cmd := tt.m.Update(tt.says)
			if got := initCmds(t, cmd); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("it asked %q, want %q", got, tt.want)
			}
		})
	}
}

// The question has the terminal put a canvas back, which the picker may have changed
// since it asked.
func TestAQuestionWrittenLatePutsBackTheCanvasThereIs(t *testing.T) {
	m := inPair(t, detectModel(t, testBuiltinPair(t)))
	asked := m.themeState.active.Canvas.Value

	if _, cmd := m.Update(tea.RawMsg{Msg: pastCanvas(asked)}); cmd != nil {
		t.Error("the canvas unchanged, it asked again")
	}
	m.ApplyTheme(testNordTheme(t))
	_, cmd := m.Update(tea.RawMsg{Msg: pastCanvas(asked)})
	if got, want := initCmds(t, cmd), []tea.Msg{tea.RawMsg{Msg: pastCanvas(nordCanvas)}}; !reflect.DeepEqual(got, want) {
		t.Errorf("it wrote %q, want %q", got, want)
	}
}

func TestASingleThemeStaysAsTheTerminalTurns(t *testing.T) {
	m := detectModel(t, theme.ConstantNomination(testNordTheme(t)))
	before := m.View()
	for _, is := range []tea.Msg{nowDark, nowLight, nowDark, nowLight} {
		m = told(t, m, saysLight, is)
		if got := m.View(); got.Content != before.Content || got.BackgroundColor != before.BackgroundColor {
			t.Fatalf("a background of %v changed the screen", is)
		}
	}
}

func TestATurnUnderTheThemePanel(t *testing.T) {
	tryingOn := func(t *testing.T, keys theme.RawKeys) Model {
		t.Helper()
		m, _ := newDirBackedPanelModel(t, t.TempDir(), keys, theme.MemberDark)
		m.themeState.persister = &fakeThemePersister{}
		m = pressThemeKey(t, openedAt(m, 120, 40))
		for range len(m.themePanel.union.Rows) {
			if tried := m.themeState.active; tried != testLightTheme(t) && tried != testDarkTheme(t) && tried != testNordTheme(t) {
				return m
			}
			m = pressPanelKey(t, m, keyUp)
		}
		t.Fatal("setup: no other theme to try on")
		return m
	}

	t.Run("leaves what is tried on, and closing goes to the mode now in force", func(t *testing.T) {
		m := tryingOn(t, theme.RawKeys{})
		tried, before := m.themeState.active, m.View().Content

		m = told(t, m, nowDark, saysLight, nowLight)
		if m.themeState.active != tried || m.View().Content != before {
			t.Fatalf("the turn took %s off, for %s", tried.Canvas.Value, m.themeState.active.Canvas.Value)
		}

		m = pressPanelKey(t, m, keyEsc)
		requireDrawnIn(t, m, testLightTheme(t), testDarkTheme(t))
	})
	t.Run("is what a single theme made one of a pair then goes by", func(t *testing.T) {
		m := tryingOn(t, theme.RawKeys{Theme: nordSlug})
		m = told(t, m, nowDark, saysLight, nowLight)
		m = pressPanelKey(t, pressPanelKey(t, m, press('d')), keyEsc)
		requireDrawnIn(t, m, testLightTheme(t), testDarkTheme(t))
	})
}

// A theme file edited as Portal runs is read again as the panel opens, and what the
// terminal turns to afterwards is of that reading.
func TestATurnPaintsThePairAsLastRead(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunrise.theme", themetest.MonochromeLines("#f0f0f0"))
	m, _ := newDirBackedPanelModel(t, dir, theme.RawKeys{Light: "sunrise"}, theme.MemberDark)
	themetest.Write(t, dir, "sunrise.theme", themetest.MonochromeLines("#e0e0e0"))
	m = pressPanelKey(t, pressThemeKey(t, openedAt(m, 120, 40)), keyEsc)

	m = told(t, m, nowDark, saysLight, nowLight)

	if got := m.themeState.active.Canvas.Value; !strings.EqualFold(got, "#e0e0e0") {
		t.Errorf("it turned to a canvas of %s, want the edited #e0e0e0", got)
	}
}

func openedAt(m Model, width, height int) Model {
	m.termWidth, m.termHeight = width, height
	m.applySessions(workingSessions(3))
	return m
}

// Only a terminal that says it knows the mode, or has told of a turn, is left to Bubble
// Tea's reset: the others may ignore that.
func TestTheBackgroundIsSetBackUnlessTheTerminalTellsOfItsTurns(t *testing.T) {
	report := func(value ansi.ModeSetting) tea.Msg {
		return tea.ModeReportMsg{Mode: ansi.ModeLightDark, Value: value}
	}
	const given = ansi.ResetModeLightDark + ansi.ResetBackgroundColor
	setBack := given + ansi.SetBackgroundColor("#0b0c14")
	for name, tt := range map[string]struct {
		told []tea.Msg
		want string
	}{
		"it says nothing of the mode":     {nil, setBack},
		"it doesn't know the mode":        {[]tea.Msg{report(ansi.ModeNotRecognized)}, setBack},
		"it can't set the mode":           {[]tea.Msg{report(ansi.ModePermanentlyReset)}, setBack},
		"it knows another":                {[]tea.Msg{tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}}, setBack},
		"it knows the mode":               {[]tea.Msg{knowsTurns}, given},
		"it has told of a turn, no more":  {[]tea.Msg{saysLight}, given},
		"it told of a turn, and answered": {[]tea.Msg{saysLight, nowLight}, given},
		"a turn, and then no such mode":   {[]tea.Msg{saysLight, report(ansi.ModeNotRecognized)}, given},
		"it says so as the picker leaves": {[]tea.Msg{keyCtrlC, knowsTurns}, given},
	} {
		t.Run(name, func(t *testing.T) {
			m := asModel(t, dropCmd(detectModel(t, theme.AdaptivePair(testLightTheme(t), testNordTheme(t))).Update(darkBg)))
			for _, msg := range tt.told {
				m = asModel(t, dropCmd(m.Update(msg)))
			}
			var out strings.Builder
			RestoreTerminal(&out, m)
			if got := out.String(); got != tt.want {
				t.Errorf("wrote %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTheModeIsAskedOfOnlyWhereATerminalAnswersOfModes(t *testing.T) {
	answersModes := tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset}
	leaving := asModel(t, dropCmd(detectModel(t, testBuiltinPair(t)).Update(keyCtrlC)))
	for name, tt := range map[string]struct {
		m    Model
		told tea.Msg
		want []tea.Msg
	}{
		"once it has answered of another": {detectModel(t, testBuiltinPair(t)), answersModes, []tea.Msg{tea.RawMsg{Msg: ansi.RequestModeLightDark}}},
		"not at its answer of this one":   {detectModel(t, testBuiltinPair(t)), knowsTurns, nil},
		"not without colour":              {Build(Deps{Lister: fakeLister{}, NoColor: true}), answersModes, nil},
		"not on the way out":              {leaving, answersModes, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, cmd := tt.m.Update(tt.told)
			if got := initCmds(t, cmd); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("it asked %q, want %q", got, tt.want)
			}
		})
	}
}

// A turn while the picker rests its keys, or shows pictures, is no reason to begin again.
func TestATurnEndsNoRest(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	p.Model = inPair(t, p.Model)
	p.restKeys()
	until := p.resting
	*p.now = p.now.Add(100 * time.Millisecond)

	p.Model = told(t, p.Model, saysLight, nowLight)

	if p.resting != until {
		t.Errorf("the keys rest until %v, want %v still", p.resting, until)
	}
}
