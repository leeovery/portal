package tui

import (
	"io"
	"maps"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leeovery/portal/internal/project"
)

type smProjectEditor struct {
	noGroupEdits
	renames   []smRename
	renameErr error
}

type smRename struct{ path, name, via string }

func (e *smProjectEditor) Rename(path, name, via string) error {
	if e.renameErr != nil {
		return e.renameErr
	}
	e.renames = append(e.renames, smRename{path, name, via})
	return nil
}

type smAliasEditor struct {
	aliases  map[string]string
	setCalls []smAliasSet
	deleted  []string
	// deletedVia is the surface that asked for each deleted.
	deletedVia []string
	loadErr    error
	setErr     error
	deleteErr  error
}

type smAliasSet struct{ name, path, via string }

type smProjectStore struct {
	projects []project.Project
}

func (s smProjectStore) Load() (project.Catalog, error) {
	return project.Catalog{Projects: s.projects}, nil
}
func (s smProjectStore) CleanStale() ([]project.Project, error) { return s.projects, nil }
func (s smProjectStore) Remove(_, _ string) error               { return nil }

func (e *smAliasEditor) Load() (map[string]string, error) {
	if e.loadErr != nil {
		return nil, e.loadErr
	}
	out := make(map[string]string, len(e.aliases))
	maps.Copy(out, e.aliases)
	return out, nil
}

func (e *smAliasEditor) SetAndSave(name, path, via string) error {
	if e.setErr != nil {
		return e.setErr
	}
	e.setCalls = append(e.setCalls, smAliasSet{name, path, via})
	if e.aliases == nil {
		e.aliases = map[string]string{}
	}
	e.aliases[name] = path
	return nil
}

func (e *smAliasEditor) DeleteNaming(name, via string, ours func(string) bool) (string, error) {
	if e.deleteErr != nil {
		return "", e.deleteErr
	}
	if path, ok := e.aliases[name]; ok && !ours(path) {
		return path, nil
	}
	e.deleted, e.deletedVia = append(e.deleted, name), append(e.deletedVia, via)
	delete(e.aliases, name)
	return "", nil
}

func smModel(t *testing.T, ed *smProjectEditor, al *smAliasEditor, aliases []string) Model {
	t.Helper()
	m := New(fakeLister{}, WithProjectStore(smProjectStore{}), WithProjectEditor(ed), WithAliasEditor(al))
	m.themeState = themeState{active: testDarkTheme(t)}
	p := project.Project{Path: "/p/one", Name: "proj"}
	m.setCatalog(project.Catalog{Projects: []project.Project{p}})
	m.modal, m.edit = modalEditProject, projectEdit{project: p, aliases: chipRow{values: aliases}}
	return m
}

func smKey(t *testing.T, m Model, msg tea.KeyPressMsg) Model {
	t.Helper()
	updated, _ := m.updateProjectCard(msg)
	return updated.(Model)
}

func smKeyCmd(t *testing.T, m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.updateProjectCard(msg)
	return updated.(Model), cmd
}

var (
	keyTab      = tea.KeyPressMsg{Code: tea.KeyTab}
	keyShiftTab = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	keyLeft     = tea.KeyPressMsg{Code: tea.KeyLeft}
	keyRight    = tea.KeyPressMsg{Code: tea.KeyRight}
	keyEnter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyEsc      = tea.KeyPressMsg{Code: tea.KeyEscape}
)

func runeKey(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeyExtended, Text: s}
}

func typeRunes(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = smKey(t, m, runeKey(string(r)))
	}
	return m
}

func TestSM_FieldKeysStepRoundTheFields(t *testing.T) {
	forward := []editField{editFieldAliases, editFieldGroup, editFieldName}
	back := []editField{editFieldGroup, editFieldAliases, editFieldName}
	for name, tc := range map[string]struct {
		key  tea.KeyPressMsg
		want []editField
	}{"tab": {keyTab, forward}, "down": {keyDown, forward}, "shift+tab": {keyShiftTab, back}, "up": {keyUp, back}} {
		t.Run(name, func(t *testing.T) {
			m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a", "b"})
			for i, want := range tc.want {
				m = smKey(t, m, tc.key)
				if m.edit.focus != want {
					t.Fatalf("after %d presses the field is %d, want %d", i+1, m.edit.focus, want)
				}
				if want == editFieldAliases && !m.focusedOnSlot() {
					t.Errorf("the aliases open on chip %d, want their + add slot", m.edit.aliases.at)
				}
			}
		})
	}
}

func TestSM_UpDownIgnoredInEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "ab")

	m = smKey(t, m, keyDown)
	m = smKey(t, m, keyUp)

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in (↑/↓ must not exit edit)", m.edit.typing.on)
	}
	if m.edit.focus != editFieldAliases {
		t.Errorf("editFocus = %d, want Aliases (↑/↓ must not move fields in edit)", m.edit.focus)
	}
	if m.edit.typing.input.Value() != "ab" {
		t.Errorf("editBuffer = %q, want %q (↑/↓ must not alter the buffer)", m.edit.typing.input.Value(), "ab")
	}
}

func TestSM_LeftRightMovesAcrossChipsAndAddSlot(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a", "b"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)

	m = smKey(t, m, keyLeft)
	if m.edit.aliases.at != 1 {
		t.Fatalf("after left from add slot, index = %d, want 1", m.edit.aliases.at)
	}
	m = smKey(t, m, keyLeft)
	if m.edit.aliases.at != 0 {
		t.Fatalf("after left, index = %d, want 0", m.edit.aliases.at)
	}
	m = smKey(t, m, keyLeft)
	if m.edit.aliases.at != 0 {
		t.Fatalf("left bounded at 0, index = %d", m.edit.aliases.at)
	}
	m = smKey(t, m, keyRight)
	if m.edit.aliases.at != 1 {
		t.Fatalf("after right, index = %d, want 1", m.edit.aliases.at)
	}
	m = smKey(t, m, keyRight)
	if m.edit.aliases.at != 2 {
		t.Fatalf("after right, index = %d, want 2 (add slot)", m.edit.aliases.at)
	}
	m = smKey(t, m, keyRight)
	if m.edit.aliases.at != 2 {
		t.Fatalf("right bounded at add slot, index = %d", m.edit.aliases.at)
	}
}

func TestSM_XDeletesFocusedAliasImmediately(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"a": "/p/one", "b": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"a", "b"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0

	m = smKey(t, m, runeKey("x"))

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"b"}) {
		t.Errorf("editAliases = %v, want [b]", m.edit.aliases.values)
	}
	if !reflect.DeepEqual(al.deleted, []string{"a"}) {
		t.Errorf("deleted aliases = %v, want [a]", al.deleted)
	}
}

func TestSM_XOnAddSlotIsNoOpInNavigate(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"work": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"work"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)

	m = smKey(t, m, runeKey("x"))

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"work"}) {
		t.Errorf("editAliases = %v, want [work] (x on add slot deletes nothing)", m.edit.aliases.values)
	}
	if len(al.deleted) != 0 {
		t.Errorf("deleted aliases = %v, want none", al.deleted)
	}
}

func TestSM_EnterOnNameEntersEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName

	m = smKey(t, m, keyEnter)

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in after Enter on Name", m.edit.typing.on)
	}
}

func TestSM_EOnNameEntersEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName

	m = smKey(t, m, runeKey("e"))

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in after e on Name", m.edit.typing.on)
	}
	if m.edit.typing.input.Value() != "proj" {
		t.Errorf("editBuffer = %q, want %q (seeded from the name)", m.edit.typing.input.Value(), "proj")
	}
}

func TestSM_EOnNameInEditModeIsLiteralChar(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName
	m = smKey(t, m, keyEnter)

	m = typeRunes(t, m, "e")

	if m.edit.typing.input.Value() != "proje" {
		t.Errorf("editBuffer = %q, want %q (e is a literal char while editing the name)", m.edit.typing.input.Value(), "proje")
	}
}

func TestSM_EnterOnChipEntersEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0

	m = smKey(t, m, keyEnter)

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in after Enter on chip", m.edit.typing.on)
	}
	if m.edit.typing.input.Value() != "a" {
		t.Errorf("editBuffer = %q, want %q (seeded from the chip)", m.edit.typing.input.Value(), "a")
	}
}

func TestSM_EOnChipEntersEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0

	m = smKey(t, m, runeKey("e"))

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in after e on chip", m.edit.typing.on)
	}
	if m.edit.typing.input.Value() != "a" {
		t.Errorf("editBuffer = %q, want %q", m.edit.typing.input.Value(), "a")
	}
}

func TestSM_EnterOnAddSlotSpawnsNewEmptyChipInEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)

	m = smKey(t, m, keyEnter)

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in", m.edit.typing.on)
	}
	if m.edit.typing.input.Value() != "" {
		t.Errorf("editBuffer = %q, want empty (brand-new chip)", m.edit.typing.input.Value())
	}
}

func TestSM_PlusOnAddSlotSpawnsNewEmptyChipInEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)

	m = smKey(t, m, runeKey("+"))

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in after + on add slot", m.edit.typing.on)
	}
}

func TestSM_LandingOnAddSlotIsNavigateOnly(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m = smKey(t, m, keyTab)
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not (landing on add slot must not auto-edit)", m.edit.typing.on)
	}

	m = smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyRight)
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not after right onto add slot", m.edit.typing.on)
	}
}

func TestSM_TypingEditsTheLiveValue(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)

	m = typeRunes(t, m, "abc")

	if m.edit.typing.input.Value() != "abc" {
		t.Errorf("editBuffer = %q, want %q", m.edit.typing.input.Value(), "abc")
	}
	if m.edit.typing.input.Position() != 3 {
		t.Errorf("editCursor = %d, want 3", m.edit.typing.input.Position())
	}
}

func TestSM_LeftRightMovesTextCursorInEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "abc")

	m = smKey(t, m, keyLeft)
	if m.edit.typing.input.Position() != 2 {
		t.Fatalf("after left, editCursor = %d, want 2", m.edit.typing.input.Position())
	}
	m = smKey(t, m, keyLeft)
	m = smKey(t, m, keyLeft)
	if m.edit.typing.input.Position() != 0 {
		t.Fatalf("after 3 lefts, editCursor = %d, want 0", m.edit.typing.input.Position())
	}
	m = smKey(t, m, keyLeft)
	if m.edit.typing.input.Position() != 0 {
		t.Fatalf("left bounded at 0, editCursor = %d", m.edit.typing.input.Position())
	}
	m = smKey(t, m, keyRight)
	if m.edit.typing.input.Position() != 1 {
		t.Fatalf("after right, editCursor = %d, want 1", m.edit.typing.input.Position())
	}
	m = typeRunes(t, m, "X")
	if m.edit.typing.input.Value() != "aXbc" {
		t.Errorf("editBuffer = %q, want %q (insert at cursor)", m.edit.typing.input.Value(), "aXbc")
	}
}

func TestSM_TabIsIgnoredInEditMode(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "ab")

	m = smKey(t, m, keyTab)
	m = smKey(t, m, keyShiftTab)

	if !m.edit.typing.on {
		t.Errorf("typing %v, want it typed in (Tab must not exit edit)", m.edit.typing.on)
	}
	if m.edit.focus != editFieldAliases {
		t.Errorf("editFocus = %d, want Aliases (Tab must not move fields in edit)", m.edit.focus)
	}
	if m.edit.typing.input.Value() != "ab" {
		t.Errorf("editBuffer = %q, want %q (Tab must not alter the buffer)", m.edit.typing.input.Value(), "ab")
	}
}

func TestSM_XInEditModeIsALiteralChar(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)

	m = typeRunes(t, m, "x")

	if m.edit.typing.input.Value() != "x" {
		t.Errorf("editBuffer = %q, want %q (x is a literal char in edit mode)", m.edit.typing.input.Value(), "x")
	}
}

func TestSM_CommitNamePersistsViaRename(t *testing.T) {
	ed := &smProjectEditor{}
	m := smModel(t, ed, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "X")

	m = smKey(t, m, keyEnter)

	if m.edit.typing.on {
		t.Errorf("typing %v, want it not after commit", m.edit.typing.on)
	}
	if m.edit.project.Name != "projX" {
		t.Errorf("editName = %q, want projX", m.edit.project.Name)
	}
	m.SeeThrough(io.Discard)
	wantRn := []smRename{{"/p/one", "projX", "tui"}}
	if !reflect.DeepEqual(ed.renames, wantRn) {
		t.Errorf("Rename calls = %v, want %v", ed.renames, wantRn)
	}
}

func TestSM_CommitNewAliasPersistsViaSetAndSave(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{}}
	m := smModel(t, &smProjectEditor{}, al, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "my")

	m, _ = smKeyCmd(t, m, keyEnter)

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"my"}) {
		t.Errorf("editAliases = %v, want [my]", m.edit.aliases.values)
	}
	wantSet := []smAliasSet{{"my", "/p/one", "tui"}}
	if !reflect.DeepEqual(al.setCalls, wantSet) {
		t.Errorf("SetAndSave calls = %v, want %v", al.setCalls, wantSet)
	}
}

func TestSM_NewAliasCollisionWithAnotherProjectIsSilentRevert(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"w": "/p/other"}}
	m := smModel(t, &smProjectEditor{}, al, nil)
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "w")

	m = smKey(t, m, keyEnter)

	if len(al.setCalls) != 0 {
		t.Errorf("SetAndSave calls = %v, want none (collision pre-check rejects)", al.setCalls)
	}
	if len(m.edit.aliases.values) != 0 {
		t.Errorf("editAliases = %v, want empty (collision chip dropped silently)", m.edit.aliases.values)
	}
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not (no blocking modal)", m.edit.typing.on)
	}
}

func TestSM_EditExistingAliasCommitsViaDeleteThenSet(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"a": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = smKey(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = typeRunes(t, m, "b")

	m = smKey(t, m, keyEnter)

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"b"}) {
		t.Errorf("editAliases = %v, want [b]", m.edit.aliases.values)
	}
	if !reflect.DeepEqual(al.deleted, []string{"a"}) {
		t.Errorf("deleted aliases = %v, want [a]", al.deleted)
	}
	wantSet := []smAliasSet{{"b", "/p/one", "tui"}}
	if !reflect.DeepEqual(al.setCalls, wantSet) {
		t.Errorf("SetAndSave calls = %v, want %v", al.setCalls, wantSet)
	}
}

func TestSM_ExistingChipCommittedEmptyIsDeleted(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"a": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = smKey(t, m, runeKey("x"))
	m = smKey(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = smKey(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})

	m = smKey(t, m, keyEnter)

	if len(m.edit.aliases.values) != 0 {
		t.Errorf("editAliases = %v, want empty (empty-on-commit = delete)", m.edit.aliases.values)
	}
	if !reflect.DeepEqual(al.deleted, []string{"a"}) {
		t.Errorf("deleted aliases = %v, want [a]", al.deleted)
	}
}

func TestSM_EmptyNameCommitRevertsToPrior(t *testing.T) {
	ed := &smProjectEditor{}
	m := smModel(t, ed, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName
	m = smKey(t, m, keyEnter)
	for range "proj" {
		m = smKey(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}

	m = smKey(t, m, keyEnter)

	if m.edit.project.Name != "proj" {
		t.Errorf("editName = %q, want proj (empty Name reverts to prior)", m.edit.project.Name)
	}
	if len(ed.renames) != 0 {
		t.Errorf("Rename calls = %v, want none (empty Name does not persist)", ed.renames)
	}
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not (no blocking error)", m.edit.typing.on)
	}
}

func TestSM_DuplicateChipCommitIsSilentNoOp(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"work": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"work"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "work")

	m = smKey(t, m, keyEnter)

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"work"}) {
		t.Errorf("editAliases = %v, want [work] (duplicate dedupes, nothing added)", m.edit.aliases.values)
	}
	if len(al.setCalls) != 0 {
		t.Errorf("SetAndSave calls = %v, want none (duplicate is a no-op)", al.setCalls)
	}
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not", m.edit.typing.on)
	}
}

func TestSM_NewEmptyChipVanishesOnEsc(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = len(m.edit.aliases.values)
	m = smKey(t, m, keyEnter)

	m = smKey(t, m, keyEsc)

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"a"}) {
		t.Errorf("editAliases = %v, want [a] (brand-new empty chip vanishes on Esc)", m.edit.aliases.values)
	}
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not after Esc", m.edit.typing.on)
	}
	if m.modal != modalEditProject {
		t.Errorf("modal = %v, want modalEditProject (Esc in edit must not close)", m.modal)
	}
}

func TestSM_EscOnExistingChipDiscardsEditKeepsPriorValue(t *testing.T) {
	al := &smAliasEditor{aliases: map[string]string{"a": "/p/one"}}
	m := smModel(t, &smProjectEditor{}, al, []string{"a"})
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "ZZ")

	m = smKey(t, m, keyEsc)

	if !reflect.DeepEqual(m.edit.aliases.values, []string{"a"}) {
		t.Errorf("editAliases = %v, want [a] (existing chip keeps its prior value)", m.edit.aliases.values)
	}
	if len(al.setCalls) != 0 || len(al.deleted) != 0 {
		t.Errorf("no persistence expected on discard; set=%v deleted=%v", al.setCalls, al.deleted)
	}
	if m.edit.typing.on {
		t.Errorf("typing %v, want it not after Esc-discard", m.edit.typing.on)
	}
}

func TestSM_EscInNavigateClosesWithoutDiscardingSavedWork(t *testing.T) {
	al := &smAliasEditor{}
	m := smModel(t, &smProjectEditor{}, al, nil)
	m.projectStore = smProjectStore{projects: []project.Project{{Path: "/p/one", Name: "proj"}}}
	m.edit.focus = editFieldAliases
	m.edit.aliases.at = 0
	m = smKey(t, m, keyEnter)
	m = typeRunes(t, m, "work")
	m = smKey(t, m, keyEnter)

	m, cmd := smKeyCmd(t, m, keyEsc)

	if m.modal != modalNone {
		t.Errorf("modal = %v, want modalNone (Esc in navigate closes)", m.modal)
	}
	if len(al.setCalls) != 1 {
		t.Errorf("SetAndSave calls = %d, want 1 (saved work must survive the close)", len(al.setCalls))
	}
	if cmd == nil {
		t.Errorf("Esc-close after a live edit should refresh projects (non-nil cmd)")
	}
}

func TestSM_EscInNavigateWithNoChangesClosesWithoutRefresh(t *testing.T) {
	m := smModel(t, &smProjectEditor{}, &smAliasEditor{}, nil)
	m.edit.focus = editFieldName

	m, cmd := smKeyCmd(t, m, keyEsc)

	if m.modal != modalNone {
		t.Errorf("modal = %v, want modalNone", m.modal)
	}
	if cmd != nil {
		t.Errorf("Esc-close with no edits should not refresh (nil cmd), got non-nil")
	}
}
