package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Carried by the flash so a theme signal's precedence tier is granted at set time
// rather than inferred from message text, which a copy edit would silently move a
// signal out of. What the tier does and does not arbitrate is on flashSlotClaim.
type flashOrigin int

const (
	flashOriginDefault flashOrigin = iota
	flashOriginTheme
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

// setDoneFlash is setFlash for what warns of nothing: what was done.
func (m *Model) setDoneFlash(done notice) tea.Cmd { return m.raiseFlash(bandDone, done) }

func (m *Model) raiseFlash(role noticeBandRole, said notice) tea.Cmd {
	m.flashGen++
	m.flashText, m.flashLabel, m.flashRole = said.text, said.label, role
	// Reset here so an unrelated message raised after a theme flash can't
	// inherit its tier.
	m.flashOrigin = flashOriginDefault
	m.resyncPageLayouts()
	return flashTickCmd(m.flashGen)
}

// Raise every theme signal through it: the tier is granted by the setter, not the
// wording, so a copy edit cannot move a signal out of the tier.
func (m *Model) setThemeFlash(text string) tea.Cmd {
	expiry := m.setFlash(text)
	m.flashOrigin = flashOriginTheme
	return expiry
}

// Deliberately leaves flashGen untouched so in-flight ticks keep comparing
// against the same monotonic sequence.
func (m *Model) clearFlash() {
	m.flashText, m.flashLabel = "", ""
	m.resyncPageLayouts()
}

// flashError flashes err's own words, which are the user's to read.
func (m Model) flashError(err error) (tea.Model, tea.Cmd) {
	cmd := m.setFlash(err.Error())
	return m, cmd
}

// sayFailed says why what was asked didn't happen: in the card open, which covers
// the list and its flash, or else as a flash.
func (m *Model) sayFailed(err error) tea.Cmd {
	note := cardNote{text: err.Error(), amiss: true}
	switch m.modal {
	case modalNewSession:
		m.newSession.note = note
	case modalEditProject:
		m.edit.note = note
	default:
		return m.setFlash(err.Error())
	}
	return nil
}
