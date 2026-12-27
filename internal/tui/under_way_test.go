package tui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// quitSaving is the picker quit as api is being renamed api2 and put in personal,
// by keys the card is left with.
func quitSaving(t *testing.T, store *memoryProjects, leave ...tea.KeyPressMsg) Model {
	t.Helper()
	m := cardOn(t, store, "api")
	m, _ = pressKeys(m, keyEnter, press('2'), keyEnter, keyTab, keyTab, keyRight, keyRight, keyTab)
	m, quit := pressKeys(m, leave...)
	if !quits(quit) {
		t.Fatalf("%v didn't quit", leave)
	}
	return m
}

func TestAPickerThatClosesSeesTheProjectsSavesThrough(t *testing.T) {
	const api = "/code/harbour/api"
	leaves := map[string][]tea.KeyPressMsg{
		"q in the list":      {keyEsc, press('q')},
		"ctrl+c in the card": {{Code: 'c', Mod: tea.ModCtrl}},
	}
	// finish has each write take takes, and returns why the saves weren't seen
	// through, and what was said meanwhile.
	finish := func(t *testing.T, store *memoryProjects, leave []tea.KeyPressMsg, takes time.Duration) (failed []string, said string, took time.Duration) {
		t.Helper()
		store.held = make(chan struct{})
		go func() {
			for range 2 {
				time.Sleep(takes)
				select {
				case store.held <- struct{}{}:
				case <-time.After(30 * time.Second):
				}
			}
		}()
		var w strings.Builder
		began := time.Now()
		told, _ := quitSaving(t, store, leave...).SeeThrough(&w)
		for _, err := range told {
			failed = append(failed, err.Error())
		}
		took = time.Since(began)
		// What is still under way ends before the bubble does.
		time.Sleep(time.Minute)
		return failed, w.String(), took
	}

	for name, leave := range leaves {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &memoryProjects{catalog: groupedCatalog()}
				failed, said, _ := finish(t, store, leave, 100*time.Millisecond)
				if want := []string{"rename " + api + " api2", "set " + api + " personal"}; !slices.Equal(store.changes(), want) || failed != nil || said != "" {
					t.Errorf("stored %q, failing %q and saying %q; want %q alone", store.changes(), failed, said, want)
				}
			})
		})
	}

	t.Run("saying why one failed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, _, _ := finish(t, &memoryProjects{catalog: groupedCatalog(), err: errDisk}, leaves["q in the list"], 0)
			if want := []string{"couldn't rename api: " + errDisk.Error(), "couldn't save api2's group: " + errDisk.Error()}; !slices.Equal(failed, want) {
				t.Errorf("said %q, want %q", failed, want)
			}
		})
	})

	t.Run("naming one that takes a while", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, said, _ := finish(t, &memoryProjects{catalog: groupedCatalog()}, leaves["q in the list"], 2*time.Second)
			if want := "Waiting for api's new name to be saved…\nWaiting for api2's group to be saved…\n"; said != want || failed != nil {
				t.Errorf("said %q, failing %q; want %q alone", said, failed, want)
			}
		})
	})

	t.Run("for a second longer than the projects' lock is", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			store := &memoryProjects{catalog: groupedCatalog()}
			failed, _, took := finish(t, store, leaves["q in the list"], 4*time.Second)
			if want := "Portal stopped waiting for api2's group to be saved, and doesn't know whether it was."; !slices.Equal(failed, []string{want}) || took != project.LockWait+time.Second {
				t.Errorf("after %v said %q, want after 6s %q", took, failed, want)
			}
		})
	})

	// Portal may go on under an attach, or reopen, once it has stopped waiting.
	t.Run("what hadn't begun by then never being made", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			store := &memoryProjects{catalog: groupedCatalog()}
			failed, _, _ := finish(t, store, leaves["q in the list"], 10*time.Second)
			want := []string{
				"Portal stopped waiting for api's new name to be saved, and doesn't know whether it was.",
				"Portal stopped waiting before it could begin on api2's group, so it won't be saved.",
			}
			if !slices.Equal(failed, want) || !slices.Equal(store.changes(), []string{"rename " + api + " api2"}) {
				t.Errorf("said %q and stored %q; want %q, and the name alone", failed, store.changes(), want)
			}
		})
	})
}

func TestASaveUnderWayForAWhileSaysSoInTheCard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryProjects{catalog: groupedCatalog(), held: make(chan struct{})}
		m := cardOn(t, store, "api")
		m, cmd := pressKeys(m, keyTab, keyTab, keyRight, keyEnter)
		saved, late := make(chan tea.Msg, 1), make(chan tea.Msg, 1)
		batch := cmd().(tea.BatchMsg)
		go func() { saved <- batch[0]() }()
		go func() { late <- batch[1]() }()

		time.Sleep(lateNotice - time.Millisecond)
		synctest.Wait()
		if len(late) != 0 || strings.Contains(drawn(m), "Still saving") {
			t.Error("the card says it is still saving before a second is up")
		}
		updated, _ := m.Update(<-late)
		m, _ = pressKeys(updated.(Model), keyTab)
		if view := drawn(m); !strings.Contains(view, "Still saving api's group…") {
			t.Errorf("the card doesn't say it is still saving, a key pressed since:\n%s", view)
		}

		close(store.held)
		updated, _ = m.Update(<-saved)
		if view := drawn(updated.(Model)); strings.Contains(view, "Still saving") {
			t.Errorf("the card still says so once it is saved:\n%s", view)
		}
	})
}

func TestAProjectRemovedIsRemovedThoughThePickerIsQuitAtOnce(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api")
	m, _ = pressKeys(m, press('d'), press('y'), press('q'))
	if failed, _ := m.SeeThrough(&strings.Builder{}); failed != nil || !slices.Equal(store.changes(), []string{"remove /code/harbour/api"}) {
		t.Errorf("asked %q, failing %v; want api removed", store.changes(), failed)
	}
}

// slowCreator starts a session after takes, and says where on made.
type slowCreator struct {
	takes time.Duration
	err   error
	made  chan string
}

func (c slowCreator) CreateFromDir(dir string, _ []string) (string, error) {
	time.Sleep(c.takes)
	if c.err == nil {
		c.made <- dir
	}
	return "new-1", c.err
}

func TestASessionEscapedFromIsSeenThroughAsThePickerCloses(t *testing.T) {
	const here = "/home/user/code/tessera"
	quit := func(t *testing.T, creator slowCreator) (made string, failed []error, said string) {
		creator.made = make(chan string, 1)
		s := newCardStage()
		s.creator = creator
		deps := s.deps()
		deps.Folders = nil
		m := ingestLanding(t, s.model(t, deps), nil, s.store.catalog.Projects)
		m, _ = pressKeys(m, press('n'))
		s.later()
		m, _ = pressKeys(m, keyEnter)
		m, _ = pressKeys(m, keyEsc, press('q'))
		var w strings.Builder
		failed, _ = m.SeeThrough(&w)
		time.Sleep(time.Minute)
		select {
		case made = <-creator.made:
		default:
		}
		return made, failed, w.String()
	}
	t.Run("until it has started", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			made, failed, said := quit(t, slowCreator{takes: 3 * time.Second})
			if want := "Waiting for a session in ~/code/tessera to be started…\nPortal started new-1 in ~/code/tessera, without opening it.\n"; made != here || len(failed) != 0 || said != want {
				t.Errorf("started in %q, failing %v and saying %q; want in %q, saying %q", made, failed, said, here, want)
			}
		})
	})
	t.Run("saying why it didn't", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, failed, _ := quit(t, slowCreator{err: errDisk})
			if want := "Portal couldn't start that session: " + errDisk.Error(); len(failed) != 1 || failed[0].Error() != want {
				t.Errorf("said %v, want %q", failed, want)
			}
		})
	})
	t.Run("as long as a save is", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, failed, _ := quit(t, slowCreator{takes: 20 * time.Second})
			if want := "Portal stopped waiting for a session in ~/code/tessera to be started, and doesn't know whether it was."; len(failed) != 1 || failed[0].Error() != want {
				t.Errorf("said %v, want %q", failed, want)
			}
		})
	})
}
