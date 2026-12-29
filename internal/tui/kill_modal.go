package tui

import (
	tea "charm.land/bubbletea/v2"
)

const (
	killTitle       = "Kill session?"
	killConsequence = "Ends the session. Can't be undone."
	// An asleep session has nothing running to end.
	killAsleepConsequence = "Deletes the session. Can't be undone."
	killOneWoken          = "It has woken up."

	killKeyConfirm   = "y"
	killLabelConfirm = "kill"

	killKeyDetach   = "d"
	killLabelDetach = "detach"
)

// fromInside is the prompt the kill key asked for from inside the session,
// whose cancel goes back into it: d's choice is added, keeping it and staying
// in the picker. woken is that it called s asleep before.
func killModalSpec(s Session, fromInside, woken bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{
		title:        killTitle,
		targetName:   s.DisplayName(),
		consequence:  killCosts(s),
		confirmKey:   killKeyConfirm,
		confirmLabel: killLabelConfirm,
	}
	if woken {
		spec.changed = killOneWoken
	}
	if fromInside {
		spec.keep = footerHintGroup{key: killKeyDetach, label: killLabelDetach}
	}
	return spec
}

func killCosts(s Session) string {
	if s.Asleep {
		return killAsleepConsequence
	}
	return killConsequence
}

func (m Model) handleKillKey() (tea.Model, tea.Cmd) {
	if m.multiSelectMode {
		return m.actOnPicked(killKey)
	}
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	return m.askKill(si.Session)
}

// askKill asks before it kills s. One being killed already is left to that, which is
// said.
func (m Model) askKill(s Session) (Model, tea.Cmd) {
	if a := m.ending(s.Name, killKey); a != nil {
		return m.sayEnding(a)
	}
	m.modal, m.pendingKill = modalKillConfirm, s
	return m, nil
}

func killOf(killer SessionKiller, s Session) *sessionAct {
	return actOf(s, "killing", "killed", dies, func() error { return killer.KillSession(s.Name, s.Asleep) })
}

func (m Model) updateKillConfirmModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	s, fromInside := m.pendingKill, m.killFromInside
	switch {
	case isRuneKey(keyMsg, killKeyConfirm) && m.wokenSince(s):
		m.pendingKill, _ = m.sessionNamed(s.Name)
		m.killWoken = true
		m.deafen()
		return m, nil
	case isRuneKey(keyMsg, killKeyConfirm):
		killer := m.sessionKiller
		if fromInside {
			killer = m.askedKiller
		}
		return m.closeKillConfirm().actOn(killOf(killer, s))
	case fromInside && keyIsCode(keyMsg, tea.KeyEscape):
		// Cancel puts the user back where they were: in the session.
		return m.closeKillConfirm().openSession(s.Name)
	case keyIsCode(keyMsg, tea.KeyEscape), fromInside && isRuneKey(keyMsg, killKeyDetach):
		// k's cancel and the kill key's d both stay in the picker; `n` falls
		// through to the ignore-all tail.
		return m.closeKillConfirm(), nil
	}
	return m, nil
}

// wokenSince reports whether s, which a kill prompt called asleep, runs now: the yes was
// to deleting what was saved of it, not to ending what it runs. The prompt then says
// so, to be answered again.
func (m Model) wokenSince(s Session) bool {
	now, listed := m.sessionNamed(s.Name)
	return s.Asleep && listed && !now.Asleep
}

func (m Model) closeKillConfirm() Model {
	m.modal = modalNone
	m.pendingKill = Session{}
	m.killFromInside, m.killWoken = false, false
	return m
}
