package tui

import (
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// openingSaidAfter is how long an open may take before the page says it is
// under way: most are done sooner, and a band that came and went would only
// make the list jump.
const openingSaidAfter = 300 * time.Millisecond

// openingCancelHint names the key that drops an open under way.
const openingCancelHint = "esc cancel"

// waitingOpen is an open that waits, on its session being read again or brought
// back. It is the user's until they move on from it: they may be looking at
// another session by the time it is done.
type waitingOpen struct {
	// gen numbers the opens asked for, so only the last one acts.
	gen uint64
	// name is the session's, "" with no open under way.
	name string
	// back is what it is bringing back, nil for nothing. It outlasts the name, for whoever
	// judges whether the user has left it.
	back *bringing
	// said is whether it has taken long enough for the page to say so.
	said bool
}

// WithInitialOpening lands the page as it says the open of the session name is
// taking long, which a one-shot render can't wait for.
func WithInitialOpening(name string) Option {
	return func(m *Model) {
		m.opening = waitingOpen{name: name, said: name != ""}
	}
}

// openingLateMsg is the open numbered gen having taken openingSaidAfter.
type openingLateMsg struct{ gen uint64 }

// beginOpen has the open of the session name wait for what work ends in, a
// message carrying the open's number, in place of any before it.
func (m Model) beginOpen(name string, work func(gen uint64) tea.Msg) (Model, tea.Cmd) {
	gen := m.opening.gen + 1
	m.opening = waitingOpen{gen: gen, name: name}
	return m, tea.Batch(
		func() tea.Msg { return work(gen) },
		tea.Tick(openingSaidAfter, func(time.Time) tea.Msg { return openingLateMsg{gen} }),
	)
}

// dropOpen leaves the open under way to end with no one waiting on it.
func (m *Model) dropOpen() { m.opening.name = "" }

// landOpen takes in that the open numbered gen is done, reporting whether it is
// still the user's: the last asked for and not dropped, with the picker on its
// list and nothing over it, or on a signpost, whose session is then the one opened, and
// that session not on its way out.
func (m *Model) landOpen(gen uint64) bool {
	name := m.opening.name
	awaited := gen == m.opening.gen && name != ""
	if awaited {
		m.dropOpen()
	}
	there := m.modal == modalNone || m.modal == modalSignpost
	return awaited && m.activePage == PageSessions && there && m.ending(name, openKeyGlyph) == nil
}

func (m *Model) sayOpening(late openingLateMsg) {
	m.opening.said = late.gen == m.opening.gen
}

// openingClaim is what the page's band says of an open that is taking long.
func (m Model) openingClaim() (notice, bool) {
	if !m.opening.said || m.opening.name == "" {
		return notice{}, false
	}
	said := noticeOf("Opening ", m.calledOnRow(m.opening.name), "…")
	said.hint = openingCancelHint
	return said, true
}

// attention is what the user has in front of them: what is over the list, the row
// under their cursor, what they filter for, and what they pick.
type attention struct {
	modal   modalState
	whole   bool
	on      lineID
	state   list.FilterState
	filter  string
	picking bool
	picked  int
}

func (m Model) attention() attention {
	return attention{
		modal: m.modal, whole: m.previewForm() == previewWhole,
		on: idOf(m.highlighted()), state: m.sessionList.FilterState(), filter: m.sessionList.FilterValue(),
		picking: m.multiSelectMode, picked: len(m.selectedSessions),
	}
}

// dropOpenLeft drops the open under way before msg once msg, the user's own, has
// taken them on to anything else.
func (m *Model) dropOpenLeft(was Model, msg tea.Msg) {
	if !usersOwn(msg) || m.opening.gen != was.opening.gen {
		return
	}
	if m.attention() != was.attention() {
		m.dropOpen()
	}
}
