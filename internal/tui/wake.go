package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// The snooze's key wakes a session the user sees asleep (snooze.go).

// wake brings s back and leaves the user where they are. One that runs by now is left as
// it is.
func (m Model) wake(s Session) (Model, tea.Cmd) {
	if m.sessionRestorer == nil {
		return m, nil
	}
	if a := m.ending(s.Name, snoozeKey); a != nil {
		return m.sayEnding(a)
	}
	if !s.Asleep {
		return m, nil
	}
	return m.actOn(m.waking(s))
}

// wakeAll is wake for each of picked, saying so where none is left asleep.
func (m Model) wakeAll(picked []Session) (Model, tea.Cmd) {
	if m.sessionRestorer == nil {
		return m, nil
	}
	var acts []*sessionAct
	for _, s := range picked {
		if s.Asleep && m.worksOn(snoozeKey, s) {
			acts = append(acts, m.waking(s))
		}
	}
	if len(acts) == 0 {
		return m.sayNoneLeft(wakeWord)
	}
	return m.actOnAll(acts)
}

func (m Model) waking(s Session) *sessionAct {
	restorer := m.sessionRestorer
	return waking(s, func() error { return restorer.Wake(s) })
}

func waking(s Session, do func() error) *sessionAct {
	return actOf(s, "waking", "woken", wakes, do)
}

// wakeWord is what the snooze's key does where it wakes.
const wakeWord = "wake"

// wakesHere is whether that is what it does now: to the sessions picked, each being
// asleep, or to the one under the cursor.
func (m Model) wakesHere() bool {
	if m.multiSelectMode {
		picked := m.pickedSessions()
		return len(picked) > 0 && !slices.ContainsFunc(picked, snoozing.isFor)
	}
	s, on := m.previewed()
	return on && s.Asleep
}
