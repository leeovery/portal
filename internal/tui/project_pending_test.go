package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// heldCard is the card of the project called name, over a store whose writes wait
// for release.
func heldCard(t *testing.T, name string) (m Model, store *memoryProjects, release func(Model, ...tea.Cmd) Model) {
	t.Helper()
	store = &memoryProjects{catalog: groupedCatalog(), held: make(chan struct{})}
	return cardOn(t, store, name), store, func(m Model, cmds ...tea.Cmd) Model {
		close(store.held)
		return settledAll(t, m, cmds...)
	}
}

func TestACardOpenedAgainWhileItsSaveWaitsHasWhatIsBeingSaved(t *testing.T) {
	const api = "/code/harbour/api"

	t.Run("a group chosen, then its folder's", func(t *testing.T) {
		m, store, release := heldCard(t, "api")
		m, first := pressKeys(m, keyTab, keyTab, keyRight, keyEsc)
		m, _ = pressKeys(m, press('e'), keyTab, keyTab)
		if got := m.editedGroup(); got != (groupChoice{name: "orchard", own: true}) {
			t.Errorf("opened again the card has %+v, want orchard", got)
		}
		m, second := pressKeys(m, press('f'))
		m, _ = pressKeys(m, keyEsc)
		release(m, first, second)
		if want := []string{"set " + api + " orchard", "clear " + api}; !slices.Equal(store.asked, want) {
			t.Errorf("stored %q, want %q", store.asked, want)
		}
	})

	t.Run("a name, its box opened and left as it was", func(t *testing.T) {
		m, store, release := heldCard(t, "api")
		m, first := pressKeys(m, keyEnter, press('2'), keyEnter)
		m, _ = pressKeys(m, keyEsc, press('e'))
		if !strings.Contains(drawn(m), "Edit project api2") {
			t.Errorf("opened again the card isn't api2's:\n%s", drawn(m))
		}
		m, _ = pressKeys(m, keyEnter)
		m = release(m, first)
		m, again := pressKeys(m, keyEnter)
		settledAll(t, m, again)
		if want := []string{"rename " + api + " api2"}; !slices.Equal(store.asked, want) {
			t.Errorf("stored %q, want %q", store.asked, want)
		}
	})

	t.Run("one that then fails, what is stored", func(t *testing.T) {
		m, store, release := heldCard(t, "api")
		store.err = errDisk
		m, first := pressKeys(m, keyEnter, press('2'), keyEnter, keyTab, keyTab)
		m, second := pressKeys(m, keyRight, keyEsc)
		m, _ = pressKeys(m, press('e'))
		m = release(m, first, second)
		if view := drawn(m); !strings.Contains(view, "Edit project api ") || m.editedGroup() != (groupChoice{name: "harbour"}) {
			t.Errorf("the card has %+v, want api in its folder's group again:\n%s", m.editedGroup(), view)
		}
	})
}

// The first of two changes to be heard of may be the last made.
func TestSavesHeardOfOutOfOrderEndAsTheLastHasIt(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog(), held: make(chan struct{})}
	m := cardOn(t, store, "api")
	m, first := pressKeys(m, keyEnter, press('2'), keyEnter)
	m, second := pressKeys(m, keyEnter, press('3'), keyEnter)
	close(store.held)
	m = settledAll(t, m, second)
	if view := drawn(m); !strings.Contains(view, "Edit project api23 ") {
		t.Errorf("once the last is heard of the card isn't api23's:\n%s", view)
	}
	if m = settledAll(t, m, first); !strings.Contains(drawn(m), "Edit project api23 ") || len(m.saves) != 0 {
		t.Errorf("with both heard of, %d saves wait and the card is:\n%s", len(m.saves), drawn(m))
	}
}

func TestABoxLeftAsItOpenedChangesNothing(t *testing.T) {
	t.Run("a name another Portal has changed since", func(t *testing.T) {
		store := &memoryProjects{catalog: groupedCatalog()}
		m := cardOn(t, store, "api")
		m, _ = pressKeys(m, keyEnter)
		store.catalog.Projects[1].Name = "apis"
		updated, _ := m.Update(m.readProjects())
		m, cmd := pressKeys(updated.(Model), keyEnter)
		settledAll(t, m, cmd)
		if len(store.asked) != 0 {
			t.Errorf("stored %q, want apis left alone", store.asked)
		}
	})

	t.Run("an alias", func(t *testing.T) {
		aliases := &smAliasEditor{aliases: map[string]string{"a": "/code/harbour/api"}}
		m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "api", WithAliasEditor(aliases))
		m, _ = pressKeys(m, keyTab, keyLeft, keyEnter)
		aliases.aliases["a"] = "/code/loom"
		m, _ = pressKeys(m, keyEnter)
		if len(aliases.setCalls)+len(aliases.deleted) != 0 || m.edit.note.text != "" {
			t.Errorf("set %v, deleted %v, saying %q; want nothing", aliases.setCalls, aliases.deleted, m.edit.note.text)
		}
	})
}

// One folder stored under two spellings is two projects to the file, and the card
// is of the one highlighted.
func TestTheCardOpenedIsOfTheVeryRowHighlighted(t *testing.T) {
	s := newCardStage()
	s.store.catalog.Projects = append(s.store.catalog.Projects, project.Project{Path: "/disk/loom", Name: "loom-too"})
	deps := s.deps()
	deps.DirKey = func(dir string) string { return strings.Replace(dir, "/disk/", "/home/user/code/", 1) }
	m := s.model(t, deps)
	m = ingestLanding(t, m, nil, nil)
	updated, cmd := m.Update(m.readProjects())
	m = settledAll(t, updated.(Model), cmd)
	m, cmd = pressKeys(m, press('n'))
	m = typeInCard(t, settledAll(t, m, cmd), "loom")
	m, _ = pressKeys(m, keyTab)
	if m.edit.project.Path != "/home/user/code/loom" {
		t.Fatalf("⇥ on ~/code/loom opened the card of %s", m.edit.project.Path)
	}
	m, save := pressKeys(m, keyEnter, press('2'), keyEnter)
	m = settledAll(t, m, save)
	if want := []string{"rename /home/user/code/loom loom2"}; !slices.Equal(s.store.asked, want) || m.edit.project.Path != "/home/user/code/loom" {
		t.Errorf("stored %q, the card then of %s; want %q, of the same", s.store.asked, m.edit.project.Path, want)
	}
}

func hidingList(t *testing.T) (Model, *memoryProjects) {
	t.Helper()
	store := &memoryProjects{catalog: orderedCatalog(), held: make(chan struct{})}
	m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), store.catalog)
	m.groupEditor, m.projectStore = store, store
	m.sessionList.moveTo(lineID{lineSession, "chart"})
	return m, store
}

func TestAGroupIsHiddenAtOnceAndThoughThePickerIsQuit(t *testing.T) {
	m, store := hidingList(t)
	m, _ = pressKeys(m, keyH)
	if got := itemsOf(m.sessionList.Items()); !strings.Contains(got, "[Lumen 2 hidden]") {
		t.Errorf("the list holds %q before the hide is stored, want Lumen hidden", got)
	}
	m, _ = pressKeys(m, press('q'))
	close(store.held)
	if failed, _ := m.SeeThrough(&strings.Builder{}); len(failed) != 0 || !slices.Equal(store.asked, []string{"hide Lumen"}) {
		t.Errorf("stored %q, failing %v; want Lumen hidden", store.asked, failed)
	}
}

func TestAGroupThatCouldntBeHiddenComesBack(t *testing.T) {
	m, store := hidingList(t)
	store.err = errDisk
	m, cmd := pressKeys(m, keyH)
	close(store.held)
	m = settledAll(t, m, cmd)
	if got := itemsOf(m.sessionList.Items()); got != wholeByGroup || !strings.Contains(drawn(m), "couldn't hide Lumen: "+errDisk.Error()) {
		t.Errorf("the list holds %q, want Lumen back, and why:\n%s", got, drawn(m))
	}
}

func TestGroupsThatCouldntBeShownStayHiddenAndSayWhy(t *testing.T) {
	store := &memoryProjects{catalog: orderedCatalog("Lumen"), err: errDisk}
	m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), store.catalog)
	m.groupEditor, m.projectStore = store, store
	m, _ = pressKeys(m, keyG)
	m.groups.list.at = everyGroupKey
	m, cmd := pressKeys(m, keyH)
	m = settledAll(t, m, cmd)
	if got := itemsOf(m.sessionList.Items()); !strings.Contains(got, "[Lumen 2 hidden]") || !strings.Contains(drawn(m), "couldn't show every group: "+errDisk.Error()) {
		t.Errorf("the list holds %q, want Lumen hidden still, and why:\n%s", got, drawn(m))
	}
}

// One looked in is open yet as it goes back, and its own fold is as it was.
func TestAHiddenGroupThatCouldntBeShownGoesBackAsItWas(t *testing.T) {
	for name, opened := range map[string]bool{"folded": false, "open": true} {
		t.Run(name, func(t *testing.T) {
			store, keeper := &memoryProjects{catalog: orderedCatalog("Lumen"), err: errDisk}, &foldKeeper{}
			m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), store.catalog)
			m.groupEditor, m.projectStore, m.foldPersister = store, store, keeper
			m.folds = m.folds.with(groupLine("lumen"), true)
			m.setFolded(groupLine("lumen"), !opened)
			m.highlight(groupLine("lumen"))
			was := itemsOf(m.sessionList.Items())
			m, cmd := pressKeys(m, keyH)
			m = settledAll(t, m, cmd)
			if got := itemsOf(m.sessionList.Items()); got != was || !strings.Contains(drawn(m), "couldn't show Lumen: "+errDisk.Error()) {
				t.Errorf("the list holds %q, want it as it was, %q, and why:\n%s", got, was, drawn(m))
			}
			if !m.folds[groupLine("lumen")] || len(keeper.kept) != 0 {
				t.Errorf("its own fold is %v, kept %+v; want it as it was", m.folds[groupLine("lumen")], keeper.kept)
			}
		})
	}
}

func TestAGroupClearedAlreadyIsNoFailure(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "relay")
	m, _ = pressKeys(m, keyTab, keyTab)
	store.catalog.Projects[0].Group = ""
	m, cmd := pressKeys(m, press('f'))
	m = settledAll(t, m, cmd)
	if want := []string{"clear /code/harbour/relay"}; !slices.Equal(store.asked, want) || m.failures.said() != "" || m.editedGroup() != (groupChoice{name: "harbour"}) {
		t.Errorf("stored %q, saying %q, the card with %+v; want its folder's group and nothing said", store.asked, m.failures.said(), m.editedGroup())
	}
}

func TestAReadThatFailedAfterASaveDoesntHideWhatItSaved(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api")
	m, _ = pressKeys(m, keyEnter, press('2'), keyEnter)
	<-m.saves[0].ended
	saved := projectSavedMsg{m.saves[0], m.readProjects()}
	updated, _ := m.Update(ProjectsLoadedMsg{read: m.readings.begin(), Err: errDisk})
	updated, _ = updated.Update(saved)
	if m = updated.(Model); !strings.Contains(drawn(m), "Edit project api2 ") || m.projectsErr != nil {
		t.Errorf("the save landed, the projects failing with %v, and the card is:\n%s", m.projectsErr, drawn(m))
	}
}
