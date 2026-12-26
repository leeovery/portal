package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

const codeDir = cardHome + "/code/"

// linking is harbour's card with the one that links another folder open over it.
func (s cardStage) linking(t *testing.T) Model {
	t.Helper()
	m := does(t, s.openHarbour(t), keyTab, keyEnter)
	if m.modal != modalLinkFolder {
		t.Fatalf("⏎ on + add opened modal %v", m.modal)
	}
	return m
}

func TestAFolderIsLinkedByItsPathTyped(t *testing.T) {
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want string
	}{
		"the path typed":            {entering("~/code/tessera"), codeDir + "tessera"},
		"one it may go on to":       {entering("~/code/te"), codeDir + "tessera"},
		"one moved to":              {append(letters("~/code/"), keyDown, keyDown, keyEnter), codeDir + "loom"},
		"from where Portal was run": {entering("../loom"), codeDir + "loom"},
	} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			m := does(t, s.linking(t), tt.keys[:len(tt.keys)-1]...)
			s.later()
			m = does(t, m, tt.keys[len(tt.keys)-1])
			if want := []string{"move " + tt.want + " from [] to [harbour]"}; !slices.Equal(s.store.changes(), want) {
				t.Errorf("stored %q, want %q", s.store.changes(), want)
			}
			if m.modal != modalEditGroup || !strings.Contains(drawn(m), "│ ~/"+strings.TrimPrefix(tt.want, cardHome+"/")) {
				t.Errorf("modal %v, want harbour's card with the folder on it:\n%s", m.modal, drawn(m))
			}
		})
	}
}

func TestNothingIsLinkedButAFolderThereIs(t *testing.T) {
	for text, want := range map[string]string{"": noPathTyped, "tessera": noPathTyped, "~/code/none": "No folder there"} {
		s := groupsStage()
		m := does(t, s.linking(t), entering(text)...)
		if m.modal != modalLinkFolder || len(s.store.changes()) != 0 || !strings.Contains(says(m), want) {
			t.Errorf("%q: modal %v, stored %q, want %q said:\n%s", text, m.modal, s.store.changes(), want, drawn(m))
		}
	}
}

// Enter before the disk has said what the path typed is links nothing in its place.
func TestAPathTheDiskHasYetToAnswerIsNotLinked(t *testing.T) {
	s := groupsStage()
	m := does(t, s.linking(t), letters("~/code/tesser")...)
	m, looks := pressKeys(m, press('a'))
	if m, _ = pressKeys(m, keyEnter); m.modal != modalLinkFolder || len(s.store.changes()) != 0 {
		t.Fatalf("enter went to modal %v, storing %q", m.modal, s.store.changes())
	}
	if m = does(t, settledAll(t, m, looks), keyEnter); len(s.store.changes()) != 1 {
		t.Errorf("once it answers enter stored %q, want tessera linked", s.store.changes())
	}
}

const movesOrchard = "⚠ ~/code/orchard is linked to orchard. ⏎ again moves it to harbour."

// stageOrchard is a stage whose orchard is linked to ~/code/orchard.
func stageOrchard() cardStage {
	s := groupsStage()
	s.store.catalog.Groups[2].Folders = []string{codeDir + "orchard"}
	s.folders.there = append(s.folders.there, codeDir+"orchard")
	return s
}

func TestAFolderLinkedToAnotherGroupMovesOnlyOnceItHasBeenSaid(t *testing.T) {
	s := stageOrchard()
	m := does(t, s.linking(t), entering("~/code/orchard")...)
	if m.modal != modalLinkFolder || len(s.store.changes()) != 0 || !strings.Contains(says(m), movesOrchard) {
		t.Fatalf("the first enter stored %q, the card saying:\n%s", s.store.changes(), drawn(m))
	}
	if m = does(t, m, keyEnter, keyEnter); len(s.store.changes()) != 0 || !strings.Contains(says(m), movesOrchard) {
		t.Errorf("one pressed twice over stored %q before it could be read", s.store.changes())
	}
	s.later()
	m = does(t, m, keyEnter)
	if want := []string{"move " + codeDir + "orchard from [orchard] to [harbour]"}; !slices.Equal(s.store.changes(), want) || m.modal != modalEditGroup {
		t.Errorf("the second stored %q, modal %v; want %q", s.store.changes(), m.modal, want)
	}
}

func TestWhatWasSaidOfAFoldersGroupIsSaidAgainOfAnother(t *testing.T) {
	for name, between := range map[string]func(*testing.T, cardStage, Model) Model{
		"another highlighted and back": func(t *testing.T, _ cardStage, m Model) Model {
			return does(t, m, press('x'), tea.KeyPressMsg{Code: tea.KeyBackspace})
		},
		"linked to a third meanwhile": func(t *testing.T, s cardStage, m Model) Model {
			s.store.catalog = s.store.catalog.FolderMoved(codeDir+"orchard", "orchard", "lumen", project.SpelledDirKey)
			return s.read(t, m)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := stageOrchard()
			m := does(t, s.linking(t), entering("~/code/orchard")...)
			s.later()
			m = between(t, s, m)
			s.later()
			if m = does(t, m, keyEnter); len(s.store.changes()) != 0 || !strings.Contains(says(m), "⏎ again moves it to harbour.") {
				t.Errorf("enter stored %q, the card:\n%s", s.store.changes(), drawn(m))
			}
		})
	}
}

// A folder may be linked by another spelling, which only the disk can tell.
func TestAFolderLinkedByAnotherSpellingIsSaidToBe(t *testing.T) {
	s := stageOrchard()
	s.folders.there = append(s.folders.there, codeDir+"current")
	deps := s.deps()
	deps.DirKey = func(dir string) string { return strings.Replace(dir, "/current", "/orchard", 1) }
	m := ingestLanding(t, s.model(t, deps), sessionsInGroups(), nil)
	updated, cmd := m.Update(m.readProjects())
	m = settledAll(t, updated.(Model), cmd)
	m.sessionList.moveTo(lineID{lineSession, "invoices"})
	m = does(t, m, before(entering("~/code/current"), keyG, press('e'), keyTab, keyEnter)...)
	if want := "⚠ ~/code/current is linked to orchard."; len(s.store.changes()) != 0 || !strings.Contains(says(m), want) {
		t.Errorf("stored %q, want %q said:\n%s", s.store.changes(), want, drawn(m))
	}
}

func TestAFolderLinkedToTheGroupAlreadySaysSo(t *testing.T) {
	s := groupsStage()
	m := does(t, s.linking(t), append(letters("~/code/harbour"), keyEnter, keyEnter)...)
	if m.modal != modalLinkFolder || len(s.store.changes()) != 0 || !strings.Contains(says(m), "~/code/harbour is linked to harbour already.") {
		t.Errorf("modal %v, stored %q:\n%s", m.modal, s.store.changes(), drawn(m))
	}
}

func TestAFolderIsChangedForAnother(t *testing.T) {
	s := harbourWith("a", "b")
	s.folders.there = append(s.folders.there, codeDir+"a", codeDir+"b", codeDir+"c")
	open := func(t *testing.T) Model { return does(t, s.openHarbour(t), keyTab, keyLeft, keyEnter) }

	m := open(t)
	if !strings.Contains(says(m), "Link a folder to harbour in place of ~/code/b") || m.link.input.Value() != "~/code/b" {
		t.Fatalf("the card is:\n%s", drawn(m))
	}
	if m = does(t, m, keyEnter); m.modal != modalEditGroup || len(s.store.changes()) != 0 {
		t.Errorf("left as it was it stored %q, modal %v", s.store.changes(), m.modal)
	}

	m = does(t, open(t), tea.KeyPressMsg{Code: tea.KeyBackspace}, press('c'), keyEnter)
	if want := []string{"put " + codeDir + "c from [] in place of " + codeDir + "b in harbour"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
	if view := drawn(m); !strings.Contains(view, "~/code/c") || strings.Contains(view, "~/code/b") {
		t.Errorf("the card is:\n%s", view)
	}
}

func TestNoFolderIsLinkedToAGroupGoneMeanwhile(t *testing.T) {
	s := groupsStage()
	m := does(t, s.linking(t), letters("~/code/tessera")...)
	s.store.catalog = s.store.catalog.GroupRenamed("harbour", "quay")
	m = does(t, s.read(t, m), keyEnter)
	if m.modal != modalEditGroup || len(s.store.changes()) != 0 || !strings.Contains(says(m), "harbour has gone") {
		t.Errorf("modal %v, stored %q:\n%s", m.modal, s.store.changes(), drawn(m))
	}
}

// diskGroups is a picker over a real projects.json and folders under a real home,
// quay among them, which current there is a symlink to.
func diskGroups(t *testing.T, now *time.Time, dirKey func(string) string) (m Model, store *project.Store, home string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"harbour/api", "quay", "pier"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, "quay"), filepath.Join(home, "current")); err != nil {
		t.Fatal(err)
	}
	store = project.NewStore(filepath.Join(t.TempDir(), "projects.json"))
	if _, err := store.Upsert(filepath.Join(home, "harbour/api"), "api", "internal"); err != nil {
		t.Fatal(err)
	}
	m = Build(Deps{
		Lister: fakeLister{}, ProjectStore: store, GroupEditor: store, Home: home, CWD: home, DirKey: dirKey,
		Folders: &fakeFolders{there: []string{home + "/harbour/api", home + "/quay", home + "/pier", home + "/current"}},
	})
	WithClock(func() time.Time { return *now })(&m)
	updated, cmd := ingestLanding(t, resizedTo(t, m, 108, 44), nil, nil).Update(m.readProjects())
	return settledAll(t, updated.(Model), cmd), store, home
}

func groupsIn(t *testing.T, store *project.Store) []project.Group {
	t.Helper()
	c, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c.Groups
}

// linkKeysOf are the keys that link path, from the + add slot.
func linkKeysOf(path string) []tea.KeyPressMsg { return before(entering(path), keyEnter) }

func TestTheGroupsAreEditedInTheFileItself(t *testing.T) {
	now := testNow
	m, store, home := diskGroups(t, &now, nil)
	m = does(t, m, before(entering("Harbour"), keyG, press('n'))...)
	m = does(t, m, slices.Concat(linkKeysOf("~/harbour"), linkKeysOf("~/pier"))...)
	if got, want := groupsIn(t, store), []project.Group{{Name: "Harbour", Folders: []string{home + "/harbour", home + "/pier"}}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the groups are %+v, want %+v\n%s", got, want, drawn(m))
	}

	m = does(t, m, keyLeft, keyLeft, press('x'), keyEsc, keyH)
	if got, want := groupsIn(t, store), []project.Group{{Name: "Harbour", Folders: []string{home + "/pier"}, Hidden: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the groups are %+v, want %+v\n%s", got, want, drawn(m))
	}
	if m = does(t, m, press('d'), press('y')); len(groupsIn(t, store)) != 0 || !strings.Contains(drawn(m), noGroupsMessage) {
		t.Errorf("deleted, the groups are %+v:\n%s", groupsIn(t, store), drawn(m))
	}
}

// What the card showed as it was asked is all that is done, so a folder linked
// elsewhere since is left where it is until that has been said.
func TestAFolderLinkedElsewhereSinceIsLeftThere(t *testing.T) {
	now := testNow
	m, store, home := diskGroups(t, &now, nil)
	m = does(t, m, before(entering("Harbour"), keyG, press('n'))...)
	if _, err := store.LinkFolder("acme", home+"/quay", "cli"); err != nil {
		t.Fatal(err)
	}
	m = does(t, m, linkKeysOf("~/current")...)
	if view := says(m); !strings.Contains(view, "couldn't link ~/current to Harbour:") || !strings.Contains(view, "is linked to acme now") {
		t.Fatalf("the card is:\n%s", drawn(m))
	}
	m = does(t, m, linkKeysOf("~/current")...)
	if view := says(m); !strings.Contains(view, "⚠ ~/current is linked to acme. ⏎ again moves it to Harbour.") {
		t.Fatalf("asked again the card is:\n%s", drawn(m))
	}
	now = now.Add(time.Second)
	m = does(t, m, keyEnter)
	if got, want := groupsIn(t, store), []project.Group{{Name: "acme"}, {Name: "Harbour", Folders: []string{home + "/quay"}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the groups are %+v, want %+v\n%s", got, want, drawn(m))
	}
}

// One folder by two spellings, before the disk has said so, is still linked after.
func TestAFolderChangedForItselfByAnotherSpellingStaysLinked(t *testing.T) {
	now := testNow
	m, store, home := diskGroups(t, &now, project.SpelledDirKey)
	m = does(t, m, before(entering("Harbour"), keyG, press('n'))...)
	m = does(t, m, linkKeysOf("~/quay")...)
	m = does(t, emptied(t, does(t, m, keyLeft, keyEnter)), entering("~/current")...)
	if m.modal != modalEditGroup {
		t.Fatalf("current wasn't linked:\n%s", drawn(m))
	}
	if got, want := groupsIn(t, store), []project.Group{{Name: "Harbour", Folders: []string{home + "/quay"}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the groups are %+v, want %+v\n%s", got, want, drawn(m))
	}
}

// replacingFolder is contested with harbour linked to ~/harbour and ~/quay, the
// card open to link another in place of ~/quay, its path typed.
func replacingFolder(t *testing.T, with string) *contested {
	c := contest(t)
	close(c.store.held)
	c.folders.(*fakeFolders).there = append(c.folders.(*fakeFolders).there, c.home+"/late")
	c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("harbour", c.home+"/quay", "cli"); return err })
	c.reads()
	c.press(keyG, keyDown, press('e'), keyTab, keyLeft, keyEnter)
	c.press(clearBox...)
	c.press(letters(with)...)
	return c
}

func TestAFolderIsPutInPlaceOfAnotherWholeOrNotAtAll(t *testing.T) {
	t.Run("one linked there already elsewhere", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := replacingFolder(t, "~/pier")
			c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("harbour", c.home+"/pier", "cli"); return err })
			c.press(keyEnter)
			c.want(project.Group{Name: "harbour", Folders: []string{"~/harbour", "~/pier"}})
		})
	})
	t.Run("in place of one moved elsewhere", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := replacingFolder(t, "~/pier")
			c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("acme", c.home+"/quay", "cli"); return err })
			c.press(keyEnter)
			c.want(harbourGroup, project.Group{Name: "acme", Folders: []string{"~/quay"}})
			c.says("couldn't put ~/pier in place of ~/quay: ")
			c.says("/quay is linked to acme now")
		})
	})
	// The two are one folder, which only the disk can tell, once it wakes.
	t.Run("the disk waking as it is stored", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := replacingFolder(t, "~/late")
			c.groupEditor = &wakingStore{heldStore: c.store, link: c.home + "/late", to: c.home + "/quay"}
			c.press(keyEnter)
			if got := c.groups()["harbour"].Folders; len(got) != 2 {
				c.Errorf("harbour is linked to %q, want ~/harbour and the other, by either name", got)
			}
		})
	})
}

// wakingStore is a store on a disk that has the symlink link to to only once
// something has been written.
type wakingStore struct {
	*heldStore
	link, to string
}

func (s *wakingStore) MoveFolder(folder, from, to, via string) (bool, error) {
	changed, err := s.heldStore.MoveFolder(folder, from, to, via)
	_ = os.Symlink(s.to, s.link)
	return changed, err
}

func (s *wakingStore) ReplaceFolder(was, folder, from, group, via string) (bool, error) {
	changed, err := s.heldStore.ReplaceFolder(was, folder, from, group, via)
	_ = os.Symlink(s.to, s.link)
	return changed, err
}

// What is in the box as the card opens is the folder there is, whatever its path
// would come to typed.
func TestAFolderLeftAsItIsIsNotChanged(t *testing.T) {
	for name, tt := range map[string]struct {
		folder string
		there  []string
	}{
		"one whose name ends in a space": {codeDir + "quay ", []string{codeDir + "quay ", codeDir + "quay"}},
		"one that isn't there":           {"/Volumes/away/quay", nil},
		"one with a newline in it":       {codeDir + "qu\nay", []string{codeDir + "qu ay"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := harbourWith()
			s.store.catalog.Groups[0].Folders = []string{tt.folder}
			s.folders.there = append(s.folders.there, tt.there...)
			m := does(t, s.openHarbour(t), keyTab, keyLeft, keyEnter, keyEnter)
			if m.modal != modalEditGroup || len(s.store.changes()) != 0 {
				t.Errorf("modal %v, stored %q; want harbour's card, and nothing", m.modal, s.store.changes())
			}
		})
	}
	for name, choose := range map[string]func(*testing.T, Model) Model{
		"moved to": func(t *testing.T, m Model) Model { return does(t, m, keyDown, keyEnter) },
		"tapped": func(t *testing.T, m Model) Model {
			m, cmd := tapAt(t, m, screenRowOf(t, m, "quay-2"))
			return settledAll(t, m, cmd)
		},
	} {
		t.Run("but one "+name+" is linked in its place", func(t *testing.T) {
			s := harbourWith("quay")
			s.folders.there = append(s.folders.there, codeDir+"quay", codeDir+"quay-2")
			m := does(t, s.openHarbour(t), keyTab, keyLeft, keyEnter)
			s.later()
			m = choose(t, m)
			if want := []string{"put " + codeDir + "quay-2 from [] in place of " + codeDir + "quay in harbour"}; m.modal != modalEditGroup || !slices.Equal(s.store.changes(), want) {
				t.Errorf("modal %v, stored %q; want %q", m.modal, s.store.changes(), want)
			}
		})
	}
}
