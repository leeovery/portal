package tui

import (
	"runtime"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// A picker keeps nothing of what it was before a change, however many there are, since
// one may be left open for days. Something kept that holds the Model it was made by, as a
// method value of it does, keeps every one before that too, each some 100 KB.
func TestAPickerKeepsNoneOfWhatItWas(t *testing.T) {
	const rounds, most = 300, 4 << 20 // Kept, 300 Models come to some 30 MB.
	folder := project.Project{Path: orderedCatalog().Projects[0].Path, Name: "api"}
	for name, round := range map[string]func(t *testing.T, p *watchedPicker, i int){
		"the sessions listed": func(t *testing.T, p *watchedPicker, _ int) {
			p.Model = deliver(t, p.Model, p.readListing())
		},
		"the projects read": func(t *testing.T, p *watchedPicker, _ int) {
			p.Model = deliver(t, p.Model, p.readProjects())
		},
		"a folder's key found": func(t *testing.T, p *watchedPicker, i int) {
			key := []string{"/disk/one", "/disk/two"}[i%2]
			p.Model = deliver(t, p.Model, dirKeysMsg{answers{said: map[string]string{folder.Path: key}}})
			if p.keyOf(folder.Path) != key {
				t.Fatalf("precondition: the key found must be taken in, and is %q", p.keyOf(folder.Path))
			}
		},
		"a change to the projects saved": func(t *testing.T, p *watchedPicker, _ int) {
			shown := func(c project.Catalog, _ func(string) string) project.Catalog { return c }
			p.saveProjects(saving("api's name"), shown, func() error { return nil })
			save := p.saves[len(p.saves)-1]
			<-save.ended
			p.Model = deliver(t, p.Model, projectSavedMsg{save: save, projects: p.readProjects()})
			if len(p.saves) != 0 {
				t.Fatal("precondition: the save must have landed")
			}
		},
		"a removal asked of, and left": func(t *testing.T, p *watchedPicker, _ int) {
			p.Model = asModel(t, dropCmd(p.askRemoveProject(folder)))
			if p.modal != modalRemove {
				t.Fatalf("precondition: the prompt must be up, not modal %v", p.modal)
			}
			p.Model, _ = pressKeys(p.Model, tea.KeyPressMsg{Code: tea.KeyEscape})
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := watchedList(t, workingSessions(20)...)
			round(t, p, 0)
			before := heapInUse()
			for i := range rounds {
				round(t, p, i+1)
			}
			if grew := heapInUse() - before; grew > most {
				t.Errorf("after %d rounds it keeps %d KB more, want %d KB at most", rounds, grew>>10, most>>10)
			}
			runtime.KeepAlive(p)
		})
	}
}

// heapInUse is the bytes still held once all that nothing holds has been collected.
func heapInUse() int64 {
	runtime.GC()
	runtime.GC() // What a finalizer or a pool held goes at the second.
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc)
}
