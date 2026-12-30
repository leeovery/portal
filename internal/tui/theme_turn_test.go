package tui

import (
	"fmt"
	"image/color"
	"reflect"
	"slices"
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

	// knowsTurns is a terminal's answer as the picker opens, a report like any other.
	knowsTurns = saysDark
)

// inPair is m in a pair of themes, on a terminal that opened dark and tells of its turns.
func inPair(t *testing.T, m Model) Model {
	t.Helper()
	m.themeState.nomination = testBuiltinPair(t)
	m.syncResolvedMode()
	return told(t, m, nowDark, knowsTurns)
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

// A terminal answers in order, so an answer is the first question's until a turn is told
// of, which it is only after the answer to whether it tells of any.
func TestOnlyAnAnswerAfterTheFirstTurnsThePicker(t *testing.T) {
	late := appearanceTimeoutMsg{}
	canvas := func(th theme.Theme) tea.Msg { return tea.BackgroundColorMsg{Color: th.Canvas.Color()} }
	for name, tt := range map[string]struct {
		told []tea.Msg
		want theme.Member
	}{
		"a report alone turns nothing":                    {[]tea.Msg{nowDark, knowsTurns, saysLight}, theme.MemberDark},
		"nor does one the background hasn't changed with": {[]tea.Msg{nowDark, knowsTurns, saysLight, nowDark}, theme.MemberDark},
		"one it has changed with turns it":                {[]tea.Msg{nowDark, knowsTurns, saysLight, nowLight}, theme.MemberLight},
		"and back":                                        {[]tea.Msg{nowDark, knowsTurns, saysLight, nowLight, saysDark, nowDark}, theme.MemberDark},
		"whichever the report says":                       {[]tea.Msg{nowDark, knowsTurns, saysDark, nowLight}, theme.MemberLight},
		"the first report has nothing asked":              {[]tea.Msg{nowDark, saysLight, nowLight}, theme.MemberDark},
		"an answer to no question turns nothing":          {[]tea.Msg{nowDark, nowLight}, theme.MemberDark},
		"the first answer, late, turns nothing":           {[]tea.Msg{late, nowLight}, theme.MemberDark},
		"nor does it out of order":                        {[]tea.Msg{late, knowsTurns, nowLight}, theme.MemberDark},
		"which leaves the next to turn it":                {[]tea.Msg{late, knowsTurns, nowDark, saysLight, nowLight}, theme.MemberLight},
		"the first lost, a report's own turns it":         {[]tea.Msg{late, knowsTurns, saysLight, nowLight}, theme.MemberLight},
		"the first late, a report's own does":             {[]tea.Msg{late, nowDark, knowsTurns, saysLight, nowLight}, theme.MemberLight},
		"two reports end on the last answer":              {[]tea.Msg{nowDark, knowsTurns, saysLight, saysDark, nowLight, nowDark}, theme.MemberDark},
		"and the other way":                               {[]tea.Msg{nowLight, knowsTurns, saysDark, saysLight, nowDark, nowLight}, theme.MemberLight},
		"the canvas for an answer says nothing":           {[]tea.Msg{nowLight, knowsTurns, saysDark, nowDark, saysLight, canvas(testDarkTheme(t))}, theme.MemberDark},
		"nor does no colour":                              {[]tea.Msg{nowLight, knowsTurns, saysDark, tea.BackgroundColorMsg{}}, theme.MemberLight},
		"out of order, the first paint is still settled":  {[]tea.Msg{knowsTurns, nowLight, late}, theme.MemberLight},
		"the first lost, a report's own settles it":       {[]tea.Msg{knowsTurns, saysLight, nowLight, late}, theme.MemberLight},
		"with no answer it opens dark":                    {[]tea.Msg{knowsTurns, saysLight, late}, theme.MemberDark},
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
	dark := told(t, detectModel(t, testBuiltinPair(t)), knowsTurns)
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
		"not by the first, an answer itself":           {told(t, detectModel(t, testBuiltinPair(t)), nowDark), again, saysLight, nil},
		"not without colour":                           {told(t, colourless, knowsTurns), again, saysLight, nil},
		"not on the way out":                           {told(t, dark, nowDark, keyCtrlC), again, saysLight, nil},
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
	m = told(t, m, knowsTurns)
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

		m = told(t, m, nowDark, knowsTurns, saysLight, nowLight)
		if m.themeState.active != tried || m.View().Content != before {
			t.Fatalf("the turn took %s off, for %s", tried.Canvas.Value, m.themeState.active.Canvas.Value)
		}

		m = pressPanelKey(t, m, keyEsc)
		requireDrawnIn(t, m, testLightTheme(t), testDarkTheme(t))
	})
	t.Run("is what a single theme made one of a pair then goes by", func(t *testing.T) {
		m := tryingOn(t, theme.RawKeys{Theme: nordSlug})
		m = told(t, m, nowDark, knowsTurns, saysLight, nowLight)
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

	m = told(t, m, nowDark, knowsTurns, saysLight, nowLight)

	if got := m.themeState.active.Canvas.Value; !strings.EqualFold(got, "#e0e0e0") {
		t.Errorf("it turned to a canvas of %s, want the edited #e0e0e0", got)
	}
}

func openedAt(m Model, width, height int) Model {
	m.termWidth, m.termHeight = width, height
	m.applySessions(workingSessions(3))
	return m
}

// Only a terminal that tells of its turns, which it says as the picker opens, is left to
// Bubble Tea's reset: the others may ignore that.
func TestTheBackgroundIsSetBackUnlessTheTerminalTellsOfItsTurns(t *testing.T) {
	const given = ansi.ResetModeLightDark + ansi.ResetBackgroundColor
	setBack := given + ansi.SetBackgroundColor("#0b0c14")
	for name, tt := range map[string]struct {
		told []tea.Msg
		want string
	}{
		"it says nothing of them":         {nil, setBack},
		"it answers of another mode":      {[]tea.Msg{tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}}, setBack},
		"it says it does":                 {[]tea.Msg{knowsTurns}, given},
		"it has told of one":              {[]tea.Msg{knowsTurns, saysLight}, given},
		"it told of one, and answered":    {[]tea.Msg{knowsTurns, saysLight, nowLight}, given},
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

// One write, so that the answers come together and none waits on another.
func TestWhatTheTerminalIsAskedAsThePickerOpens(t *testing.T) {
	for name, tt := range map[string]struct {
		m    Model
		want string
	}{
		"in a pair of themes":  {detectModel(t, testBuiltinPair(t)), "\x1b]11;?\a\x1b[?2031h\x1b[?996n"},
		"in a single theme":    {detectModel(t, theme.ConstantNomination(testNordTheme(t))), "\x1b]11;?\a\x1b[?2031h\x1b[?996n"},
		"without colour, less": {Build(Deps{Lister: fakeLister{}, NoColor: true}), "\x1b]11;?\a"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := written(initCmds(t, tt.m.Init())), []string{tt.want}; !slices.Equal(got, want) {
				t.Errorf("it wrote %q, want %q", got, want)
			}
		})
	}
}

// written is what msgs have the terminal written, or asked as Bubble Tea asks it.
func written(msgs []tea.Msg) []string {
	var out []string
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case tea.RawMsg:
			out = append(out, fmt.Sprint(msg.Msg))
		default:
			if reflect.TypeOf(msg) == reflect.TypeOf(tea.RequestBackgroundColor()) {
				out = append(out, ansi.RequestBackgroundColor)
			}
		}
	}
	return out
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
