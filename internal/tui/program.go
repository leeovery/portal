package tui

import tea "charm.land/bubbletea/v2"

// framesPerSecond is the most Bubble Tea allows. A frame is the longest a key,
// the first screen or the light/dark question waits to be sent, and an idle
// program draws none, so the rate costs nothing at rest.
const framesPerSecond = 120

// NewProgram is a program for the picker, or for a surface shown as the picker
// is, so each runs at one frame rate.
func NewProgram(m tea.Model, opts ...tea.ProgramOption) *tea.Program {
	return tea.NewProgram(m, append([]tea.ProgramOption{tea.WithFPS(framesPerSecond)}, opts...)...)
}
