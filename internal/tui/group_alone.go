package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
)

// groupAlone is the one group the list shows, whether or not it is hidden, for as
// long as the picker is open. The zero one is none, every group being shown.
type groupAlone struct {
	on bool
	// name is empty for the sessions in no group.
	name string
}

func (g groupAlone) is(group string) bool { return g.on && project.SameGroup(g.name, group) }

// renamed is g by its new name, where it is the group n names.
func (g groupAlone) renamed(n naming) groupAlone {
	if n.was != "" && g.is(n.was) {
		g.name = n.now
	}
	return g
}

// within is g, or none where c has no such group. With no group at all, those in
// none are every session.
func (g groupAlone) within(c project.Catalog) groupAlone {
	_, there := groupIn(c, g.name)
	if g.on && (there || g.name == "" && len(c.Groups) > 0) {
		return g
	}
	return groupAlone{}
}

// showAlone has the list show g, the cursor staying on its line where that is shown
// still.
func (m *Model) showAlone(g groupAlone) {
	on := idOf(m.sessionList.SelectedItem())
	m.alone = g
	m.rebuildSessionList()
	if m.sessionList.find(on) < 0 {
		m.sessionList.selectFirst()
	}
}

// showChosenGroup is Enter on the groups card, which closes on the group of row
// shown alone, or for all the groups, on every one but those hidden.
func (m Model) showChosenGroup(row groupRow) (tea.Model, tea.Cmd) {
	m.showAlone(groupAlone{on: !row.every, name: row.name})
	cmd := m.closeCard()
	return m, cmd
}

// sayAloneGone says why every group is shown again, was having been shown alone.
func (m *Model) sayAloneGone(was groupAlone) tea.Cmd {
	if !was.on || m.alone.on || was.name == "" {
		return nil
	}
	return m.sayFailed(fmt.Errorf(aloneGone, was.name))
}

// escShowsEvery reports whether Esc, with nothing said over the band, shows every
// group again. Finding, and a pick, have their own use for it.
func (m Model) escShowsEvery() bool { return m.alone.on && !m.finding() && !m.multiSelectMode }

// answersAlone reports whether pressed does.
func (m Model) answersAlone(pressed tea.KeyPressMsg) bool {
	_, _, covered := m.passingClaim()
	return keyIsCode(pressed, tea.KeyEscape) && !covered && m.escShowsEvery()
}

const (
	aloneShown = "Showing %s only."
	aloneNone  = "Showing what's in no group only."
	aloneGone  = "%s has gone, so every group is shown"

	aloneEmpty     = "No session is in %s."
	aloneNoneEmpty = "Every session is in a group."
)

// aloneBandRows is how many rows of text its band may take: one on a screen too short
// for a band that stays, but none where that would leave the list no row.
func (m Model) aloneBandRows() int {
	if m.sharedRows() <= 1+blankUnderBand {
		return 0
	}
	return max(m.stayingBandRows()-blankUnderBand, 1)
}

// aloneClaim is the band that says only one group is shown, and how to have the
// rest back where Esc does that.
func (m Model) aloneClaim() (role noticeBandRole, said notice, ok bool) {
	if !m.alone.on || m.sessionList.searching() || m.aloneBandRows() == 0 {
		return bandWarning, notice{}, false
	}
	said = notice{text: aloneNone}
	if name := m.alone.name; name != "" {
		said = notice{text: fmt.Sprintf(aloneShown, name), label: name}
	}
	if m.escShowsEvery() {
		said.key, said.hint = "esc", "show all"
	}
	return bandAlone, said, true
}

// aloneRows is said as its band has room for it: clear of its hint, but where that
// would leave the text no room to be read.
func (m Model) aloneRows(said notice, width int) bandRows {
	laid, room := bandRows{label: said.label, key: said.key, hint: said.hint}, noticeBandTextWidth(bandAlone, width)
	if beside := room - ansi.StringWidth(said.key+" "+said.hint) - 2*cellGap; beside >= readableWarning {
		room = beside
	} else {
		laid.key, laid.hint = "", ""
	}
	laid.rows = capRows(wrappedRows(said.text, room), room, m.aloneBandRows(), "…")
	return laid
}

// emptyAlone is what the list says in place of its rows where the group it shows
// alone has none, empty for anything else.
func (m Model) emptyAlone() string {
	switch {
	case !m.alone.on || len(m.sessionList.VisibleItems()) > 0:
		return ""
	case m.alone.name == "":
		return aloneNoneEmpty
	}
	return fmt.Sprintf(aloneEmpty, m.alone.name)
}
