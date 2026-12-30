package tui

import (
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
	turnedDark  = uv.DarkColorSchemeEvent{}
	turnedLight = uv.LightColorSchemeEvent{}

	knowsTurns = tea.ModeReportMsg{Mode: ansi.ModeLightDark, Value: ansi.ModeSet}
)

// inPair is m in a pair of themes, on a terminal that opened dark.
func inPair(t *testing.T, m Model) Model {
	t.Helper()
	m.themeState.nomination = testBuiltinPair(t)
	m.syncResolvedMode()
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

			light := asModel(t, dropCmd(m.Update(turnedLight)))
			requireDrawnIn(t, light, testLightTheme(t), testDarkTheme(t))
			if got, want := ansi.Strip(light.View().Content), ansi.Strip(opened.Content); got != want {
				t.Errorf("turning changed what is said, from\n%s\nto\n%s", want, got)
			}
			if !reflect.DeepEqual(light.look(), stands) || len(light.pictures) != len(m.pictures) || light.resting != m.resting || light.unheard != m.unheard || light.begun != m.begun {
				t.Error("turning moved the list, left a picture, rested the keys or counted as the user's act")
			}

			dark := asModel(t, dropCmd(light.Update(turnedDark)))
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

func TestAReportIsNewsAndAnAnswerMayBeLate(t *testing.T) {
	for name, tt := range map[string]struct {
		told []tea.Msg
		want theme.Member
	}{
		"a report answers the question still open":    {[]tea.Msg{turnedLight}, theme.MemberLight},
		"an answer after that report changes nothing": {[]tea.Msg{turnedLight, darkBg}, theme.MemberLight},
		"nor does the wait running out":               {[]tea.Msg{turnedLight, appearanceTimeoutMsg{}}, theme.MemberLight},
		"an answer after the wait changes nothing":    {[]tea.Msg{appearanceTimeoutMsg{}, lightBg}, theme.MemberDark},
		"a report after the wait turns it":            {[]tea.Msg{appearanceTimeoutMsg{}, turnedLight}, theme.MemberLight},
		"a report after an answer turns it":           {[]tea.Msg{lightBg, turnedDark}, theme.MemberDark},
		"a report of the mode in force does nothing":  {[]tea.Msg{lightBg, turnedLight}, theme.MemberLight},
		"an answer later than a turn changes nothing": {[]tea.Msg{appearanceTimeoutMsg{}, turnedLight, turnedDark, lightBg}, theme.MemberDark},
	} {
		t.Run(name, func(t *testing.T) {
			m := detectModel(t, testBuiltinPair(t))
			for _, msg := range tt.told {
				m = asModel(t, dropCmd(m.Update(msg)))
			}
			assertPaintedCanvas(t, m, tt.want)
		})
	}
}

func TestASingleThemeStaysAsTheTerminalTurns(t *testing.T) {
	m := detectModel(t, theme.ConstantNomination(testNordTheme(t)))
	before := m.View()
	for _, turned := range []tea.Msg{turnedLight, turnedDark, turnedLight} {
		m = asModel(t, dropCmd(m.Update(turned)))
		if got := m.View(); got.Content != before.Content || got.BackgroundColor != before.BackgroundColor {
			t.Fatalf("%T changed the screen", turned)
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

		m = asModel(t, dropCmd(m.Update(turnedLight)))
		if m.themeState.active != tried || m.View().Content != before {
			t.Fatalf("the turn took %s off, for %s", tried.Canvas.Value, m.themeState.active.Canvas.Value)
		}

		m = pressPanelKey(t, m, keyEsc)
		requireDrawnIn(t, m, testLightTheme(t), testDarkTheme(t))
	})
	t.Run("is what a single theme made one of a pair then goes by, whatever is answered late", func(t *testing.T) {
		m := tryingOn(t, theme.RawKeys{Theme: nordSlug})
		m = asModel(t, dropCmd(m.Update(turnedLight)))
		m = asModel(t, dropCmd(m.Update(darkBg)))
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

	m = asModel(t, dropCmd(m.Update(turnedLight)))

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
	setBack := ansi.ResetModeLightDark + ansi.SetBackgroundColor("#0b0c14")
	for name, tt := range map[string]struct {
		told []tea.Msg
		want string
	}{
		"it says nothing of the mode":     {nil, setBack},
		"it doesn't know the mode":        {[]tea.Msg{report(ansi.ModeNotRecognized)}, setBack},
		"it can't set the mode":           {[]tea.Msg{report(ansi.ModePermanentlyReset)}, setBack},
		"it knows another":                {[]tea.Msg{tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}}, setBack},
		"it knows the mode":               {[]tea.Msg{knowsTurns}, ansi.ResetModeLightDark},
		"it has told of a turn, no more":  {[]tea.Msg{turnedLight}, ansi.ResetModeLightDark},
		"it told of the mode in force":    {[]tea.Msg{turnedDark}, ansi.ResetModeLightDark},
		"a turn, and then no such mode":   {[]tea.Msg{turnedLight, report(ansi.ModeNotRecognized)}, ansi.ResetModeLightDark},
		"it says so as the picker leaves": {[]tea.Msg{keyCtrlC, knowsTurns}, ansi.ResetModeLightDark},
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

	p.Model = asModel(t, dropCmd(p.Update(turnedLight)))

	if p.resting != until {
		t.Errorf("the keys rest until %v, want %v still", p.resting, until)
	}
}
