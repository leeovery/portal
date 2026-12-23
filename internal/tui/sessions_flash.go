package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// The zero value is flashWarning, so an unparameterised setFlash stays a warning.
type flashKind int

const (
	flashWarning flashKind = iota
	flashSuccess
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
func (m *Model) setFlash(text string) tea.Cmd {
	m.flashGen++
	m.flashText = text
	// Reset both defaults here so a success flash or a theme flash cannot be
	// inherited by an unrelated message raised after it.
	m.flashKind = flashWarning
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

// The success kind is glyph-backed (✓), never colour-only.
func (m *Model) setSuccessFlash(text string) tea.Cmd {
	expiry := m.setFlash(text)
	m.flashKind = flashSuccess
	return expiry
}

// Deliberately leaves flashGen untouched so in-flight ticks keep comparing
// against the same monotonic sequence.
func (m *Model) clearFlash() {
	m.flashText = ""
	m.resyncPageLayouts()
}

// flashError flashes err's own words, which are the user's to read.
func (m Model) flashError(err error) (tea.Model, tea.Cmd) {
	cmd := m.setFlash(err.Error())
	return m, cmd
}
