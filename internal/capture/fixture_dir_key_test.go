package capture

import (
	"os"
	"path/filepath"
	"testing"
)

// No fixture resolves its paths on disk: each one's deps match sessions to
// projects by a DirKey that leaves a symlink as written, and each build with
// projects reduces its paths through that key, not CanonicalDirKey.
func TestNoFixtureResolvesItsPathsOnDisk(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	th := framesTheme(t)
	matched := 0
	for _, build := range fixtureBuilders() {
		f := build()
		deps := f.Deps(th)
		if deps.DirKey == nil {
			t.Errorf("%s: Deps carries no DirKey, so its build resolves its paths on disk", f.Name())
			continue
		}
		if got := deps.DirKey(link); got != link {
			t.Errorf("%s: DirKey(%q) = %q, want it as written: the key resolved it on disk", f.Name(), link, got)
		}
		reduced := 0
		key := deps.DirKey
		deps.DirKey = func(dir string) string {
			reduced++
			return key(dir)
		}
		f.modelAt(deps, harnessSize.Width, harnessSize.Height)
		if len(f.projectStore.projects) == 0 {
			continue
		}
		matched++
		if reduced == 0 {
			t.Errorf("%s: its build matched its projects without DirKey", f.Name())
		}
	}
	if matched == 0 {
		t.Error("no fixture has projects, so nothing proves a build matches through DirKey")
	}
}
