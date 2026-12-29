package capture

import (
	"image/color"
	"iter"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
)

// Model is the scenario as Bubble Tea plays it, full screen in a terminal of
// whatever size, in real time from its first frame: its world built, then its
// clock started, reading the scenario's start as it starts; its bootstrap
// reaching the loading page as each cue comes, and its restore landing at its
// moment; the picker's own timers running; and each key shown as it's pressed,
// so a recording shows what was typed.
func (s Scenario) Model() tea.Model {
	return s.begun(time.Now)
}

// begun is the scenario played on clock.
func (s Scenario) begun(clock func() time.Time) ScenarioModel {
	return ScenarioModel{
		scenario: s,
		now:      clock,
		preview:  &keptPreview{},
		palettes: append([]theme.Theme{s.theme}, builtinPalettes()...),
		coloured: !s.colourless,
	}.playing(s.act)
}

// playing is the scenario on a, from its start: the act's world built first, then its
// start read, so every cue counts from the act's first frame.
func (m ScenarioModel) playing(a act) ScenarioModel {
	fx := a.world()
	began := m.now()
	m.stage = a.stagedOn(fx.Lister.sessions, func() time.Duration { return m.now().Sub(began) })
	m.deps = m.scenario.deps(fx, m.stage)
	m.deps.PreviewPersister = m.preview
	m.restarted = nil
	return m.picking()
}

// picking is the scenario on a picker opened afresh.
func (m ScenarioModel) picking() ScenarioModel {
	m.deps.PreviewOpen = m.preview.open.Load()
	m.picker, m.opened = tui.Build(m.deps), nil
	return m
}

// started is the picker just opened told the terminal's size, and begun.
func (m ScenarioModel) started() (ScenarioModel, tea.Cmd) {
	picker, sized := m.picker.Update(m.size)
	m.picker = picker.(tui.Model)
	return m, tea.Batch(sized, m.picker.Init())
}

// ScenarioModel is the picker playing a scenario, or the session it opened, until
// Portal's detach key goes back to the picker, or the terminal opened after a restart,
// until Portal is run in it; and the keys pressed lately, drawn as keycaps in the top
// gutter row, so a recording shows what was typed.
type ScenarioModel struct {
	picker tui.Model
	// opened is the session on the screen in the picker's place, and restarted what is
	// there since the Mac restarted, nil for none.
	opened    *openedSession
	restarted *newTerminal
	scenario  Scenario
	deps      tui.Deps
	stage     *stage
	preview   *keptPreview
	size      tea.WindowSizeMsg
	now       func() time.Time
	// palettes are the themes a screen can be drawn in, the scenario's first,
	// then the built-ins the theme panel previews; coloured is whether it's
	// drawn in colour.
	palettes []theme.Theme
	coloured bool
	typed    typed
}

// Picker is the picker as the scenario left it, for what its program's end
// owes the terminal.
func (m ScenarioModel) Picker() tui.Model {
	return m.picker
}

// typedFor is how long a key pressed is shown, from when the last was.
const typedFor = 1500 * time.Millisecond

// mostTyped is how many of the keys pressed lately are shown.
const mostTyped = 4

// typed are the keys pressed lately, as they're shown: the last few, while each
// was pressed within typedFor of the next, and when the last was.
type typed struct {
	keys []string
	last time.Time
}

// redrawMsg wakes the model to draw what the clock alone has changed.
type redrawMsg struct{}

func redrawIn(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return redrawMsg{} })
}

// restartMsg is the scenario's restart come.
type restartMsg struct{}

func (m ScenarioModel) Init() tea.Cmd {
	if m.scenario.restart == nil {
		return m.picker.Init()
	}
	restarts := tea.Tick(m.scenario.restart.at-m.stage.elapsed(), func(time.Time) tea.Msg { return restartMsg{} })
	return tea.Batch(m.picker.Init(), restarts)
}

// Update takes in a message as the picker does, or as what is on the screen in its
// place does, noting a key pressed to show.
func (m ScenarioModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var lapse tea.Cmd
	switch msg := msg.(type) {
	case redrawMsg:
		return m, nil
	case restartMsg:
		return m.restarting()
	case tea.WindowSizeMsg:
		m.size = msg
	case tea.KeyPressMsg:
		if m.blackedOut() {
			return m, nil
		}
		if m.opened == nil || m.opened.script == nil || !m.opened.script.takesProse(msg) {
			m.typed = m.typed.pressed(keyName(msg), m.now())
			lapse = redrawIn(typedFor)
		}
	}
	m, cmd := m.shown(msg)
	return m, tea.Batch(cmd, lapse)
}

// shown takes in a message with whatever is on the screen.
func (m ScenarioModel) shown(msg tea.Msg) (ScenarioModel, tea.Cmd) {
	switch {
	case m.restarted != nil:
		return m.inNewTerminal(msg)
	case m.opened != nil:
		return m.inSession(msg)
	}
	next, cmd := m.picker.Update(msg)
	m.picker = next.(tui.Model)
	name := m.picker.Selected()
	if name == "" {
		return m, cmd
	}
	// The picker quits on a pick, and Portal attaches it. Its watch would look on for ever.
	m.picker.StopWatching()
	m.opened = m.stage.opened(name)
	return m, m.opened.turns()
}

// turnMsg is a moment passing in the session on the screen, for one whose screen goes
// on by itself.
type turnMsg struct{ in *openedSession }

// turnEvery is how often such a screen is drawn: as often as the marks in it turn.
const turnEvery = 100 * time.Millisecond

func (o *openedSession) turns() tea.Cmd {
	if o.script == nil {
		return nil
	}
	return tea.Tick(turnEvery, func(time.Time) tea.Msg { return turnMsg{o} })
}

// inSession takes in a message with a session on the screen: the detach key goes
// back to the picker, its cursor on the session, Ctrl+C ends the play, and any other
// key is the session's. What the picker that opened it still had under way is dropped.
func (m ScenarioModel) inSession(msg tea.Msg) (ScenarioModel, tea.Cmd) {
	if turn, ok := msg.(turnMsg); ok && turn.in == m.opened {
		return m, m.opened.turns()
	}
	key, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		return m, nil
	case key.String() == "ctrl+c":
		return m, tea.Quit
	case key.String() == "alt+d":
		m.deps.ProgressReceiver = nil
		m.deps.Capture.Cursor = m.opened.name
		return m.picking().started()
	case m.opened.script != nil:
		m.opened.script.hears(key.String(), key.Text)
	}
	return m, nil
}

// restarting takes everything off the screen: the picker and the session that were on
// it are gone, with all they had under way.
func (m ScenarioModel) restarting() (ScenarioModel, tea.Cmd) {
	m.picker.StopWatching()
	m.opened, m.typed = nil, typed{}
	m.restarted = &newTerminal{greeting: m.scenario.restart.greeting, opensAt: m.now().Add(blackFor)}
	return m, redrawIn(blackFor)
}

// blackedOut reports whether the Mac is still restarting, its new terminal not open yet,
// so there is nothing to show and nothing to press a key in.
func (m ScenarioModel) blackedOut() bool {
	return m.restarted != nil && m.now().Before(m.restarted.opensAt)
}

// inNewTerminal takes in a message in the terminal opened since the restart: what is
// typed goes at its prompt, and Enter runs Portal, which begins the act after.
func (m ScenarioModel) inNewTerminal(msg tea.Msg) (ScenarioModel, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		return m, nil
	case key.String() == "ctrl+c":
		return m, tea.Quit
	case key.String() == "enter":
		return m.playing(m.scenario.restart.then).started()
	}
	typed := *m.restarted
	typed.typed += key.Text
	m.restarted = &typed
	return m, nil
}

// View draws the picker, or what is on the screen in its place, and in its top gutter row,
// which every page leaves blank, the keys pressed lately, while they're shown. A
// terminal too short for the gutter shows none, as the row is the page's own.
func (m ScenarioModel) View() tea.View {
	v := m.page()
	keys := m.typed.shown(m.now())
	rows := strings.Split(v.Content, "\n")
	if len(keys) == 0 || len(rows) <= 2*tui.Vinset {
		return v
	}
	rows[0] = m.keycaps(rows[0], keys, v.BackgroundColor)
	v.SetContent(strings.Join(rows, "\n"))
	return v
}

func (m ScenarioModel) page() tea.View {
	var v tea.View
	canvas := m.scenario.theme.Canvas.Color()
	switch {
	case m.blackedOut():
		v, canvas = terminalView("", m.size), color.Black
	case m.restarted != nil:
		v = m.restarted.view(m.size)
	case m.opened != nil:
		v = m.opened.view(m.size)
	default:
		return m.picker.View()
	}
	if m.coloured {
		v.BackgroundColor = canvas
	}
	return v
}

// pressed are the keys typed once key is pressed at now: those pressed within
// typedFor of it before, the last few, then it.
func (t typed) pressed(key string, now time.Time) typed {
	keys := []string{key}
	if now.Sub(t.last) < typedFor {
		keys = append(slices.Clone(t.keys), key)
	}
	return typed{keys: keys[max(len(keys)-mostTyped, 0):], last: now}
}

// shown are the keys typed as they're shown at now: none once they've had
// their time.
func (t typed) shown(now time.Time) []string {
	if now.Sub(t.last) >= typedFor {
		return nil
	}
	return t.keys
}

// footerKeyNames are the keys Portal's footer names otherwise than Bubble Tea
// does.
var footerKeyNames = map[string]string{
	"enter":     "⏎",
	"space":     "␣",
	"up":        "↑",
	"down":      "↓",
	"left":      "←",
	"right":     "→",
	"ctrl+up":   "^↑",
	"ctrl+down": "^↓",
	"shift+tab": "shift-tab",
	"home":      "Home",
	"end":       "End",
}

// keyName is a key as Portal's footer names it.
func keyName(key tea.KeyPressMsg) string {
	name := key.String()
	if footer, ok := footerKeyNames[name]; ok {
		return footer
	}
	return name
}

// keycaps draws the latest of keys that fit as keycaps over row, the screen's
// top gutter row, a cell apart, their right edge at the gutter's inset: in
// the theme the screen is drawn in, as its canvas says, or where it paints
// none, in reverse. The row keeps its width, and keeps every cell the caps
// don't cover; where not one key fits between the insets, it's left as it is.
func (m ScenarioModel) keycaps(row string, keys []string, canvas color.Color) string {
	capStyle, gapStyle := m.capStyles(canvas)
	width := ansi.StringWidth(row)
	room, end := width-2*tui.Hinset, width-tui.Hinset
	for i := range keys {
		caps := drawCaps(keys[i:], capStyle, gapStyle)
		if capsWidth := ansi.StringWidth(caps); capsWidth <= room {
			return ansi.Truncate(row, end-capsWidth, "") + ansi.ResetStyle + caps + ansi.ResetStyle + ansi.Cut(row, end, width)
		}
	}
	return row
}

// drawCaps draws each key as a keycap, a gap between each.
func drawCaps(keys []string, capStyle, gapStyle lipgloss.Style) string {
	caps := make([]string, len(keys))
	for i, key := range keys {
		caps[i] = capStyle.Render(" " + key + " ")
	}
	return strings.Join(caps, gapStyle.Render(" "))
}

// capStyles are the styles of a keycap and of the gaps between them: bold, the
// canvas on accent.key of the theme shown, the gaps the canvas; or where no
// theme is shown, bold in reverse, the gaps unstyled.
func (m ScenarioModel) capStyles(canvas color.Color) (capStyle, gapStyle lipgloss.Style) {
	th, ok := m.showing(canvas)
	if !ok {
		return lipgloss.NewStyle().Bold(true).Reverse(true), lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Bold(true).Foreground(th.Canvas.Color()).Background(th.AccentKey.Color()),
		lipgloss.NewStyle().Background(th.Canvas.Color())
}

// showing is the theme the screen is drawn in, as its canvas says: the
// scenario's, or the built-in the theme panel previews, whose canvas it is;
// reporting false for a screen that paints none.
func (m ScenarioModel) showing(canvas color.Color) (theme.Theme, bool) {
	if canvas == nil || !m.coloured {
		return theme.Theme{}, false
	}
	for _, th := range m.palettes {
		if sameColour(th.Canvas.Color(), canvas) {
			return th, true
		}
	}
	return theme.Theme{}, false
}

// sameColour reports whether two colours are the same red, green and blue.
func sameColour(a, b color.Color) bool {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	return ar == br && ag == bg && ab == bb
}

// builtinPalettes are the built-in themes, in their slugs' order.
func builtinPalettes() []theme.Theme {
	var palettes []theme.Theme
	for _, th := range builtins() {
		palettes = append(palettes, th)
	}
	return palettes
}

// builtins yields each built-in theme by its slug, in the slugs' order, loaded
// through the silent loader, as capturetool renders a theme rather than using
// one.
func builtins() iter.Seq2[string, theme.Theme] {
	return func(yield func(string, theme.Theme) bool) {
		loader := theme.NewSilentLoader()
		for _, slug := range theme.BuiltinSlugs() {
			result, rejection, found := loader.LoadBuiltin(slug)
			if found && rejection == nil && !yield(slug, result.Theme) {
				return
			}
		}
	}
}
