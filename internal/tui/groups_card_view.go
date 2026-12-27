package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"
)

const (
	groupsTitle     = "Groups"
	groupsCardWidth = 78
	noGroupsMessage = "No groups. n makes one."
	hiddenLabel     = "hidden"
)

var (
	newGroupKey = keymapEntry{Key: "n", Action: "new"}
	groupsBack  = keymapEntry{Key: "esc", Action: "back"}
)

// groupsKeys are the keys the card names, those that do nothing on the row
// highlighted left out.
func (m Model) groupsKeys() []keymapEntry {
	row, ok := m.highlightedGroupRow()
	if !ok {
		return []keymapEntry{newGroupKey, groupsBack}
	}
	if row.every {
		keys := []keymapEntry{{Key: "⏎", Action: "show all"}}
		if len(m.hiddenGroups()) > 0 {
			keys = append(keys, keymapEntry{Key: "h", Action: "show hidden"})
		}
		return append(keys, newGroupKey, groupsBack)
	}
	only := keymapEntry{Key: "⏎", Action: "show only this"}
	if !row.aGroup() {
		return []keymapEntry{only, newGroupKey, groupsBack}
	}
	hide := keymapEntry{Key: "h", Action: "hide"}
	if row.hidden {
		hide.Action = "show"
	}
	return []keymapEntry{only, hide, newGroupKey, {Key: "e", Action: "edit"}, {Key: "d", Action: "delete"}, groupsBack}
}

func (m Model) viewGroups() string { return m.viewCard(m.groupsView()) }

// groupsView is the card as the screen has room for it.
func (m Model) groupsView() cardView {
	pen := m.cardPen(groupsCardWidth)
	return pen.view(m.groupsCard(pen), modalRoom(m.contentHeight()))
}

func (m Model) groupsCard(pen cardPen) card {
	c := card{
		title: []inkedText{{bold(textPrimary), groupsTitle}}, airy: true, led: true,
		note: m.cardSaysOfProjects(m.groups.note), keys: m.groupsKeys(),
	}
	rows := m.groupRows()
	if len(rows) == 0 {
		said := ""
		if !m.projectsPending() && m.projectsErr == nil {
			said = noGroupsMessage
		}
		c.rows, c.row = 1, func(int) string { return pen.says(inkedText{plain(textMuted), " " + said}) }
		return c
	}
	l, columns := m.groups.list, m.groupColumnsOf(rows, pen)
	c.lists(l, groupRowKeys(rows), func(i int) string {
		return pen.listed(rows[i].key() == l.at, func(row *rowCells) { m.drawGroupRow(row, rows[i], columns) })
	})
	return c
}

// groupColumns is where each of a row's parts begins, and those it has no room for
// zero.
type groupColumns struct{ folders, projects int }

const (
	groupNameColumn = 2
	leastGroupName  = 11
	mostGroupName   = 22
	// What the folders keep where they are shown, and what they take where there is
	// room for more.
	leastGroupFolders = 12
	groupFolders      = 17
	// markCells is the room kept for the marks, enough for four states.
	markCells = 20
)

// groupColumnsOf fits the columns to rows and to pen: the folders go first where it
// has no room for them, then how many projects there are.
func (m Model) groupColumnsOf(rows []groupRow, pen cardPen) groupColumns {
	name, folders, projects := leastGroupName, groupFolders, 0
	for _, r := range rows {
		name = max(name, ansi.StringWidth(r.label()))
		folders = max(folders, ansi.StringWidth(m.foldersLabel(r.folders, pen.width)))
		projects = max(projects, ansi.StringWidth(projectsLabel(r.projects)))
	}
	name = min(name, mostGroupName)
	forName := pen.width - 2*cardListInset - cardListEdge - markCells - groupNameColumn - cellGap - projects
	forFolders := forName - name - cellGap
	after := groupNameColumn + min(name, forName) + cellGap
	switch {
	case forFolders >= leastGroupFolders:
		return groupColumns{folders: after, projects: after + min(folders, forFolders) + cellGap}
	case forName >= leastGroupName:
		return groupColumns{projects: after}
	}
	return groupColumns{}
}

func (r groupRow) label() string {
	switch {
	case r.every:
		return everyGroup
	case r.name == "":
		return noGroup
	}
	return r.name
}

func projectsLabel(n int) string {
	if n == 1 {
		return "1 project"
	}
	return fmt.Sprintf("%d projects", n)
}

// foldersLabel is the first of folders in no more than room cells, and how many
// more there are.
func (m Model) foldersLabel(folders []string, room int) string {
	if len(folders) == 0 {
		return ""
	}
	more := ""
	if n := len(folders) - 1; n > 0 {
		more = fmt.Sprintf(" +%d", n)
	}
	return endOf(oneLine(m.shortDir(folders[0])), room-ansi.StringWidth(more)) + more
}

func (m Model) drawGroupRow(row *rowCells, r groupRow, at groupColumns) {
	name, detail := plain(textTertiary), plain(textMuted)
	if r.hidden {
		name, detail = plain(textSubtle), plain(textSubtle)
	} else if !r.every && !r.aGroup() {
		name = plain(textMuted)
	}
	if row.chosen {
		name, detail = highlightedName(), plain(textTertiary)
	}
	last := row.width - cardListEdge
	end := stateCounts(r.counts, plain(textMuted))
	if r.hidden {
		end = []inkedText{{plain(textMuted), hiddenLabel}}
	}
	// before is where what comes before column ends, one there is no room for
	// leaving the row to the marks.
	before := func(column int) int {
		if column == 0 {
			return last - cellsOf(end)
		}
		return column - cellGap
	}

	row.to(groupNameColumn)
	nameEnds := at.projects
	if at.folders > 0 {
		nameEnds = at.folders
	}
	if nameEnds == 0 && !r.hidden {
		end = countsWithin(last-row.at-min(ansi.StringWidth(r.label()), leastGroupName), end)
	}
	row.putWithin(before(nameEnds), name, r.label())
	if at.folders > 0 {
		row.to(at.folders)
		row.put(detail, m.foldersLabel(r.folders, before(at.projects)-at.folders))
	}
	if at.projects > 0 {
		row.to(at.projects)
		row.put(detail, projectsLabel(r.projects))
		if !r.hidden {
			end = countsWithin(last-row.at, end)
		}
	}
	row.endBy(last, end...)
}
