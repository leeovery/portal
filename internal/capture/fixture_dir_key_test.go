package capture

import (
	"os"
	"path/filepath"
	"testing"
)

// No fixture resolves its paths on disk, which the live view would have it do:
// each one's deps match sessions to projects by a DirKey that leaves a symlink
// as written.
func TestNoFixtureResolvesItsPathsOnDisk(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	th := framesTheme(t)
	for _, build := range fixtureBuilders() {
		f := build()
		key := f.Deps(th).DirKey
		if key == nil {
			t.Errorf("%s: Deps carries no DirKey, so its build resolves its paths on disk", f.Name())
			continue
		}
		if got := key(link); got != link {
			t.Errorf("%s: DirKey(%q) = %q, want it as written: the key resolved it on disk", f.Name(), link, got)
		}
	}
}
