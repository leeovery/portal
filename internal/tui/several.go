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
// been answered, which a snooze always asks and a kill only where one of them is at work.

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

// worksOn reports whether key, one for a session, is of any use on s: none on one on its
// way out by an act that leaves it none.
func (m Model) worksOn(key string, s Session) bool {
	return m.ending(s.Name, key) == nil && s.takes(key)
}

// worksOnPicked is how many of the sessions picked key would act on now. Enter opens every
// one or none: none with one on its way out, nor where two or more need windows that Portal
// can't open. Neither of the others acts while windows open.
func (m Model) worksOnPicked(key string) int {
	picked := m.pickedSessions()
	useful := len(slices.DeleteFunc(slices.Clone(picked), func(s Session) bool { return !m.worksOn(key, s) }))
	blocked := m.burstPending
	if key == openKeyGlyph {
		blocked = useful < len(picked) || useful > 1 && m.DetectUnsupported()
	}
	if blocked {
		return 0
	}
	return useful
}

// actOnPicked ends the sessions picked so. A burst still to begin is dropped, or its
// windows would open behind the prompt. Once that ends the pick unasked the keys rest: a
// second press was for those picked too, not for the one highlighted.
func (m Model) actOnPicked(way endWay) (Model, tea.Cmd) {
	m.pendingBurstEnter = false
	picked := m.pickedSessions()
	if way == killing {
		for i, s := range picked {
			picked[i] = m.asSeen(s)
		}
	}
	if len(picked) == 0 || !m.endersFor(SessionAsk{}).can(way) {
		return m, nil
	}
	var cmd tea.Cmd
	if len(picked) == 1 {
		m, cmd = m.askEnd(way, picked[0], SessionAsk{})
	} else {
		m, cmd = m.askSeveral(way, picked)
	}
	if !m.multiSelectMode {
		m.restKeys()
	}
	return m, cmd
}

// askSeveral ends so each of picked that it is of use on, asking first but for a kill that
// cuts nothing short.
func (m Model) askSeveral(way endWay, picked []Session) (Model, tea.Cmd) {
	key := way.words().key
	left := slices.DeleteFunc(slices.Clone(picked), func(s Session) bool { return !m.worksOn(key, s) })
	if len(left) == 0 {
		return m.sayNoneLeft(way)
	}
	asked := several{way: way, sessions: make([]severalOf, len(left))}
	for i, work := range m.endersFor(SessionAsk{}).workOf(left...) {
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

func (m Model) sayNoneLeft(way endWay) (Model, tea.Cmd) {
	cmd := m.setDoneFlash(notice{text: "Nothing picked is left to " + way.words().does + "."})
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
	through, key := m.endersFor(SessionAsk{}), asked.way.words().key
	var acts []*sessionAct
	for _, of := range asked.sessions {
		if s, listed := m.sessionNamed(of.Name); listed && m.worksOn(key, s) {
			acts = append(acts, through.act(asked.way, of.Session, of.work != agents.NotAtWork))
		}
	}
	if len(acts) == 0 {
		return m.exitMultiSelect().sayNoneLeft(asked.way)
	}
	return m.actOnAll(actedTogether{acts: acts, said: asked.way.severalNotice})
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
