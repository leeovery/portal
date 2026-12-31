package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// GroupEditor changes the groups the projects are in.
type GroupEditor interface {
	AddGroup(name, via string) error
	RenameGroup(group, to, via string) (project.GroupChange, error)
	DeleteGroup(group, via string) (project.GroupChange, error)
	// HideGroup takes a group's sessions off the list, or puts them back, and
	// ShowEveryGroup puts back those of every group hidden.
	HideGroup(group string, hidden bool, via string) error
	ShowEveryGroup(via string) error
	// MoveFolder has folder, linked to from, linked to to instead, either being
	// empty for no group, refusing one that has come to be linked elsewhere.
	MoveFolder(folder, from, to, via string) (bool, error)
	// ReplaceFolder has group linked to folder, linked to from, in place of was, both
	// or neither.
	ReplaceFolder(was, folder, from, group, via string) (bool, error)
}

// WithGroupEditor changes the groups through e. Without it, none can be.
func WithGroupEditor(e GroupEditor) Option {
	return func(m *Model) { m.groupEditor = e }
}

// groupsCard is the card of every group: which of its rows is highlighted, each
// told by groupRow.key.
type groupsCard struct {
	list cardList
	note cardNote
}

// groupRow is a row of the card: a group, or with neither a name nor every, what is
// in none.
type groupRow struct {
	name string
	// every is that it stands for all the groups together.
	every    bool
	folders  []string
	hidden   bool
	projects int
	counts   [stateCount]int
}

const (
	everyGroupKey = "every"
	noGroupKey    = "none"
	everyGroup    = "all groups"
)

// groupKey is the key of the row of the group called name, empty for those in none.
// It never is one of the other rows', whatever the name.
func groupKey(name string) string {
	if name == "" {
		return noGroupKey
	}
	return "group " + foldKey(name)
}

func (r groupRow) key() string {
	if r.every {
		return everyGroupKey
	}
	return groupKey(r.name)
}

// aGroup is whether it stands for one group, which can be hidden, edited and
// deleted.
func (r groupRow) aGroup() bool { return r.name != "" }

// groupRows are the card's rows: all the groups, each by name, then those in none.
// None where there is no group. The sessions are counted where the list has placed
// them already, those asleep left out.
func (m Model) groupRows() []groupRow {
	if len(m.catalog.Groups) == 0 {
		return nil
	}
	rows, at := []groupRow{{every: true}}, map[string]int{}
	for _, g := range m.catalog.Groups {
		at[foldKey(g.Name)] = len(rows)
		rows = append(rows, groupRow{name: g.Name, folders: g.Folders, hidden: g.Hidden})
	}
	at[""] = len(rows)
	rows = append(rows, groupRow{})
	for _, p := range project.OnePerFolder(m.catalog.Projects, m.keyOf) {
		rows[0].projects++
		rows[at[foldKey(m.places.index.Group(p.Path))]].projects++
	}
	for _, item := range m.sessionList.all {
		row, there := at[foldKey(item.Place.Group)]
		if state := item.Session.state(); there && state != stateAsleep {
			rows[row].counts[state]++
		}
	}
	return rows
}

func groupRowKeys(rows []groupRow) []string {
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.key()
	}
	return keys
}

// handleGroupsKey opens the groups card on the group shown alone, or else the one the
// cursor is in. Behind a filter no group shows, so it does nothing.
func (m Model) handleGroupsKey() (tea.Model, tea.Cmd) {
	if m.groupEditor == nil || m.sessionList.searching() {
		return m, nil
	}
	m.groups.list.ask()
	switch item := m.highlighted(); {
	case m.alone.on:
		m.groups.list.at = groupKey(m.alone.name)
	case idOf(item).kind == lineSession, idOf(item).kind == lineGroup:
		m.groups.list.at = groupKey(groupOf(item))
	}
	m.openCard(modalGroups)
	return m, nil
}

// renameGroupRow keeps the highlight on the row of the group n names.
func (m *Model) renameGroupRow(n naming) {
	if l := &m.groups.list; n.was != "" && l.at == groupKey(n.was) {
		l.at = groupKey(n.now)
	}
}

func (m *Model) settleGroups(msg tea.Msg) tea.Cmd {
	l, keys := &m.groups.list, groupRowKeys(m.groupRows())
	l.near(keys, usersOwn(msg), m.clock())
	m.settleList(l, keys, true, m.groupsView, msg)
	return nil
}

func (m Model) updateGroups(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.groups.note = cardNote{}
	if by, moves := moveOf(pressed); moves {
		m.groups.list.step(groupRowKeys(m.groupRows()), by, m.clock())
		return m, nil
	}
	switch {
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	case isRuneKey(pressed, "n"):
		return m.nameNewGroup()
	}
	row, ok := m.chosenGroupRow()
	switch {
	case !ok:
	case keyIsCode(pressed, tea.KeyEnter):
		return m.showChosenGroup(row)
	case isRuneKey(pressed, "h"):
		cmd := m.hideOrShow(row)
		return m, cmd
	case isRuneKey(pressed, "e") && row.aGroup():
		return m.editGroup(row.name)
	case isRuneKey(pressed, "d") && row.aGroup():
		return m.askRemoval(m.groupRemoval(row.name))
	}
	return m, nil
}

// highlightedGroupRow is the row highlighted, false for none.
func (m Model) highlightedGroupRow() (groupRow, bool) {
	rows := m.groupRows()
	i := m.groups.list.row(groupRowKeys(rows))
	if i < 0 {
		return groupRow{}, false
	}
	return rows[i], true
}

// chosenGroupRow is the row a key acts on: the one highlighted, unless something
// other than the user has only now put it there.
func (m Model) chosenGroupRow() (groupRow, bool) {
	row, ok := m.highlightedGroupRow()
	return row, ok && !m.groups.list.rests(m.clock())
}

// hideOrShow hides the group row stands for, or shows it. For all the groups it
// shows those hidden.
func (m *Model) hideOrShow(row groupRow) tea.Cmd {
	switch {
	case row.aGroup():
		return m.hideGroup(row.name, !row.hidden)
	case row.every && len(m.hiddenGroups()) > 0:
		return m.showEveryGroup()
	}
	return nil
}

// hideGroup hides group, folded however it was last looked in, or shows it, open still
// where it is. One shown alone is no more once hidden, or hiding it would take nothing
// off the list.
func (m *Model) hideGroup(group string, hidden bool) tea.Cmd {
	if m.refusedForName() {
		return nil
	}
	heading, editor, verb := groupLine(group), m.groupEditor, "show"
	save := &underWay{
		act:  act{what: group, doing: "showing", done: "shown"},
		show: func(c project.Catalog, _ func(string) string) project.Catalog { return c.GroupHidden(group, hidden) },
	}
	if hidden {
		verb, save.act = "hide", act{what: group, doing: "hiding", done: "hidden"}
		m.shutHidden(heading)
		if m.alone.is(group) {
			m.showAlone(groupAlone{})
		}
	} else if slices.Contains(m.hiddenOpen, heading) {
		save.folds = stayingOpen([]lineID{heading})
	}
	return m.save(save, func() error {
		if err := editor.HideGroup(group, hidden, "tui"); err != nil {
			return fmt.Errorf("couldn't %s %s: %w", verb, group, err)
		}
		return nil
	})
}

func (m *Model) showEveryGroup() tea.Cmd {
	if m.refusedForName() {
		return nil
	}
	editor, save := m.groupEditor, &underWay{
		act:   act{what: "every group", doing: "showing", done: "shown"},
		show:  func(c project.Catalog, _ func(string) string) project.Catalog { return c.EveryGroupShown() },
		folds: stayingOpen(m.hiddenOpen),
	}
	return m.save(save, func() error {
		if err := editor.ShowEveryGroup("tui"); err != nil {
			return fmt.Errorf("couldn't show every group: %w", err)
		}
		return nil
	})
}

const (
	deleteGroupTitle       = "Delete group?"
	deleteGroupConsequence = "Removes the group and its links to folders from Portal. Its projects, your sessions and your files stay."
	deleteGroupLabel       = "delete"
)

// groupRemoval asks to delete the group called group.
func (m Model) groupRemoval(group string) removal {
	editor := m.groupEditor
	return removal{
		title: deleteGroupTitle, name: group, group: group, consequence: deleteGroupConsequence, label: deleteGroupLabel,
		show:  func(c project.Catalog, _ func(string) string) project.Catalog { return c.GroupDeleted(group) },
		folds: func(f folds) folds { return f.with(groupLine(group), false) },
		remove: func() error {
			if _, err := editor.DeleteGroup(group, "tui"); err != nil {
				return fmt.Errorf("couldn't delete %s: %w", group, err)
			}
			return nil
		},
	}
}
