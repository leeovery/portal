package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const flashAutoClearDuration = 3 * time.Second

// Gen is the flashGen captured when the tick was scheduled, compared against the
// live value so a superseded flash's tick cannot early-clear the current one.
type flashTickMsg struct {
	Gen uint64
}

func flashTickCmd(gen uint64) tea.Cmd {
	return tea.Tick(flashAutoClearDuration, func(time.Time) tea.Msg {
		return flashTickMsg{Gen: gen}
	})
}

// The zero-zero shape (no Code, no Text) is non-actionable — a guard against
// library-emitted no-op key events; every real keystroke satisfies one condition.
func isActionableKey(msg tea.KeyPressMsg) bool {
	return msg.Code != 0 || msg.Text != ""
}

// setFlash raises text as a warning flash and returns the clear that takes it
// down again, which every caller owes the program. The generation is bumped, for
// an empty text too, so a clear of the flash before can't take down this one.
func (m *Model) setFlash(text string) tea.Cmd { return m.raiseFlash(bandWarning, notice{text: text}) }

// setInfoFlash is setFlash for what warns of nothing: that something is under way already,
// or that nothing is left to do.
func (m *Model) setInfoFlash(said notice) tea.Cmd { return m.raiseFlash(bandInfo, said) }

func (m *Model) raiseFlash(role noticeBandRole, said notice) tea.Cmd {
	m.flashGen++
	m.flashText, m.flashBefore, m.flashLabel, m.flashRole = said.text, said.before, said.label, role
	m.resyncLayout()
	return flashTickCmd(m.flashGen)
}

// Deliberately leaves flashGen untouched so in-flight ticks keep comparing
// against the same monotonic sequence.
func (m *Model) clearFlash() {
	m.flashText, m.flashBefore, m.flashLabel = "", "", ""
	m.resyncLayout()
}

// sayFailed says why what was asked didn't happen: in the card open, which covers
// the list and its flash, or else as a flash.
func (m *Model) sayFailed(err error) tea.Cmd {
	if note := m.noteCard(); note != nil {
		*note = cardNote{text: err.Error(), amiss: true}
		return nil
	}
	return m.setFlash(err.Error())
}
