package tui

import (
	tea "charm.land/bubbletea/v2"
)

const (
	killTitle       = "Kill session?"
	killConsequence = "Ends the session. Can't be undone."
	// An asleep session has nothing running to end.
	killAsleepConsequence = "Deletes the session. Can't be undone."

	killKeyConfirm   = "y"
	killLabelConfirm = "kill"

	killKeyDetach   = "d"
	killLabelDetach = "detach"
)

// fromInside is the prompt the kill key asked for from inside the session,
// whose cancel goes back into it: d's choice is added, keeping it and staying
// in the picker.
func killModalSpec(s Session, fromInside bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{
		title:        killTitle,
		targetName:   s.DisplayName(),
		consequence:  killConsequence,
		confirmKey:   killKeyConfirm,
		confirmLabel: killLabelConfirm,
	}
	if s.Asleep {
		spec.consequence = killAsleepConsequence
	}
	if fromInside {
		spec.keep = footerHintGroup{key: killKeyDetach, label: killLabelDetach}
	}
	return spec
}

func (m Model) handleKillKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	if m.sessionKiller == nil {
		return m, nil
	}
	if a := m.ending(si.Session.Name, killKey); a != nil {
		return m.sayEnding(a)
	}
	m.modal = modalKillConfirm
	m.pendingKill = si.Session
	return m, nil
}

func (m Model) updateKillConfirmModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	s, fromInside := m.pendingKill, m.killFromInside
	switch {
	case isRuneKey(keyMsg, "y"):
		killer := m.sessionKiller
		if fromInside {
			killer = m.askedKiller
		}
		kill := &sessionAct{underWay: underWay{act: act{s.DisplayName(), "killing", "killed"}}, session: s, fate: dies}
		return m.closeKillConfirm().actOn(kill, func() error { return killer.KillSession(s.Name) })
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

func (m Model) closeKillConfirm() Model {
	m.modal = modalNone
	m.pendingKill = Session{}
	m.killFromInside = false
	return m
}
