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
	aliases []string
	// aliasAt is the alias the keys are for, one past the last being the + add
	// slot.
	aliasAt int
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
		if stored, known := m.projectAt(dir); known {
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
	m.edit = projectEdit{project: p}
	m.openCard(modalEditProject)

	all, err := m.aliasEditor.Load()
	if err != nil {
		m.faultEdit("couldn't read the aliases", err)
		return m, nil
	}
	maps.DeleteFunc(all, func(_, path string) bool { return !m.namesFolder(path, p.Path) })
	m.edit.aliases = slices.Sorted(maps.Keys(all))
	return m, nil
}

// closeProjectCard goes back to what the card was opened over. Its changes are
// on disk already, so the projects are only read again.
func (m Model) closeProjectCard() (tea.Model, tea.Cmd) {
	cmds := []tea.Cmd{m.saveGroupChosen()}
	if m.edit.changed {
		cmds = append(cmds, m.loadProjects())
	}
	m.edit = projectEdit{}
	return m, tea.Batch(append(cmds, m.closeCard())...)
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
		m.removeAlias(m.edit.aliasAt)
	case isRuneKey(pressed, "f") && m.edit.focus == editFieldGroup:
		cmd := m.useFolderGroup()
		return m, cmd
	case isRuneKey(pressed, "d"):
		return m.askRemoveProject(m.edit.project, true)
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
		cmd := m.saveGroupChosen()
		return m, cmd
	}
	m.typeInElement()
	return m, nil
}

func (m *Model) typeInElement() {
	value := ""
	switch {
	case m.edit.focus == editFieldName:
		value = m.edit.project.Name
	case m.focusedOnChip():
		value = m.edit.aliases[m.edit.aliasAt]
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
		m.commitAlias(value)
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
	return m.saveProjects(saving(was.Name+"'s new name"),
		func(c project.Catalog, _ func(string) string) project.Catalog { return c.Renamed(was.Path, value) },
		func() error {
			if err := editor.Rename(was.Path, value, "cli"); err != nil {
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
	p, _, ok := m.projectIndex.Match(dir)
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
// One no longer there stays as it was last.
func (m *Model) refreshProjectCard() {
	if p, ok := m.projectSpelled(m.edit.project.Path); ok {
		m.edit.project = p
	}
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
	if path, held := all[name]; held && !m.namesFolder(path, m.edit.project.Path) {
		return fmt.Errorf("alias %s already names %s", name, m.shortDir(path))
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

// removeAlias deletes the alias at idx from the store and the card. One the store
// can't delete keeps its chip. One that has come to name another folder loses it
// alone, since it is no longer the project's.
func (m *Model) removeAlias(idx int) bool {
	name, folder := m.edit.aliases[idx], m.edit.project.Path
	elsewhere, err := m.aliasEditor.DeleteNaming(name, "cli", func(path string) bool { return m.namesFolder(path, folder) })
	if err != nil {
		m.faultEdit("couldn't remove alias "+name, err)
		return false
	}
	if elsewhere != "" {
		m.edit.note = cardNote{text: fmt.Sprintf("alias %s names %s now, so it was kept", name, m.shortDir(elsewhere)), amiss: true}
	}
	m.edit.aliases = slices.Delete(slices.Clone(m.edit.aliases), idx, idx+1)
	m.edit.changed = true
	return true
}

// namesFolder reports whether path, as an alias has it, is folder.
func (m Model) namesFolder(path, folder string) bool {
	named, ok := m.fullPath(path)
	return ok && m.keyOf(named) == m.keyOf(folder)
}

func clampInt(v, lo, hi int) int { return max(min(v, hi), lo) }
