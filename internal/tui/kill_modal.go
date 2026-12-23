package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	killTitle       = "Kill session?"
	killConsequence = "Ends the session. Can't be undone."

	killKeyConfirm   = "y"
	killLabelConfirm = "kill"

	killKeyDetach   = "d"
	killLabelDetach = "detach"
)

func renderKillModalContent(name string, fromInside bool, th theme.Theme, colourless bool) string {
	return renderDestructiveConfirm(killModalSpec(name, fromInside), th, colourless)
}

// fromInside is the prompt the kill key asked for from inside the session,
// whose cancel goes back into it: d's choice is added, keeping it and staying
// in the picker.
func killModalSpec(name string, fromInside bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{
		title:        killTitle,
		targetName:   name,
		consequence:  killConsequence,
		confirmKey:   killKeyConfirm,
		confirmLabel: killLabelConfirm,
	}
	if fromInside {
		spec.keep = footerHintGroup{key: killKeyDetach, label: killLabelDetach}
	}
	return spec
}

func (m Model) handleKillKey() (tea.Model, tea.Cmd) {
	si, ok := m.selectedSessionItem()
	if !ok {
		return m, nil
	}
	if m.sessionKiller == nil {
		return m, nil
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

	name, fromInside := m.pendingKill.Name, m.killFromInside
	switch {
	case isRuneKey(keyMsg, "y"):
		killer := m.sessionKiller
		if fromInside {
			killer = m.askedKiller
		}
		m = m.closeKillConfirm()
		return m, m.actAndRefresh(func() error { return killer.KillSession(name) })
	case fromInside && keyIsCode(keyMsg, tea.KeyEscape):
		// Cancel puts the user back where they were: in the session.
		return m.closeKillConfirm().openSession(name)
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
