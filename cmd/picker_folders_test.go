package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/tui"
)

func TestPickerFoldersLook(t *testing.T) {
	root := t.TempDir()
	folder, file, link := filepath.Join(root, "folder"), filepath.Join(root, "file"), filepath.Join(root, "link")
	closed := filepath.Join(root, "closed")
	for _, dir := range []string{folder, closed} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })

	for path, want := range map[string]tui.FolderLook{
		folder:                        tui.FolderThere,
		link:                          tui.FolderThere,
		closed:                        tui.FolderThere,
		file:                          tui.FolderGone,
		filepath.Join(root, "none"):   tui.FolderGone,
		filepath.Join(file, "in"):     tui.FolderGone,
		filepath.Join(closed, "in"):   tui.FolderUntold,
		filepath.Join(root, "a\x00b"): tui.FolderUntold,
	} {
		if got := (pickerFolders{}).Look(path); got != want {
			t.Errorf("Look(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestPickerFoldersNamesTheFoldersAlone(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"api", "web", ".cache"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "api"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	got := pickerFolders{}.Folders(root)
	slices.Sort(got)
	want := []string{filepath.Join(root, ".cache"), filepath.Join(root, "api"), filepath.Join(root, "web")}
	if !slices.Equal(got, want) {
		t.Errorf("Folders = %q, want %q", got, want)
	}

	closed := filepath.Join(root, "api")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	for _, unread := range []string{closed, filepath.Join(root, "notes"), filepath.Join(root, "none")} {
		if got := (pickerFolders{}).Folders(unread); len(got) != 0 {
			t.Errorf("Folders(%q) = %q, want none", unread, got)
		}
	}
}

// A folder may hold far more than anyone types their way through, and a name
// typed must not wait on every one.
func TestPickerFoldersReadsOnlySoManyOfABigFolder(t *testing.T) {
	root := t.TempDir()
	for i := range mostEntries + entriesAtime + 1 {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("f%05d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(pickerFolders{}.Folders(root)); got < mostEntries || got >= mostEntries+entriesAtime {
		t.Errorf("read %d folders, want %d or up to a read more", got, mostEntries)
	}
}
