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
// been answered, which a snooze always asks, a kill only where one of them is at work, and
// a wake, of those picked where each is asleep, never.

// several is what that prompt asks: to end each of sessions so, their names scrolled down
// by top.
type several struct {
	way      endWay
	sessions []severalOf
	top      int
}

// severalOf is a session the prompt lists, and what ending it would cut short, as told of
// when it was asked.
type severalOf struct {
	Session
	work agents.Work
}

const (
	severalScrollKey    = "↑↓"
	severalLabelScroll  = "scroll"
	severalWorking      = "its agent is working"
	severalUntold       = "can't tell"
	severalAsleep       = "asleep"
	severalEnds         = " ends what's running in them."
	snoozeSeveralAtRest = "Open any of them to bring it back."
	snoozeOneAtRest     = "Open it to bring it back."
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

// sessionNamed is the session called name, running or asleep.
func (m Model) sessionNamed(name string) (Session, bool) {
	i := slices.IndexFunc(m.sessions, func(s Session) bool { return s.Name == name && !s.killed() })
	if i < 0 {
		return Session{}, false
	}
	return m.sessions[i], true
}

// worksOn reports whether key, one for a session, is of any use on s: none on one under an
// act that leaves it none.
func (m Model) worksOn(key string, s Session) bool {
	return m.ending(s.Name, key) == nil && s.takes(key)
}

// canEnd is whether ending s so is of any use now.
func (m Model) canEnd(way endWay, s Session) bool {
	return way.isFor(s) && m.worksOn(way.words().key, s)
}

// worksOnPicked is how many of the sessions picked key would act on now. Enter opens every
// one or none: none with one on its way out, nor where two or more need windows that Portal
// can't open. Neither of the others acts while windows open. A snooze is of those running,
// and only where none is does its key wake the rest.
func (m Model) worksOnPicked(key string) int {
	picked, wakes := m.pickedSessions(), m.wakesHere()
	useful := len(slices.DeleteFunc(slices.Clone(picked), func(s Session) bool {
		return !m.worksOn(key, s) || key == snoozeKey && !wakes && !snoozing.isFor(s)
	}))
	blocked := m.burstPending
	if key == openKeyGlyph {
		blocked = useful < len(picked) || useful > 1 && m.DetectUnsupported()
	}
	if blocked {
		return 0
	}
	return useful
}

// actOnPicked does act to the sessions picked. A burst still to begin is dropped, or its
// windows would open behind the prompt. Once that ends the pick unasked the keys rest: a
// second press was for those picked too, not for the one highlighted.
func (m Model) actOnPicked(act func(m Model, picked []Session) (Model, tea.Cmd)) (Model, tea.Cmd) {
	m.pendingBurstEnter = false
	picked := m.pickedSessions()
	if len(picked) == 0 {
		return m, nil
	}
	m, cmd := act(m, picked)
	if !m.multiSelectMode {
		m.restKeys()
	}
	return m, cmd
}

// killPicked kills each of picked as the user saw it.
func (m Model) killPicked(picked []Session) (Model, tea.Cmd) {
	for i, s := range picked {
		picked[i] = m.asSeen(s)
	}
	if len(picked) == 1 {
		return m.askEnd(killing, picked[0], SessionAsk{})
	}
	return m.askSeveral(killing, picked)
}

// askSeveral ends so each of picked that it is of use on, asking first but for a kill that
// cuts nothing short.
func (m Model) askSeveral(way endWay, picked []Session) (Model, tea.Cmd) {
	if !m.enders().can(way) {
		return m, nil
	}
	left := slices.DeleteFunc(slices.Clone(picked), func(s Session) bool { return !m.canEnd(way, s) })
	if len(left) == 0 {
		return m.sayNoneLeft(way.words().does)
	}
	asked := several{way: way, sessions: make([]severalOf, len(left))}
	for i, work := range m.enders().workOf(left...) {
		asked.sessions[i] = severalOf{left[i], work}
	}
	if way == killing && !asked.cutsShort() {
		return m.actOnSeveral(asked)
	}
	m.modal, m.several = way.words().several, asked
	return m, nil
}

// cutsShort is whether ending any of them would cut work short, or may.
func (a several) cutsShort() bool {
	return slices.ContainsFunc(a.sessions, func(of severalOf) bool { return of.work != agents.NotAtWork })
}

// sayNoneLeft says that none of the sessions picked is one to do what does says to.
func (m Model) sayNoneLeft(does string) (Model, tea.Cmd) {
	cmd := m.setInfoFlash(notice{text: "Nothing picked is left to " + does + "."})
	return m, cmd
}

func (m Model) updateSeveral(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case isRuneKey(pressed, endKeyConfirm):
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
// any may have gone, or changed, while the prompt was up. Each is ended as the user saw
// it, and as asked about only where the prompt said that cuts anything short.
func (m Model) actOnSeveral(asked several) (Model, tea.Cmd) {
	through := m.enders()
	var acts []*sessionAct
	for _, of := range asked.sessions {
		if s, listed := m.sessionNamed(of.Name); listed && m.canEnd(asked.way, s) {
			acts = append(acts, through.act(asked.way, of.Session, of.work != agents.NotAtWork))
		}
	}
	if len(acts) == 0 {
		return m.exitMultiSelect().sayNoneLeft(asked.way.words().does)
	}
	return m.actOnAll(acts)
}

func (m *Model) scrollSeveral(by int) {
	furthest := m.severalLayout().maxOffset(modalRoom(m.contentHeight()))
	m.several.top = min(max(min(m.several.top, furthest)+by, 0), furthest)
}

// severalLayout is the prompt, whose keys name the scroll's only where its names scroll,
// and where that takes no row the prompt hasn't.
func (m Model) severalLayout() panelLayout {
	width, height, th := m.contentWidth(), m.contentHeight(), m.themeState.active
	spec := m.several.spec(width, th, m.colourless)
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

// spec is the prompt in a region width cells wide, drawn as the one of one session.
func (a several) spec(width int, th theme.Theme, colourless bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{consequence: a.costs(width)}
	for _, of := range a.sessions {
		spec.listed = append(spec.listed, listedName{name: of.DisplayName(), beside: of.said()})
	}
	return a.way.titled(sessionsCounted(len(a.sessions)), spec, th, colourless)
}

// said is what is said beside of's name: what ending it would cut short, or that it is
// asleep.
func (of severalOf) said() string {
	switch work := of.work; {
	case of.Asleep:
		return severalAsleep
	case work == agents.NotAtWork:
		return ""
	case work == agents.AtWork:
		return severalWorking
	case work.Program == "":
		return severalUntold
	default:
		return cutCells(work.Program, longestProgram, "…") + programDoes(work)
	}
}

// costs is the one sentence on what the act costs them all, in a region width cells wide:
// of one alone, its own prompt's.
func (a several) costs(width int) string {
	one := len(a.sessions) == 1
	switch {
	case one && a.cutsShort():
		return a.way.costs(a.sessions[0].work, promptRoom(destructiveBodyWidth, width))
	case one:
		return snoozeOneAtRest
	case a.cutsShort():
		return a.way.words().ends + severalEnds
	}
	return snoozeSeveralAtRest
}
