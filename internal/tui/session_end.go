package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// endWay is a way to end a session. Snoozing and killing ask first only where there is work
// to cut short, or nothing can tell; deleting, of a session killed already, is for good, so
// it always asks.
type endWay int

const (
	snoozing endWay = iota
	killing
	deleting
)

// endWords is how a way is asked for, asked about and told of.
type endWords struct {
	key   string
	modal modalState
	// several is the prompt for more than one, none for a way that is only ever of one.
	several modalState
	fate    fate
	// title heads the prompt, does is what y there is called, and ends begins the
	// sentence on what it costs.
	title, does, ends string
	doing, done       string
}

func (w endWay) words() endWords {
	return [...]endWords{
		snoozing: {snoozeKey, modalSnooze, modalSnoozeSeveral, sleeps, "Snooze", "snooze", "Snoozing", "snoozing", "snoozed"},
		killing:  {killKey, modalKillConfirm, modalKillSeveral, dies, "Kill", "kill", "Killing", "killing", "killed"},
		deleting: {killKey, modalDelete, modalNone, dies, "Delete", "delete", "Deleting", "deleting", "deleted"},
	}[w]
}

const (
	endTitleGlyph = "?"
	endKeyConfirm = "y"
	endWorking    = "Its agent is working. "
	endUntold     = "Portal can't tell whether its agent is working. "
	endRunsUntold = "Portal can't tell what's running. "
	deleteCosts   = "Deletes the session. Can't be undone."

	killedKept = " under Killed for a week."
)

// notice is what is said once s has been ended so.
func (w endWay) notice(s Session) notice {
	switch w {
	case snoozing:
		return noticeOf("Snoozed ", s.DisplayName(), ". Open it to bring it back.")
	case killing:
		return noticeOf("Killed ", s.DisplayName(), ". It's"+killedKept)
	}
	return noticeOf("Deleted ", s.DisplayName(), ".")
}

// severalNotice is notice for done of several.
func (w endWay) severalNotice(done int) notice {
	count := sessionsCounted(done)
	switch {
	case w == snoozing:
		return notice{text: "Snoozed " + count + "."}
	case done == 1:
		return notice{text: "Killed " + count + ". It's" + killedKept}
	}
	return notice{text: "Killed " + count + ". They're" + killedKept}
}

// SessionAsk is what a key asked for from inside a session: that Session be snoozed, or
// with Kill killed and, with ToShell, that the picker, up only to ask first, then quit.
type SessionAsk struct {
	Session       string
	Kill, ToShell bool
}

func (a SessionAsk) way() endWay {
	if a.Kill {
		return killing
	}
	return snoozing
}

// WithSessionAsk does what a key asked for from inside a session, as z or k would, once
// that session's row is listed.
func WithSessionAsk(ask SessionAsk) Option {
	return func(m *Model) {
		m.sessionAsk = ask
	}
}

// enders are what sessions are ended through, each nil where none can be so.
type enders struct {
	snoozer SessionSnoozer
	killer  SessionKiller
}

// endersFor are those for what by asked, or a key on the list where that is nothing.
func (m Model) endersFor(by SessionAsk) enders {
	if by.Session != "" {
		return enders{m.sessionSnoozer, m.askedKiller}
	}
	return enders{m.sessionSnoozer, m.sessionKiller}
}

func (e enders) can(way endWay) bool {
	if way == snoozing {
		return e.snoozer != nil
	}
	return e.killer != nil
}

// workOf is what ending each of sessions would cut short: nothing of one that isn't
// running, and nothing can tell of any other with nothing to ask.
func (e enders) workOf(sessions ...Session) []agents.Work {
	work := slices.Repeat([]agents.Work{agents.NotAtWork}, len(sessions))
	var running []Session
	var at []int
	for i, s := range sessions {
		if !s.notRunning() {
			running, at = append(running, s), append(at, i)
		}
	}
	if len(running) == 0 {
		return work
	}
	told := slices.Repeat([]agents.Work{agents.WorkUntold}, len(running))
	if e.snoozer != nil {
		told = e.snoozer.Work(running...)
	}
	for i, of := range at {
		work[of] = told[i]
	}
	return work
}

// act is ending s, asked being that the user was asked about what that cuts short.
func (e enders) act(way endWay, s Session, asked bool) *sessionAct {
	do := func() error { return e.snoozer.Snooze(s, asked) }
	switch way {
	case killing:
		do = func() error { return e.killer.KillSession(s, asked) }
	case deleting:
		do = func() error { return e.killer.DeleteKilled(s) }
	}
	words := way.words()
	a := actOf(s, words.doing, words.done, words.fate, do)
	a.said, a.toldLate = way.notice(s), way == killing
	return a
}

// endPrompt is what the prompt over one session asks: whether to end it so, work being
// what that would cut short, and by the key's ask from inside the session, none where a key
// on the list asked.
type endPrompt struct {
	way     endWay
	session Session
	work    agents.Work
	by      SessionAsk
}

// askEnd ends s so, asking first of one with anything to cut short, or that nothing can
// tell of, as of one that isn't answering. One already on its way out is left to that,
// which is said. by is the ask from inside the session, whose cancel goes back into it.
func (m Model) askEnd(way endWay, s Session, by SessionAsk) (Model, tea.Cmd) {
	words, through := way.words(), m.endersFor(by)
	if !through.can(way) {
		return m, nil
	}
	if a := m.ending(s.Name, words.key); a != nil {
		return m.sayEnding(a)
	}
	if !s.takes(words.key) {
		return m, nil
	}
	p := endPrompt{way: way, session: s, work: through.workOf(s)[0], by: by}
	if way != deleting && p.work == agents.NotAtWork {
		return m.end(p, false)
	}
	m.modal, m.endPrompt = words.modal, p
	return m, nil
}

// end does what p asks. The highlight stays on a session snoozed from inside it, for
// Enter to go back in.
func (m Model) end(p endPrompt, asked bool) (Model, tea.Cmd) {
	a := m.endersFor(p.by).act(p.way, p.session, asked)
	a.keeps = p.way == snoozing && p.by.Session != ""
	return m.actOn(a)
}

// End is u with s being ended as ask has it too, through z and k and with no picker, and
// whether it is: one a picker would ask about first is left for that to.
func (u Unfinished) End(ask SessionAsk, s Session, z SessionSnoozer, k SessionKiller) (Unfinished, bool) {
	through := enders{z, k}
	if through.workOf(s)[0] != agents.NotAtWork {
		return u, false
	}
	a := through.act(ask.way(), s, false)
	a.begin(lastOn(u.acts, s.Name), a.do)
	return Unfinished{acts: append(slices.Clone(u.acts), a), left: SeeThroughWait}, true
}

// applySessionAsk does what a key asked for from inside a session as the list is first
// drawn, its row taking the cursor first. A session no longer listed is gone, and
// nothing is said of it.
func (m *Model) applySessionAsk() tea.Cmd {
	ask := m.sessionAsk
	m.sessionAsk = SessionAsk{}
	if ask.Session == "" {
		return nil
	}
	var cmd tea.Cmd
	if s, ok := m.landingRow(ask.Session); ok {
		*m, cmd = m.askEnd(ask.way(), s, ask)
	}
	if m.modal == modalNone {
		*m, cmd = m.after(ask, cmd)
	}
	return cmd
}

// after goes where the ask by goes once nothing is left to ask of it: nowhere, cmd
// left to run, or to the shell.
func (m Model) after(by SessionAsk, cmd tea.Cmd) (Model, tea.Cmd) {
	if by.ToShell {
		return m.quit()
	}
	return m, cmd
}

// longestProgram is the most cells a program's name takes in the question, so that
// a long one leaves it on a phone.
const longestProgram = 32

// costs is what ending a session so that would cut work short, or may, is said to cost,
// in rows no wider than width.
func (w endWay) costs(work agents.Work, width int) string {
	ends := w.words().ends
	switch {
	case w == deleting:
		return deleteCosts
	case work == agents.AtWork:
		return endWorking + ends + " stops it."
	case work == agents.WorkUntold:
		return endUntold + ends + " stops it."
	case work.Program == "":
		return endRunsUntold + ends + " ends it."
	}
	return cutCells(work.Program, min(longestProgram, width), "…") + programDoes(work) + ". " + ends + " ends it."
}

// programDoes is what is said after the name of work's program.
func programDoes(work agents.Work) string {
	if work.Suspended {
		return " is suspended"
	}
	return " is running"
}

// titled is spec under the title of what. It is in the attention colour, its names in the
// accent, but for a deletion, since nothing else loses anything.
func (w endWay) titled(what string, spec destructiveConfirmSpec, th theme.Theme, colourless bool) destructiveConfirmSpec {
	words := w.words()
	spec.confirmKey, spec.confirmLabel = endKeyConfirm, words.does
	title := words.title + " " + what + "?"
	if w == deleting {
		spec.title = title
		return spec
	}
	spec.header, spec.harmless = modalTitleIn(th.AccentAttention, endTitleGlyph, title, th, colourless), true
	return spec
}

func (p endPrompt) spec(width int, th theme.Theme, colourless bool) destructiveConfirmSpec {
	return p.way.titled("session", destructiveConfirmSpec{
		targetName:  p.session.DisplayName(),
		consequence: p.way.costs(p.work, promptRoom(destructiveBodyWidth, width)),
	}, th, colourless)
}

func (m Model) viewEndPrompt() string {
	width, height, th := m.contentWidth(), m.contentHeight(), m.themeState.active
	return placeConfirmation(m.endPrompt.spec(width, th, m.colourless), width, height, th, m.colourless)
}

func (m Model) updateEndPrompt(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	p := m.endPrompt
	switch {
	case isRuneKey(keyMsg, endKeyConfirm):
		m = m.closeEndPrompt()
		if p.way == deleting && !m.killedStill(p.session) {
			return m, nil
		}
		m, cmd := m.end(p, true)
		return m.after(p.by, cmd)
	case keyIsCode(keyMsg, tea.KeyEscape) && p.by.Session != "":
		// Cancel puts the user back where they were: in the session.
		return m.closeEndPrompt().openSession(p.session.Name)
	case keyIsCode(keyMsg, tea.KeyEscape):
		return m.closeEndPrompt(), nil
	}
	return m, nil
}

// killedStill is whether the kill of s is still its last: brought back since, it runs or
// sleeps, or was killed again with more in it.
func (m Model) killedStill(s Session) bool {
	return slices.ContainsFunc(m.sessions, func(of Session) bool { return of.Name == s.Name && of.Killed.Equal(s.Killed) })
}

func (m Model) closeEndPrompt() Model {
	m.modal, m.endPrompt = modalNone, endPrompt{}
	return m
}
