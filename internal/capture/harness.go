package capture

import (
	"cmp"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
)

func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// No Text: a modified key is not printable, and a Text-bearing message would
// also match rune arms it must not reach.
func keyPageDown() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}
}

// No Text, for the same reason as keyPageDown: these are not printable, and a
// Text-bearing message would also reach the rune arms they must not.
func keyEnter() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyEnter}
}

func ctrlEnter() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
}

func arrowDown() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyDown} }

func arrowLeft() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyLeft} }

func keyTab() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyTab}
}

// ModelAt drives the model to its captured state with no tea program running.
// BootstrapCompleteMsg and LoadingMinElapsedMsg are deliberately never sent:
// loading fixtures stay parked precisely because neither arrives.
func (f *Fixture) ModelAt(th theme.Theme, w, h int) tui.Model {
	w, h = f.renderSize(w, h)
	return f.modelAt(f.Deps(th), w, h)
}

// drawing is the fixture's golden frame source, kept at its frame size with any
// declared render size substituted, so the stem names the size it is drawn at.
func (f *Fixture) drawing() Drawing {
	w, h := f.renderSize(cmp.Or(f.frame.Width, harnessSize.Width), cmp.Or(f.frame.Height, harnessSize.Height))
	return Drawing{name: f.name, size: Size{Width: w, Height: h}, draw: f.draw}
}

// colourless joins the fixture's own NO_COLOR, so the environment can take
// colour away but never give it to a colourless fixture.
func (f *Fixture) draw(th theme.Theme, colourless bool, size Size) (tea.View, Size) {
	deps := f.Deps(th)
	deps.NoColor = deps.NoColor || colourless
	w, h := f.renderSize(size.Width, size.Height)
	return f.modelAt(deps, w, h).View(), Size{Width: w, Height: h}
}

// modelAt takes the size as rendered: any declared size already substituted.
func (f *Fixture) modelAt(deps tui.Deps, w, h int) tui.Model {
	deps.Capture.Still = true
	var model tea.Model = tui.Build(deps)
	model, _ = model.Update(tea.WindowSizeMsg{Width: w, Height: h})
	// As a terminal that tells its keys apart answers.
	model, _ = model.Update(tea.KeyboardEnhancementsMsg{Flags: ansi.KittyDisambiguateEscapeCodes})

	sessions, err := f.Lister.ListSessions()
	model, _ = model.Update(tui.SessionsMsg{Sessions: sessions, Err: err, Stop: f.stop})

	catalog, err := f.projectStore.Load()
	model, _ = model.Update(tui.ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups, Err: err})

	for _, event := range f.loadingEvents {
		model, _ = model.Update(event)
	}
	if f.fatalEvent.FailedStep > 0 {
		model, _ = model.Update(f.fatalEvent)
	}
	var cmd tea.Cmd
	for i, key := range f.captureKeys {
		if i == len(f.captureKeys)-1 && len(f.wakesBeforeLastKey) > 0 {
			model, _ = model.Update(tui.SessionsMsg{Sessions: running(sessions, f.wakesBeforeLastKey)})
		}
		model, cmd = model.Update(key)
		if f.landsEveryRead {
			model, cmd = landed(model, cmd), nil
		}
	}
	if f.landsLastKeyRead && cmd != nil {
		model, _ = model.Update(cmd())
	}
	return model.(tui.Model)
}

// running are sessions with those named no longer asleep.
func running(sessions []tui.Session, named []string) []tui.Session {
	sessions = slices.Clone(sessions)
	for i, s := range sessions {
		sessions[i].Asleep = s.Asleep && !slices.Contains(named, s.Name)
	}
	return sessions
}

// landed is the model once everything cmd leads to has come back.
func landed(model tea.Model, cmd tea.Cmd) tea.Model {
	for left := []tea.Cmd{cmd}; len(left) > 0; left = left[1:] {
		if left[0] == nil {
			continue
		}
		switch msg := left[0]().(type) {
		case nil:
		case tea.BatchMsg:
			left = append(left, msg...)
		default:
			var next tea.Cmd
			model, next = model.Update(msg)
			left = append(left, next)
		}
	}
	return model
}

// renderSize substitutes whichever dimension the fixture declares for the
// caller's, so every consumer renders a geometry fixture at the size that
// produces its frame without a branch of its own.
func (f *Fixture) renderSize(w, h int) (int, int) {
	return substituteDeclaredSize(f.width, f.height, w, h)
}

// A declared dimension replaces the caller's, and a zero one takes it.
func substituteDeclaredSize(declaredW, declaredH, w, h int) (int, int) {
	if declaredW > 0 {
		w = declaredW
	}
	if declaredH > 0 {
		h = declaredH
	}
	return w, h
}

// PinRenderSize rewrites a resize to the fixture's declared render size, for a
// live consumer whose window size is the terminal's rather than its own choice.
// Any other message passes through.
func (f *Fixture) PinRenderSize(msg tea.Msg) tea.Msg {
	resize, ok := msg.(tea.WindowSizeMsg)
	if !ok {
		return msg
	}
	resize.Width, resize.Height = f.renderSize(resize.Width, resize.Height)
	return resize
}

// RenderSwapRender renders the fixture under theme a, swaps it live to theme b
// through the production Model.ApplyTheme, and renders again. One model,
// deliberately: cached styles are assigned at construction, so two models would
// each render correctly while live swap was broken.
func (f *Fixture) RenderSwapRender(a, b theme.Theme, w, h int) (before, after string) {
	m := f.ModelAt(a, w, h)
	before = m.View().Content
	m.ApplyTheme(b)
	return before, m.View().Content
}

// Colourless reports whether the fixture renders under the NO_COLOR carve-out,
// read off its own Deps so the exclusion stays structural rather than a
// hand-maintained name list.
func (f *Fixture) Colourless() bool {
	return f.Deps(theme.Theme{}).NoColor
}
