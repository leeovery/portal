package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// In a pick the snooze's key and the kill's act on every session picked, wherever the
// highlight is: on one as outside a pick, and on more once one prompt for them all has
// been answered.

// several is what that prompt asks: key's act on each of sessions, whose names are
// scrolled down by top.
type several struct {
	key      string
	sessions []severalOf
	top      int
}

// severalOf is a session the prompt lists, and what a snooze of it would cut short, as
// told of when it was asked.
type severalOf struct {
	Session
	work agents.Work
}

const (
	severalKeyConfirm   = "y"
	severalScrollKey    = "↑↓"
	severalLabelScroll  = "scroll"
	severalWorking      = "its agent is working"
	severalUntold       = "can't tell"
	severalAsleep       = "asleep"
	snoozeSeveralEnds   = "Snoozing ends what's running in them."
	snoozeSeveralAtRest = "Open any of them to bring it back."
	killSeveral         = "Ends the sessions. Can't be undone."
	killSeveralAsleep   = "Deletes the sessions. Can't be undone."
	killSeveralMixed    = "Ends the sessions, and deletes those asleep. Can't be undone."
)

func sessionsCounted(n int) string {
	if n == 1 {
		return "1 session"
	}
	return fmt.Sprintf("%d sessions", n)
}

// pickedSessions are the sessions marked, in the order orderedMarkedSessions has them.
func (m Model) pickedSessions() []Session {
	var picked []Session
	for _, name := range m.orderedMarkedSessions() {
		if s, listed := m.sessionNamed(name); listed {
			picked = append(picked, s)
		}
	}
	return picked
}

func (m Model) sessionNamed(name string) (Session, bool) {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name })
	if i < 0 {
		return Session{}, false
	}
	return m.sessions[i], true
}

// worksOn reports whether key, one for a session, is of any use on s: none on one on its
// way out by an act that leaves it none, nor a snooze's on one asleep.
func (m Model) worksOn(key string, s Session) bool {
	return m.ending(s.Name, key) == nil && (key != snoozeKey || !s.Asleep)
}

// actOnPicked does what key does to the sessions picked. A burst still to begin is
// dropped, or its windows would open behind the prompt.
func (m Model) actOnPicked(key string) (Model, tea.Cmd) {
	m.pendingBurstEnter = false
	picked := m.pickedSessions()
	switch {
	case len(picked) == 0, key == snoozeKey && m.sessionSnoozer == nil:
		return m, nil
	case len(picked) == 1 && key == snoozeKey:
		m, cmd := m.askSnooze(picked[0], SnoozeAsk{})
		if !m.multiSelectMode {
			m.restKeys() // A second z was for the one picked too, not for the one highlighted.
		}
		return m, cmd
	case len(picked) == 1:
		return m.askKill(picked[0])
	}
	return m.askSeveral(key, picked)
}

// askSeveral asks before key's act on each of picked that it is of use on.
func (m Model) askSeveral(key string, picked []Session) (Model, tea.Cmd) {
	left := slices.DeleteFunc(slices.Clone(picked), func(s Session) bool { return !m.worksOn(key, s) })
	if len(left) == 0 {
		return m.sayNoneLeft(key)
	}
	asked := several{key: key, sessions: make([]severalOf, len(left))}
	for i, s := range left {
		asked.sessions[i].Session = s
	}
	m.modal = modalKillSeveral
	if key == snoozeKey {
		m.modal = modalSnoozeSeveral
		for i, work := range m.sessionSnoozer.Work(left...) {
			asked.sessions[i].work = work
		}
	}
	m.several = asked
	return m, nil
}

// listedNow are the sessions the prompt lists, those still listed, as they are now.
func (m Model) listedNow() []Session {
	var now []Session
	for _, of := range m.several.sessions {
		if s, listed := m.sessionNamed(of.Name); listed {
			now = append(now, s)
		}
	}
	return now
}

func (m Model) sayNoneLeft(key string) (Model, tea.Cmd) {
	does := killLabelConfirm
	if key == snoozeKey {
		does = snoozeLabel
	}
	cmd := m.setDoneFlash(notice{text: "Nothing picked is left to " + does + "."})
	return m, cmd
}

func (m Model) updateSeveral(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	woken := func(of severalOf) bool { return m.wokenSince(of.Session) }
	switch {
	case isRuneKey(pressed, severalKeyConfirm) && m.several.key == killKey && slices.ContainsFunc(m.several.sessions, woken):
		m, cmd := m.askSeveral(killKey, m.listedNow())
		m.deafen()
		return m, cmd
	case isRuneKey(pressed, severalKeyConfirm):
		asked := m.several
		return m.closeSeveral().actOnSeveral(asked)
	case keyIsCode(pressed, tea.KeyEscape):
		return m.closeSeveral(), nil
	case keyIsCode(pressed, tea.KeyUp):
		m.scrollSeveral(-1)
	case keyIsCode(pressed, tea.KeyDown):
		m.scrollSeveral(+1)
	}
	return m, nil
}

func (m Model) closeSeveral() Model {
	m.modal, m.several = modalNone, several{}
	return m
}

// actOnSeveral does what was asked to each session asked of that it is still of use on:
// any may have gone, or changed, while the prompt was up. A snooze of one is told that
// the user was asked of what it cuts short only where the prompt said it cuts any.
func (m Model) actOnSeveral(asked several) (Model, tea.Cmd) {
	var acts []*sessionAct
	for _, of := range asked.sessions {
		s, listed := m.sessionNamed(of.Name)
		switch {
		case !listed || !m.worksOn(asked.key, s):
		case asked.key == snoozeKey:
			acts = append(acts, snoozeOf(m.sessionSnoozer, of.Session, of.work != agents.NotAtWork))
		default:
			acts = append(acts, killOf(m.sessionKiller, of.Session))
		}
	}
	if len(acts) == 0 {
		return m.exitMultiSelect().sayNoneLeft(asked.key)
	}
	all := actedTogether{acts: acts}
	if asked.key == snoozeKey { // A session killed says so by going, as one alone does.
		all.said = func(done int) notice { return notice{text: "Snoozed " + sessionsCounted(done) + "."} }
	}
	return m.actOnAll(all)
}

func (m *Model) scrollSeveral(by int) {
	furthest := m.severalLayout().maxOffset(modalRoom(m.contentHeight()))
	m.several.top = min(max(min(m.several.top, furthest)+by, 0), furthest)
}

// severalLayout is the prompt, whose keys name the scroll's only where its names scroll,
// and where that takes no row the prompt hasn't.
func (m Model) severalLayout() panelLayout {
	width, height, th := m.contentWidth(), m.contentHeight(), m.themeState.active
	spec := m.several.spec(th, m.colourless)
	layout := destructiveConfirmLayout(spec, width, height, th, m.colourless)
	if layout.maxOffset(modalRoom(height)) == 0 {
		return layout
	}
	spec.scrolls = true
	if named := destructiveConfirmLayout(spec, width, height, th, m.colourless); !named.overflows(modalRoom(height)) {
		return named
	}
	return layout
}

func (m Model) viewSeveral() string {
	return placeModal(m.severalLayout(), m.several.top, m.contentWidth(), m.contentHeight(), m.themeState.active, m.colourless)
}

// spec is the prompt, drawn as the one of one session.
func (a several) spec(th theme.Theme, colourless bool) destructiveConfirmSpec {
	count := sessionsCounted(len(a.sessions))
	spec := destructiveConfirmSpec{confirmKey: severalKeyConfirm, consequence: a.costs()}
	if a.key == snoozeKey {
		spec.header = modalTitleIn(th.AccentAttention, snoozeTitleGlyph, "Snooze "+count+"?", th, colourless)
		spec.harmless, spec.confirmLabel = true, snoozeLabel
	} else {
		spec.title, spec.confirmLabel = "Kill "+count+"?", killLabelConfirm
	}
	for _, of := range a.sessions {
		spec.listed = append(spec.listed, listedName{name: of.DisplayName(), beside: a.beside(of)})
	}
	return spec
}

// beside is what is said beside of's name: what a snooze would cut short of it, or of one
// to be killed that it is asleep.
func (a several) beside(of severalOf) string {
	switch work := of.work; {
	case a.key == killKey && of.Asleep:
		return severalAsleep
	case a.key == killKey, work == agents.NotAtWork:
		return ""
	case work == agents.AtWork:
		return severalWorking
	case work.Program == "":
		return severalUntold
	default:
		return cutCells(work.Program, longestProgram, "…") + programDoes(work)
	}
}

// costs is the one sentence on what the act costs them all.
func (a several) costs() string {
	asleep, cuts := 0, false
	for _, of := range a.sessions {
		if of.Asleep {
			asleep++
		}
		cuts = cuts || of.work != agents.NotAtWork
	}
	switch {
	case a.key == snoozeKey && cuts:
		return snoozeSeveralEnds
	case a.key == snoozeKey:
		return snoozeSeveralAtRest
	case asleep == 0:
		return killSeveral
	case asleep == len(a.sessions):
		return killSeveralAsleep
	}
	return killSeveralMixed
}
