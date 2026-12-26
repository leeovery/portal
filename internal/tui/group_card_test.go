package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// letters are the keys that type text, and entering those and Enter.
func letters(text string) []tea.KeyPressMsg {
	var keys []tea.KeyPressMsg
	for _, r := range text {
		keys = append(keys, press(r))
	}
	return keys
}

func entering(text string) []tea.KeyPressMsg { return append(letters(text), keyEnter) }

// before is keys after first.
func before(keys []tea.KeyPressMsg, first ...tea.KeyPressMsg) []tea.KeyPressMsg {
	return slices.Concat(first, keys)
}

// does presses keys one at a time, all each leads to having come back before the
// next.
func does(t *testing.T, m Model, keys ...tea.KeyPressMsg) Model {
	t.Helper()
	for _, key := range keys {
		var cmd tea.Cmd
		m, cmd = pressKeys(m, key)
		m = settledAll(t, m, cmd)
	}
	return m
}

func says(m Model) string { return strings.Join(cardRows(m), " ") }

// openHarbour is the picker with harbour's card open over the groups card.
func (s cardStage) openHarbour(t *testing.T) Model {
	t.Helper()
	m, _ := pressKeys(s.openGroups(t, "invoices"), press('e'))
	if m.modal != modalEditGroup || !strings.Contains(drawn(m), "Edit group harbour") {
		t.Fatalf("e opened modal %v, want harbour's card:\n%s", m.modal, drawn(m))
	}
	return m
}

func TestAGroupIsNamedThenItsCardOpensForItsFolders(t *testing.T) {
	s := groupsStage()
	m := does(t, s.openGroups(t, "invoices"), press('n'))
	if view := says(m); !strings.Contains(view, newGroupTitle) || strings.Contains(view, groupLabelFolder) {
		t.Fatalf("n opens:\n%s", drawn(m))
	}
	m, make := pressKeys(m, entering(" Acme & Co")...)
	if got := heavyBoxes(drawn(m)); !strings.Contains(says(m), "Edit group Acme & Co") || !slices.Equal(got, []string{editAddSlot}) {
		t.Errorf("made, the keys are for %q in:\n%s", got, drawn(m))
	}
	m = settledAll(t, m, make)
	if want := []string{"add Acme & Co"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
	if m = does(t, m, keyEsc); !strings.HasPrefix(onRow(t, m), "Acme & Co") {
		t.Errorf("closed, the highlight is on %q, want the new group", onRow(t, m))
	}
}

func TestNoGroupIsMadeOfNothing(t *testing.T) {
	for name, keys := range map[string][]tea.KeyPressMsg{
		"esc": append(letters("acme"), keyEsc), "enter with nothing typed": {keyEnter}, "enter with a space": entering("  "),
	} {
		s := groupsStage()
		m := does(t, s.openGroups(t, "invoices"), append([]tea.KeyPressMsg{press('n')}, keys...)...)
		if m.modal != modalGroups || len(s.store.changes()) != 0 || !strings.HasPrefix(onRow(t, m), "harbour") {
			t.Errorf("%s: modal %v, stored %q, on %q; want the groups card as it was", name, m.modal, s.store.changes(), onRow(t, m))
		}
	}
}

// A name that is refused stays in its box to be mended.
func TestANameAnotherGroupHasIsRefused(t *testing.T) {
	for name, tt := range map[string]struct {
		open func(*testing.T, cardStage) Model
		text string
		says string
	}{
		"making one":                 {func(t *testing.T, s cardStage) Model { return does(t, s.openGroups(t, "invoices"), press('n')) }, "ORCHARD", "there is a group called orchard already"},
		"making one, of a hidden":    {func(t *testing.T, s cardStage) Model { return does(t, s.openGroups(t, "invoices"), press('n')) }, "Lumen ", "there is a group called lumen already"},
		"making one no group can be": {func(t *testing.T, s cardStage) Model { return does(t, s.openGroups(t, "invoices"), press('n')) }, "a\u202eb", "group name refused"},
		"renaming one":               {func(t *testing.T, s cardStage) Model { return emptied(t, does(t, s.openHarbour(t), keyEnter)) }, "Orchard", "there is a group called orchard already"},
	} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			m := does(t, tt.open(t, s), letters(tt.text)...)
			m = does(t, m, keyEnter)
			if view := says(m); !strings.Contains(view, "⚠ "+tt.says) || !strings.Contains(view, strings.TrimSpace(tt.text)) || !m.group.typing.on {
				t.Errorf("the card is:\n%s", drawn(m))
			}
			if len(s.store.changes()) != 0 {
				t.Errorf("stored %q, want nothing", s.store.changes())
			}
		})
	}
}

// emptied is m with what is typed in the box deleted.
func emptied(t *testing.T, m Model) Model {
	t.Helper()
	return does(t, m, slices.Repeat([]tea.KeyPressMsg{{Code: tea.KeyBackspace}}, 20)...)
}

func TestAGroupIsRenamed(t *testing.T) {
	s := groupsStage()
	m := emptied(t, does(t, s.openHarbour(t), keyEnter))
	m, rename := pressKeys(m, entering("Harbour")...)
	if !strings.Contains(says(m), "Edit group Harbour") {
		t.Errorf("before it is stored the card is:\n%s", drawn(m))
	}
	m = settledAll(t, m, rename)
	m = does(t, m, before(entering("side"), keyEnter)...)
	if want := []string{"call harbour Harbour", "call Harbour Harbourside"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
	if got := onRow(t, does(t, m, keyEsc)); got != "Harbourside ~/code/harbour 2 projects ? 1 … 2" {
		t.Errorf("its row is %q, want its folders, projects and sessions with it", got)
	}
}

// A card of a group renamed here is that group's all through its storing.
func TestACardFollowsItsGroupsNewName(t *testing.T) {
	const gone = "has gone"
	renamed := before(entering("2"), keyEnter)

	t.Run("one that can't be stored goes back", func(t *testing.T) {
		s := groupsStage()
		m := s.openHarbour(t)
		s.store.err = errors.New("disk full")
		m = does(t, m, renamed...)
		if view := says(m); !strings.Contains(view, "Edit group harbour ") || !strings.Contains(view, "couldn't rename harbour: disk full") || strings.Contains(view, gone) {
			t.Fatalf("the card is:\n%s", drawn(m))
		}
		s.store.err = nil
		does(t, m, renamed...)
		if got := s.store.changes(); got[len(got)-1] != "call harbour harbour2" {
			t.Errorf("then stored %q, want harbour called harbour2", got)
		}
	})

	t.Run("two stored one after another", func(t *testing.T) {
		s := groupsStage()
		s.store.held = make(chan struct{})
		m := s.openHarbour(t)
		m, first := pressKeys(m, renamed...)
		m, second := pressKeys(m, renamed...)
		close(s.store.held)
		m = settledAll(t, m, second, first)
		if view := says(m); !strings.Contains(view, "Edit group harbour22") || strings.Contains(view, gone) || strings.Contains(view, "⚠") {
			t.Errorf("the card is:\n%s", drawn(m))
		}
	})

	t.Run("as the read after it comes in", func(t *testing.T) {
		s := groupsStage()
		m, rename := pressKeys(s.openHarbour(t), renamed...)
		m = settledAll(t, m, rename)
		if m.group.gone != "" || m.group.name != "harbour2" || len(m.saves) != 0 {
			t.Errorf("stored, the card is of %q, saying %q, with %d saves to come", m.group.name, m.group.gone, len(m.saves))
		}
	})
}

func TestAGroupGoneElsewhereIsSaidOnItsCardWhichChangesNothing(t *testing.T) {
	const said = "⚠ harbour has gone, so nothing here can be changed."
	for name, elsewhere := range map[string]func(project.Catalog) project.Catalog{
		"deleted": func(c project.Catalog) project.Catalog { return c.GroupDeleted("harbour") },
		"renamed": func(c project.Catalog) project.Catalog { return c.GroupRenamed("harbour", "quay") },
	} {
		for doing, keys := range map[string][]tea.KeyPressMsg{"at rest": nil, "typing its name": before(letters("x"), keyEnter)} {
			t.Run(name+", "+doing, func(t *testing.T) {
				s := groupsStage()
				m := does(t, s.openHarbour(t), keys...)
				s.store.catalog = elsewhere(s.store.catalog)
				m = s.read(t, m)
				m = does(t, m, keyEnter, press('x'), keyTab, keyEnter, press('x'))
				if m.modal != modalEditGroup || !strings.Contains(says(m), said) || len(s.store.changes()) != 0 {
					t.Errorf("modal %v, stored %q:\n%s", m.modal, s.store.changes(), drawn(m))
				}
				m = does(t, m, keyEsc)
				if got := onRow(t, m); m.modal != modalGroups || strings.HasPrefix(got, "harbour") {
					t.Errorf("esc went to modal %v, on %q", m.modal, got)
				}
			})
		}
	}
}

// Another group made under the name of the one that went isn't it.
func TestACardOfAGroupThatWentIsOfNoOther(t *testing.T) {
	s := groupsStage()
	m := s.openHarbour(t)
	s.store.catalog = s.store.catalog.GroupDeleted("harbour")
	m = s.read(t, m)
	s.store.catalog = s.store.catalog.GroupAdded("harbour")
	m = does(t, s.read(t, m), keyTab, keyEnter, press('x'))
	if m.modal != modalEditGroup || !strings.Contains(says(m), "harbour has gone") || !strings.Contains(says(m), "~/code/harbour") {
		t.Errorf("modal %v:\n%s", m.modal, drawn(m))
	}
}

func TestAGroupThatCouldntBeMadeSaysWhy(t *testing.T) {
	s := groupsStage()
	m := s.openGroups(t, "invoices")
	s.store.err = errors.New("disk full")
	m = does(t, m, before(entering("acme"), press('n'))...)
	if view := says(m); !strings.Contains(view, "couldn't make acme: disk full") {
		t.Errorf("the card is:\n%s", drawn(m))
	}
	if m = does(t, m, keyEnter); m.modal != modalEditGroup {
		t.Errorf("enter opened modal %v for a group there isn't", m.modal)
	}
}

// harbourWith is a stage whose harbour, which api is set in, is linked to folders
// under ~/code.
func harbourWith(folders ...string) cardStage {
	s := groupsStage()
	s.store.catalog.Projects[0].Group = "harbour"
	s.store.catalog.Groups[0].Folders = nil
	for _, folder := range folders {
		s.store.catalog.Groups[0].Folders = append(s.store.catalog.Groups[0].Folders, cardHome+"/code/"+folder)
	}
	return s
}

func TestAFolderIsUnlinkedAndTheKeysGoToTheNext(t *testing.T) {
	s := harbourWith("a", "b", "c")
	m := does(t, s.openHarbour(t), keyTab, keyLeft, keyLeft)
	if got := heavyBoxes(drawn(m)); !slices.Equal(got, []string{"~/code/b"}) {
		t.Fatalf("the keys are for %q, want b", got)
	}
	m, unlink := pressKeys(m, press('x'))
	if got := heavyBoxes(drawn(m)); !slices.Equal(got, []string{"~/code/c"}) || strings.Contains(drawn(m), "~/code/b") {
		t.Errorf("unlinked, the keys are for %q, want c, and b gone:\n%s", got, drawn(m))
	}
	settledAll(t, m, unlink)
	if want := []string{"move /home/user/code/b from [harbour] to []"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
}

// x on its way to a folder that goes as it is pressed unlinks no other.
func TestAFolderUnlinkedElsewhereLeavesTheKeysForNoOther(t *testing.T) {
	s := harbourWith("a", "b", "c")
	m := does(t, s.openHarbour(t), keyTab, keyLeft, keyLeft)
	s.store.catalog = s.store.catalog.FolderMoved(cardHome+"/code/b", "harbour", "", project.SpelledDirKey)
	m = s.read(t, m)
	if m = does(t, m, press('x')); len(s.store.changes()) != 0 || !slices.Equal(heavyBoxes(drawn(m)), []string{editAddSlot}) {
		t.Errorf("x stored %q, the keys now for %q", s.store.changes(), heavyBoxes(drawn(m)))
	}
}

func TestTheGroupCardSaysWhatItsFoldersDo(t *testing.T) {
	for want, folders := range map[string][]string{
		"Link a folder, and any project in it is in harbour, now or later.": nil,
		"Any project in this folder is in harbour, now or later.":           {"a"},
		"Any project in these folders is in harbour, now or later.":         {"a", "b"},
	} {
		if view := says(harbourWith(folders...).openHarbour(t)); !strings.Contains(strings.Join(strings.Fields(view), " "), want[:40]) {
			t.Errorf("with %q it says %q, want %q", folders, view, want)
		}
	}
}

func TestTheGroupCardScrollsToTheFolderTheKeysAreFor(t *testing.T) {
	var folders []string
	for i := range 40 {
		folders = append(folders, "clients/wharf-"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	m := does(t, resizedTo(t, harbourWith(folders...).openHarbour(t), 73, 20), keyTab)
	for i, folder := range slices.Backward(folders) {
		m, _ = pressKeys(m, keyLeft)
		if got := heavyBoxes(drawn(m)); !slices.Equal(got, []string{"~/code/" + folder}) {
			t.Fatalf("%d along, the keys are for %q out of view of:\n%s", i, got, drawn(m))
		}
		if problem := borderProblem(drawn(m), 20); problem != "" {
			t.Fatalf("%s:\n%s", problem, drawn(m))
		}
	}
}
