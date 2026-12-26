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
				store.held <- struct{}{}
			}
		}()
		var w strings.Builder
		began := time.Now()
		for _, err := range quitSaving(t, store, leave...).FinishSaves(&w) {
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
				if want := []string{"rename " + api + " api2", "set " + api + " personal"}; !slices.Equal(store.asked, want) || failed != nil || said != "" {
					t.Errorf("stored %q, failing %q and saying %q; want %q alone", store.asked, failed, said, want)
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
			if want := "Waiting for api's new name to be saved…\n"; said != want || failed != nil {
				t.Errorf("said %q, failing %q; want %q alone", said, failed, want)
			}
		})
	})

	t.Run("for a second longer than the projects' lock is", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			failed, _, took := finish(t, &memoryProjects{catalog: groupedCatalog()}, leaves["q in the list"], 4*time.Second)
			if len(failed) != 1 || !strings.Contains(failed[0], "api2's group") || took != project.LockWait+time.Second {
				t.Errorf("after %v said %q, want the group's not to have been waited for past 6s", took, failed)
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

		time.Sleep(saveNotice - time.Millisecond)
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
	if failed := m.FinishSaves(&strings.Builder{}); failed != nil || !slices.Equal(store.asked, []string{"remove /code/harbour/api"}) {
		t.Errorf("asked %q, failing %v; want api removed", store.asked, failed)
	}
}
