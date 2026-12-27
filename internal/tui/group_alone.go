package tui

import (
	"fmt"
	"slices"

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

// within is g as c spells it, or none where c has no such group. With no group at all,
// those in none are every session.
func (g groupAlone) within(c project.Catalog) groupAlone {
	switch group, there := groupIn(c, g.name); {
	case !g.on:
	case there:
		return groupAlone{on: true, name: group.Name}
	case g.name == "" && len(c.Groups) > 0:
		return g
	}
	return groupAlone{}
}

// showAlone has the list show g, the cursor staying on its line where that is shown
// still, or on the heading it was folded away under.
func (m *Model) showAlone(g groupAlone) {
	on, line := m.sessionList.held(), idOf(m.sessionList.SelectedItem())
	m.alone = g
	m.failures.dropAloneGone()
	m.rebuildSessionList()
	if m.sessionList.find(on) < 0 && m.sessionList.find(line) < 0 {
		m.sessionList.selectFirst()
	}
}

// showChosenGroup is Enter on the groups card, which closes on the group of row
// shown alone, opened if it was folded, or for all the groups, on every one but those
// hidden.
func (m Model) showChosenGroup(row groupRow) (tea.Model, tea.Cmd) {
	if heading := groupLine(row.name); !row.every && m.folds[heading] {
		m.setFolded(heading, false)
	}
	m.showAlone(groupAlone{on: !row.every, name: row.name})
	cmd := m.closeCard()
	return m, cmd
}

// aloneGone is why every group is shown again: the one shown alone, group, has gone,
// or where that was those in none, every group has. It is told as a failure is, so it
// can't pass unread, but only for as long as it is so: until the user has other groups
// shown, or the picker closes, the next showing every one anyway.
type aloneGone struct{ group string }

func (g aloneGone) Error() string {
	if g.group == "" {
		return "No group is left, so every session is shown"
	}
	return g.group + " has gone, so every group is shown"
}

func (f *failures) dropAloneGone() {
	for _, err := range slices.Clone(f.untold) {
		if gone, is := err.(aloneGone); is { //nolint:errorlint // only ever added bare
			f.drop(gone)
		}
	}
}

// tellAloneGone has why every group is shown again told, was having been shown alone.
func (m *Model) tellAloneGone(was groupAlone) {
	if was.on && !m.alone.on {
		m.failures.add(aloneGone{was.name})
	}
}

// escShowsEvery reports whether Esc, with nothing said over the band, shows every
// group again. Finding, a pick and the preview beside the list have their own use for it.
func (m Model) escShowsEvery() bool {
	return m.alone.on && !m.finding() && !m.multiSelectMode && !m.escIsPreviews()
}

// answersAlone reports whether pressed does, or would but for a failure over the band
// that has had its Esc.
func (m Model) answersAlone(pressed tea.KeyPressMsg) bool {
	_, _, covered := m.passingClaim()
	past := m.failureOnScreen() && !m.failures.escFirst()
	return keyIsCode(pressed, tea.KeyEscape) && (!covered || past) && m.escShowsEvery()
}

const (
	aloneNone = "Showing what's in no group only."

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
		said = noticeOf("Showing ", name, " only.")
	}
	if m.escShowsEvery() {
		said.key, said.hint = "esc", "show all"
	}
	return bandAlone, said, true
}

// aloneRows is said as its band has room for it: clear of its hint, but where that
// would leave the text no room to be read.
func (m Model) aloneRows(said notice, width int) bandRows {
	laid, room := bandRows{before: said.before, label: said.label, key: said.key, hint: said.hint}, noticeBandTextWidth(bandAlone, width)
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
	case !m.alone.on || m.sessionList.searching() || len(m.sessionList.VisibleItems()) > 0:
		return ""
	case m.alone.name == "":
		return aloneNoneEmpty
	}
	return fmt.Sprintf(aloneEmpty, m.alone.name)
}
