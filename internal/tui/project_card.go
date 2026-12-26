package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// projectEdit is a project's card: its name, its aliases and its group. Nothing
// waits to be saved but a group being chosen, which is as the field is left.
type projectEdit struct {
	project project.Project
	focus   editField
	aliases chipRow
	// group is the one chosen in the card, where chose is that one has been.
	group groupChoice
	chose bool
	// onNewGroup is that the keys are for the + new slot, not for the group.
	onNewGroup bool
	// typing is what is typed in what the keys are for.
	typing typing
	// changed is that the projects are to be read again as the card closes.
	changed bool
	note    cardNote
}

type editField int

const (
	editFieldName editField = iota
	editFieldAliases
	editFieldGroup
	editFields
)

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
	if dir := m.places.projectDir(si.Session); dir != "" {
		if stored, known := m.projectAt(dir); known {
			return m.editProjectOf(stored)
		}
	}
	cmd := m.setFlash(m.nothingToEdit(cmp.Or(si.Place.Project, si.Session.DisplayName())))
	return m, cmd
}

// nothingToEdit is why there is no card for the project of what is called name.
func (m Model) nothingToEdit(name string) string {
	if m.projectsErr != nil {
		return projectsUnread(m.projectsErr)
	}
	return fmt.Sprintf(notAProject, name)
}

// editProjectOf opens p's card over whatever is open, which it goes back to.
func (m Model) editProjectOf(p project.Project) (tea.Model, tea.Cmd) {
	if m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}
	m.edit = projectEdit{project: p}
	m.openCard(modalEditProject)

	all, err := m.aliasEditor.Load()
	if err != nil {
		m.faultEdit("couldn't read the aliases", err)
		return m, nil
	}
	maps.DeleteFunc(all, func(_, path string) bool { return !m.namesFolder(path, p.Path) })
	m.edit.aliases.values = slices.Sorted(maps.Keys(all))
	return m, nil
}

// closeProjectCard goes back to what the card was opened over. Its changes are
// on disk already, so the projects are only read again.
func (m Model) closeProjectCard() (tea.Model, tea.Cmd) {
	cmds := []tea.Cmd{m.saveGroupChosen()}
	if m.edit.changed {
		cmds = append(cmds, m.loadProjects())
	}
	closed := m.closeCard()
	return m, tea.Batch(append(cmds, closed)...)
}

func (m Model) updateProjectCard(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		m.edit.note = cardNote{}
	}
	switch {
	case m.edit.typing.on:
		return m.typeInProjectCard(msg)
	case isKey:
		return m.moveInProjectCard(pressed)
	}
	return m, nil
}

func (m Model) moveInProjectCard(pressed tea.KeyPressMsg) (tea.Model, tea.Cmd) {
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
		m.edit.aliases.drop(m.removeAlias)
	case isRuneKey(pressed, "f") && m.edit.focus == editFieldGroup:
		cmd := m.useFolderGroup()
		return m, cmd
	case isRuneKey(pressed, "d") && m.edit.focus == editFieldName:
		return m.askRemoveProject(m.edit.project)
	}
	return m, nil
}

func (m Model) typeInProjectCard(msg tea.Msg) (tea.Model, tea.Cmd) {
	step, cmd := m.edit.typing.step(msg)
	if step == typingKept {
		return m.commitEdit()
	}
	return m, cmd
}

// focusField leaves the field the keys are for, saving a group chosen there, for
// field, which opens on what is likeliest wanted: the aliases on their + add
// slot, and the group on the one the project is in.
func (m Model) focusField(field editField) (tea.Model, tea.Cmd) {
	save := m.saveGroupChosen()
	m.edit.focus, m.edit.onNewGroup, m.edit.typing = field, false, typing{}
	m.edit.aliases.toSlot()
	if field == editFieldGroup {
		m.edit.onNewGroup = len(m.groupsToChoose()) == 0
	}
	return m, save
}

func (m *Model) moveElement(delta int) {
	switch m.edit.focus {
	case editFieldAliases:
		m.edit.aliases.move(delta)
	case editFieldGroup:
		if !m.refusedForName() {
			m.moveGroup(delta)
		}
	}
}

func (m Model) focusedOnChip() bool {
	return m.edit.focus == editFieldAliases && !m.edit.aliases.onSlot()
}

// focusedOnSlot reports whether the keys are for the + add or the + new slot.
func (m Model) focusedOnSlot() bool {
	return m.edit.onNewGroup || m.edit.focus == editFieldAliases && !m.focusedOnChip()
}

// actOnElement is ⏎: on a group it saves the choice, and anything else it opens
// to be typed in.
func (m Model) actOnElement() (tea.Model, tea.Cmd) {
	if m.edit.focus == editFieldGroup && !m.edit.onNewGroup {
		cmd := m.saveGroupChosen()
		return m, cmd
	}
	m.typeInElement()
	return m, nil
}

func (m *Model) typeInElement() {
	value := ""
	switch m.edit.focus {
	case editFieldName:
		value = m.edit.project.Name
	case editFieldAliases:
		value = m.edit.aliases.value()
	case editFieldGroup:
		if m.refusedForName() {
			return
		}
	}
	m.edit.typing.start(value)
}

// commitEdit keeps what was typed. A value that can't be kept leaves the field as
// it was, the card saying why.
func (m Model) commitEdit() (tea.Model, tea.Cmd) {
	value := m.edit.typing.value()
	switch m.edit.focus {
	case editFieldName:
		cmd := m.commitName(value)
		return m, cmd
	case editFieldAliases:
		m.edit.aliases.keep(value, m.addAlias, m.removeAlias)
	case editFieldGroup:
		cmd := m.nameGroup(value)
		return m, cmd
	}
	return m, nil
}

// faultEdit says in the card why an edit wasn't kept.
func (m *Model) faultEdit(what string, err error) {
	m.edit.note = cardNote{text: fmt.Sprintf("%s: %v", what, err), amiss: true}
}

// commitName renames the project, unless to nothing.
func (m *Model) commitName(value string) tea.Cmd {
	if value == "" {
		return nil
	}
	was, editor := m.edit.project, m.projectEditor
	return m.saveProjects(savingOf(was, "new name"),
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.Renamed(was.Path, value) },
		func() error {
			if err := editor.Rename(was.Path, value, "tui"); err != nil {
				return fmt.Errorf("couldn't rename %s: %w", was.Name, err)
			}
			return nil
		})
}

// projectAt is the project stored at dir: by that very path, or else by its key,
// since a folder may be stored under more spellings than one.
func (m Model) projectAt(dir string) (project.Project, bool) {
	if p, ok := m.projectSpelled(dir); ok {
		return p, true
	}
	p, _, ok := m.places.index.Match(dir)
	return p, ok
}

func (m Model) projectSpelled(path string) (project.Project, bool) {
	i := slices.IndexFunc(m.catalog.Projects, func(p project.Project) bool { return p.Path == path })
	if i < 0 {
		return project.Project{}, false
	}
	return m.catalog.Projects[i], true
}

// refreshProjectCard has the card say its project as the projects have it now.
// One no longer there stays as it was last. A group chosen that has gone is chosen
// no more, and said to be, since to save it would make it again.
func (m *Model) refreshProjectCard() {
	if p, ok := m.projectSpelled(m.edit.project.Path); ok {
		m.edit.project = p
	}
	if _, there := groupIn(m.catalog, m.edit.group.name); m.edit.chose && m.edit.group.own && !there {
		m.edit.chose = false
		m.failures.add(FailureOf(m.edit.project.Path, groupUnsaved(m.edit.project, project.GroupGone(m.edit.group.name))))
	}
}

// addAlias stores name as an alias of the project, reporting whether it could be.
func (m *Model) addAlias(name string) bool {
	if err := m.storeAlias(name); err != nil {
		m.edit.note = cardNote{text: err.Error(), amiss: true}
		return false
	}
	m.edit.changed = true
	return true
}

// storeAlias points the alias name at the project, unless it already names
// another directory. Its error is the user's to read.
func (m *Model) storeAlias(name string) error {
	all, err := m.aliasEditor.Load()
	if err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	if path, held := all[name]; held && !m.namesFolder(path, m.edit.project.Path) {
		return fmt.Errorf("alias %s already names %s", name, m.shortDir(path))
	}
	if err := m.aliasEditor.SetAndSave(name, m.edit.project.Path, "tui"); err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	return nil
}

// removeAlias deletes the alias called name, reporting whether it is the project's
// no longer: one that has come to name another folder is kept, and isn't.
func (m *Model) removeAlias(name string) bool {
	folder := m.edit.project.Path
	elsewhere, err := m.aliasEditor.DeleteNaming(name, "tui", func(path string) bool { return m.namesFolder(path, folder) })
	if err != nil {
		m.faultEdit("couldn't remove alias "+name, err)
		return false
	}
	if elsewhere != "" {
		m.edit.note = cardNote{text: fmt.Sprintf("alias %s names %s now, so it was kept", name, m.shortDir(elsewhere)), amiss: true}
	}
	m.edit.changed = true
	return true
}

// namesFolder reports whether path, as an alias has it, is folder.
func (m Model) namesFolder(path, folder string) bool {
	named, ok := m.fullPath(path)
	return ok && m.keyOf(named) == m.keyOf(folder)
}

func clampInt(v, lo, hi int) int { return max(min(v, hi), lo) }
