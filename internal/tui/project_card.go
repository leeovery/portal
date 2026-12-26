package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
)

// projectEdit is a project's card: its name, its aliases and its group. Nothing
// waits to be saved but a group being chosen, which is as the field is left.
type projectEdit struct {
	project project.Project
	focus   editField
	mode    editMode
	name    string
	aliases []string
	// aliasAt is the alias the keys are for, one past the last being the + add
	// slot.
	aliasAt int
	group   groupChoice
	// onNewGroup is that the keys are for the + new slot, not for the group.
	onNewGroup bool
	// input is what is typed while mode is editModeEdit.
	input textinput.Model
	// changed is that the projects are to be read again as the card closes.
	changed bool
	note    cardNote
	// from is the card this one was opened over, modalNone for the list.
	from modalState
}

type editField int

const (
	editFieldName editField = iota
	editFieldAliases
	editFieldGroup
	editFields
)

type editMode int

const (
	editModeNavigate editMode = iota
	editModeEdit
)

func (m Model) handleEditProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.chosenProject()
	if !ok {
		return m, nil
	}
	return m.editProjectOf(pi.Project)
}

// notAProject is said of a session or a folder no project is stored for, so
// there is nothing to edit.
const notAProject = "%s isn't a saved project, so there is nothing to edit"

// handleEditSessionProjectKey edits the project of the session the cursor is
// on.
func (m Model) handleEditSessionProjectKey() (tea.Model, tea.Cmd) {
	si, ok := m.chosenSession()
	if !ok || m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}
	if dir := m.projectDir(si.Session); dir != "" {
		if stored, _, known := m.projectIndex.Match(dir); known {
			return m.editProjectOf(stored)
		}
	}
	name := cmp.Or(si.Place.Project, si.Session.DisplayName())
	cmd := m.setFlash(fmt.Sprintf(notAProject, name))
	return m, cmd
}

// editProjectOf opens p's card over whatever is open, which it goes back to.
func (m Model) editProjectOf(p project.Project) (tea.Model, tea.Cmd) {
	if m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}
	m.edit = projectEdit{project: p, name: p.Name, from: m.modal, group: m.storedGroup(p)}
	m.modal = modalEditProject

	all, err := m.aliasEditor.Load()
	if err != nil {
		m.faultEdit("couldn't read the aliases", err)
		return m, nil
	}
	maps.DeleteFunc(all, func(_, path string) bool { return path != p.Path })
	m.edit.aliases = slices.Sorted(maps.Keys(all))
	return m, nil
}

// closeProjectCard goes back to what the card was opened over. Its changes are
// on disk already, so the projects are only read again.
func (m Model) closeProjectCard() (tea.Model, tea.Cmd) {
	save := m.saveGroupChosen()
	changed := m.edit.changed
	m.leaveProjectCard()
	if !changed {
		return m, save
	}
	return m, tea.Batch(save, m.loadProjects())
}

// leaveProjectCard shows what the card was opened over, which is to show its
// changes.
func (m *Model) leaveProjectCard() {
	m.modal = m.edit.from
	m.edit = projectEdit{}
	if m.modal == modalNewSession {
		m.readAliases()
	}
}

func (m Model) updateEditProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		m.edit.note = cardNote{}
	}
	switch {
	case m.edit.mode == editModeEdit:
		return m.updateEditModeKey(msg)
	case isKey:
		return m.updateNavigateModeKey(pressed)
	}
	return m, nil
}

func (m Model) updateNavigateModeKey(pressed tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyIsCode(pressed, tea.KeyEscape):
		return m.closeProjectCard()
	case keyIsCode(pressed, tea.KeyTab), keyIsCode(pressed, tea.KeyDown):
		return m.focusField((m.edit.focus + 1) % editFields)
	case pressed.Code == tea.KeyTab && pressed.Mod == tea.ModShift, keyIsCode(pressed, tea.KeyUp):
		return m.focusField((m.edit.focus + editFields - 1) % editFields)
	case keyIsCode(pressed, tea.KeyLeft):
		m.moveElement(-1)
	case keyIsCode(pressed, tea.KeyRight):
		m.moveElement(+1)
	case keyIsCode(pressed, tea.KeyEnter):
		return m.actOnElement()
	case isRuneKey(pressed, "e") && !m.focusedOnSlot() && m.edit.focus != editFieldGroup,
		isRuneKey(pressed, "+") && m.focusedOnSlot():
		m.typeInElement()
	case isRuneKey(pressed, "x") && m.focusedOnChip():
		m.removeAlias(m.edit.aliasAt)
	case isRuneKey(pressed, "f") && m.edit.focus == editFieldGroup:
		return m, m.useFolderGroup()
	case isRuneKey(pressed, "d"):
		return m.askRemoveProject(m.edit.project)
	}
	return m, nil
}

func (m Model) updateEditModeKey(msg tea.Msg) (tea.Model, tea.Cmd) {
	if pressed, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case keyIsCode(pressed, tea.KeyEscape):
			m.edit.mode = editModeNavigate
			return m, nil
		case keyIsCode(pressed, tea.KeyEnter):
			return m.commitEdit()
		}
	}
	var cmd tea.Cmd
	m.edit.input, cmd = m.edit.input.Update(msg)
	return m, cmd
}

// focusField leaves the field the keys are for, saving a group chosen there, for
// field, which opens on what is likeliest wanted: the aliases on their + add
// slot, and the group on the one the project is in.
func (m Model) focusField(field editField) (tea.Model, tea.Cmd) {
	save := m.saveGroupChosen()
	m.edit.focus, m.edit.onNewGroup = field, false
	m.edit.aliasAt = len(m.edit.aliases)
	if field == editFieldGroup {
		m.edit.onNewGroup = len(m.groupsToChoose()) == 0
	}
	return m, save
}

func (m *Model) moveElement(delta int) {
	switch m.edit.focus {
	case editFieldAliases:
		m.edit.aliasAt = clampInt(m.edit.aliasAt+delta, 0, len(m.edit.aliases))
	case editFieldGroup:
		m.moveGroup(delta)
	}
}

func (m Model) focusedOnChip() bool {
	return m.edit.focus == editFieldAliases && m.edit.aliasAt < len(m.edit.aliases)
}

// focusedOnSlot reports whether the keys are for the + add or the + new slot.
func (m Model) focusedOnSlot() bool {
	return m.edit.onNewGroup || m.edit.focus == editFieldAliases && !m.focusedOnChip()
}

// actOnElement is ⏎: on a group it saves the choice, and anything else it opens
// to be typed in.
func (m Model) actOnElement() (tea.Model, tea.Cmd) {
	if m.edit.focus == editFieldGroup && !m.edit.onNewGroup {
		return m, m.saveGroupChosen()
	}
	m.typeInElement()
	return m, nil
}

func (m *Model) typeInElement() {
	input := stillInput()
	input.Focus()
	switch {
	case m.edit.focus == editFieldName:
		input.SetValue(m.edit.name)
	case m.focusedOnChip():
		input.SetValue(m.edit.aliases[m.edit.aliasAt])
	}
	input.CursorEnd()
	m.edit.input, m.edit.mode = input, editModeEdit
}

// commitEdit keeps what was typed. A value that can't be kept leaves the field as
// it was, the card saying why.
func (m Model) commitEdit() (tea.Model, tea.Cmd) {
	value := strings.TrimSpace(m.edit.input.Value())
	m.edit.mode = editModeNavigate
	switch m.edit.focus {
	case editFieldName:
		m.commitName(value)
	case editFieldAliases:
		m.commitAlias(value)
	case editFieldGroup:
		return m, m.nameGroup(value)
	}
	return m, nil
}

// faultEdit says in the card why an edit wasn't kept.
func (m *Model) faultEdit(what string, err error) {
	m.edit.note = cardNote{text: fmt.Sprintf("%s: %v", what, err), amiss: true}
}

// commitName renames the project, unless to nothing or to what it is called.
func (m *Model) commitName(value string) {
	if value == "" || value == m.edit.name {
		return
	}
	if err := m.projectEditor.Rename(m.edit.project.Path, value, "cli"); err != nil {
		m.faultEdit("couldn't rename the project", err)
		return
	}
	m.edit.name, m.edit.changed = value, true
}

// Empty deletes the chip, and a duplicate dedupes silently: an edited chip goes,
// the one it repeats staying.
func (m *Model) commitAlias(value string) {
	idx := m.edit.aliasAt
	switch at := slices.Index(m.edit.aliases, value); {
	case value == "" || at >= 0 && at != idx:
		m.dropAlias(idx)
	case at < 0:
		m.saveAlias(idx, value)
	}
}

// saveAlias stores value for the chip at idx, or for a new one past the last.
// The old alias goes only once the new one is stored, so a failure between the
// two leaves both, as the card then shows.
func (m *Model) saveAlias(idx int, value string) {
	if err := m.storeAlias(value); err != nil {
		m.edit.note = cardNote{text: err.Error(), amiss: true}
		return
	}
	m.edit.changed = true
	m.edit.aliases = slices.Insert(slices.Clone(m.edit.aliases), idx, value)
	if idx+1 < len(m.edit.aliases) {
		m.removeAlias(idx + 1)
		return
	}
	m.edit.aliasAt = len(m.edit.aliases)
}

// storeAlias points the alias name at the project, unless it already names
// another directory. Its error is the user's to read.
func (m *Model) storeAlias(name string) error {
	all, err := m.aliasEditor.Load()
	if err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	if path, held := all[name]; held && path != m.edit.project.Path {
		return fmt.Errorf("alias %s already names %s", name, resolver.AbbreviateHome(m.home, path))
	}
	if err := m.aliasEditor.SetAndSave(name, m.edit.project.Path, "cli"); err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	return nil
}

// dropAlias takes the chip at idx away, a new one past the last having nothing
// to take, and moves on to the + add slot.
func (m *Model) dropAlias(idx int) {
	if idx == len(m.edit.aliases) || m.removeAlias(idx) {
		m.edit.aliasAt = len(m.edit.aliases)
	}
}

// removeAlias deletes the alias at idx from the store and the card. One the
// store keeps keeps its chip.
func (m *Model) removeAlias(idx int) bool {
	name := m.edit.aliases[idx]
	if _, err := m.aliasEditor.DeleteAndSave(name, "cli"); err != nil {
		m.faultEdit("couldn't remove alias "+name, err)
		return false
	}
	m.edit.aliases = slices.Delete(slices.Clone(m.edit.aliases), idx, idx+1)
	m.edit.changed = true
	return true
}

func clampInt(v, lo, hi int) int { return max(min(v, hi), lo) }
