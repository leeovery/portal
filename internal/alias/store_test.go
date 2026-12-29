package alias_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/alias"
)

func mustSet(t *testing.T, store *alias.Store, name, path string) {
	t.Helper()
	if err := store.SetAndSave(name, path, "cli"); err != nil {
		t.Fatalf("SetAndSave(%q, %q): %v", name, path, err)
	}
}

// stageAliases is a store over a file holding content, and that file's path.
func stageAliases(t *testing.T, content string) (*alias.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aliases")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("stage aliases: %v", err)
	}
	return alias.NewStore(path), path
}

func assertAliasesFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read aliases: %v", err)
	}
	if string(got) != want {
		t.Errorf("aliases file = %q, want %q", got, want)
	}
}

// movedFrom says each path at or under from is there under to instead.
func movedFrom(from, to string) func(alias.Alias) string {
	return func(a alias.Alias) string {
		if rest, under := strings.CutPrefix(a.Path, from); under {
			return to + rest
		}
		return a.Path
	}
}

func TestRelocate(t *testing.T) {
	const kept = "# work\napi=/code/api\n\nweb=/code/web\n  spaced=/code/api/cmd  \napi=~/code/api\r\nlast=/code/api"

	t.Run("it changes the path of each line that has moved, and nothing else", func(t *testing.T) {
		store, path := stageAliases(t, kept)
		if err := store.Relocate(movedFrom("/code/api", "/work/a=b"), "internal"); err != nil {
			t.Fatal(err)
		}
		assertAliasesFile(t, path, "# work\napi=/work/a=b\n\nweb=/code/web\n  spaced=/work/a=b/cmd  \napi=~/code/api\r\nlast=/work/a=b")
		if got, _ := store.Get("last"); got != "/work/a=b" {
			t.Errorf("last = %q as the store has it, want its new path", got)
		}
	})

	t.Run("it reads the file as it stands", func(t *testing.T) {
		store, path := stageAliases(t, "api=/code/api\n")
		if _, err := store.Load(); err != nil {
			t.Fatal(err)
		}
		mustSet(t, alias.NewStore(path), "docs", "/code/api/docs")
		if err := store.Relocate(movedFrom("/code/api", "/work/ferry"), "internal"); err != nil {
			t.Fatal(err)
		}
		assertAliasesFile(t, path, "api=/work/ferry\ndocs=/work/ferry/docs\n")
	})

	t.Run("a path no line can hold leaves its alias as it was, and the rest go", func(t *testing.T) {
		store, path := stageAliases(t, "api=/code/api\ndocs=/code/api/docs\n")
		if err := store.Relocate(movedFrom("/code/api", "/work/ferry "), "internal"); err != nil {
			t.Fatal(err)
		}
		assertAliasesFile(t, path, "api=/code/api\ndocs=/work/ferry /docs\n")
	})

	t.Run("with nothing moved it writes nothing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "aliases")
		if err := alias.NewStore(path).Relocate(movedFrom("/code/api", "/work/ferry"), "internal"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat = %v, want no file made", err)
		}
	})
}

func TestMutationsKeepEveryOtherLine(t *testing.T) {
	const before = "# work\r\nzed=/z\n\nnot an alias\n  api=/old\napi=/now"

	t.Run("a new alias goes at the end", func(t *testing.T) {
		store, path := stageAliases(t, before)
		mustSet(t, store, "blog", "/blog")
		assertAliasesFile(t, path, before+"\nblog=/blog\n")
	})

	t.Run("a changed alias changes the line that holds, in place", func(t *testing.T) {
		store, path := stageAliases(t, "api=/old\napi=/now\n# after\n")
		mustSet(t, store, "api", "/new")
		assertAliasesFile(t, path, "api=/old\napi=/new\n# after\n")
		if got, _ := store.Get("api"); got != "/new" {
			t.Errorf("api = %q, want /new", got)
		}
	})

	t.Run("a removed alias takes every line naming it", func(t *testing.T) {
		store, path := stageAliases(t, before)
		if existed, err := store.DeleteAndSave("api", "cli"); !existed || err != nil {
			t.Fatalf("DeleteAndSave = %v, %v, want true, nil", existed, err)
		}
		assertAliasesFile(t, path, "# work\r\nzed=/z\n\nnot an alias\n")
		if _, ok := store.Get("api"); ok {
			t.Error("api is still there")
		}
	})
}

func TestMutationsReadTheFileAgain(t *testing.T) {
	first, path := stageAliases(t, "a=/a\n")
	second := alias.NewStore(path)
	for _, s := range []*alias.Store{first, second} {
		if _, err := s.Load(); err != nil {
			t.Fatalf("Load: %v", err)
		}
	}

	mustSet(t, first, "b", "/b")
	mustSet(t, second, "c", "/c")
	assertAliasesFile(t, path, "a=/a\nb=/b\nc=/c\n")

	if existed, err := first.DeleteAndSave("c", "cli"); !existed || err != nil {
		t.Errorf("DeleteAndSave of the other store's alias = %v, %v, want true, nil", existed, err)
	}
	assertAliasesFile(t, path, "a=/a\nb=/b\n")
}

// The alias is judged by the file as it is when it is deleted, not as it was read.
func TestDeleteNamingKeepsAnAliasThatNamesAnotherPathByNow(t *testing.T) {
	const before = "a=/a\nb=/b\n"
	store, path := stageAliases(t, before)
	mustSet(t, alias.NewStore(path), "a", "/elsewhere")
	names := func(want string) func(string) bool { return func(path string) bool { return path == want } }

	if elsewhere, err := store.DeleteNaming("a", "cli", names("/a")); elsewhere != "/elsewhere" || err != nil {
		t.Errorf("DeleteNaming of an alias moved = %q, %v, want where it went", elsewhere, err)
	}
	assertAliasesFile(t, path, "a=/elsewhere\nb=/b\n")

	for _, name := range []string{"b", "gone"} {
		if elsewhere, err := store.DeleteNaming(name, "cli", names("/b")); elsewhere != "" || err != nil {
			t.Errorf("DeleteNaming(%q) = %q, %v, want nothing said", name, elsewhere, err)
		}
	}
	assertAliasesFile(t, path, "a=/elsewhere\n")
}

func TestSetAndSaveRefusesWhatItCouldNotReadBack(t *testing.T) {
	const before = "a=/a\n"
	for _, tc := range []struct{ name, path string }{
		{"a=b", "/x"},
		{"a\nb", "/x"},
		{"a\rb", "/x"},
		{" a", "/x"},
		{"b", "/x\nc=/y"},
		{"b", "/x "},
	} {
		store, path := stageAliases(t, before)
		if err := store.SetAndSave(tc.name, tc.path, "cli"); !errors.Is(err, alias.ErrUnstorable) {
			t.Errorf("SetAndSave(%q, %q) = %v, want ErrUnstorable", tc.name, tc.path, err)
		}
		assertAliasesFile(t, path, before)
	}

	store, _ := stageAliases(t, before)
	mustSet(t, store, "my api", "/code/a=b")
	if got, _ := store.Get("my api"); got != "/code/a=b" {
		t.Errorf("my api = %q, want /code/a=b", got)
	}
}

func TestSetAndSaveReplacesTheFileWhole(t *testing.T) {
	store, path := stageAliases(t, "a=/a\n")
	// A second name for the old file keeps what it held, which a write in
	// place would change under it.
	old := path + ".old"
	if err := os.Link(path, old); err != nil {
		t.Fatalf("link: %v", err)
	}
	mustSet(t, store, "b", "/b")
	assertAliasesFile(t, old, "a=/a\n")
}

func TestMutationsOfAnUnreadableFile(t *testing.T) {
	// A directory at the file's path reads as neither absent nor a file.
	path := t.TempDir()
	store := alias.NewStore(path)
	if err := store.SetAndSave("a", "/a", "cli"); err == nil {
		t.Error("SetAndSave = nil, want the read's error")
	}
	if existed, err := store.DeleteAndSave("a", "cli"); existed || err == nil {
		t.Errorf("DeleteAndSave = %v, %v, want false and the read's error", existed, err)
	}
}

func TestLoad(t *testing.T) {
	t.Run("returns empty map when file does not exist", func(t *testing.T) {
		dir := t.TempDir()
		store := alias.NewStore(filepath.Join(dir, "nonexistent", "aliases"))

		aliases, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(aliases) != 0 {
			t.Errorf("got %d aliases, want 0", len(aliases))
		}
	})

	t.Run("loads aliases from valid file", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")

		content := "m2api=/Users/leo/Code/mod2/api\naa=/Users/leo/Code/airlift/api\n"
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := alias.NewStore(filePath)
		aliases, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(aliases) != 2 {
			t.Fatalf("got %d aliases, want 2", len(aliases))
		}

		if aliases["m2api"] != "/Users/leo/Code/mod2/api" {
			t.Errorf("m2api = %q, want %q", aliases["m2api"], "/Users/leo/Code/mod2/api")
		}
		if aliases["aa"] != "/Users/leo/Code/airlift/api" {
			t.Errorf("aa = %q, want %q", aliases["aa"], "/Users/leo/Code/airlift/api")
		}
	})

	t.Run("handles duplicate keys with last wins", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")

		content := "myalias=/first/path\nmyalias=/second/path\n"
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := alias.NewStore(filePath)
		aliases, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(aliases) != 1 {
			t.Fatalf("got %d aliases, want 1", len(aliases))
		}

		if aliases["myalias"] != "/second/path" {
			t.Errorf("myalias = %q, want %q", aliases["myalias"], "/second/path")
		}
	})

	t.Run("handles empty file", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")

		if err := os.WriteFile(filePath, []byte(""), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		store := alias.NewStore(filePath)
		aliases, err := store.Load()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(aliases) != 0 {
			t.Errorf("got %d aliases, want 0", len(aliases))
		}
	})
}

func TestSetAndSave_File(t *testing.T) {
	t.Run("creates the config directory", func(t *testing.T) {
		dir := t.TempDir()
		nested := filepath.Join(dir, "portal", "sub")
		filePath := filepath.Join(nested, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "myalias", "/some/path")

		info, err := os.Stat(nested)
		if err != nil {
			t.Fatalf("directory not created: %v", err)
		}
		if !info.IsDir() {
			t.Errorf("expected directory, got file")
		}

		store2 := alias.NewStore(filePath)
		aliases, err := store2.Load()
		if err != nil {
			t.Fatalf("failed to reload: %v", err)
		}

		if aliases["myalias"] != "/some/path" {
			t.Errorf("myalias = %q, want %q", aliases["myalias"], "/some/path")
		}
	})
}

func TestSetAndSave_Get(t *testing.T) {
	t.Run("adds new alias", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "proj", "/Users/leo/Code/project")

		got, ok := store.Get("proj")
		if !ok {
			t.Fatal("expected alias to exist")
		}
		if got != "/Users/leo/Code/project" {
			t.Errorf("got %q, want %q", got, "/Users/leo/Code/project")
		}
	})

	t.Run("overwrites existing alias", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "proj", "/first/path")
		mustSet(t, store, "proj", "/second/path")

		got, ok := store.Get("proj")
		if !ok {
			t.Fatal("expected alias to exist")
		}
		if got != "/second/path" {
			t.Errorf("got %q, want %q", got, "/second/path")
		}
	})
}

func TestGet(t *testing.T) {
	t.Run("returns path and true for existing alias", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "proj", "/Users/leo/Code/project")

		got, ok := store.Get("proj")
		if !ok {
			t.Fatal("expected alias to exist")
		}
		if got != "/Users/leo/Code/project" {
			t.Errorf("got %q, want %q", got, "/Users/leo/Code/project")
		}
	})

	t.Run("returns empty and false for non-existent alias", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		got, ok := store.Get("nonexistent")
		if ok {
			t.Fatal("expected alias to not exist")
		}
		if got != "" {
			t.Errorf("got %q, want empty string", got)
		}
	})
}

func TestList(t *testing.T) {
	t.Run("returns sorted aliases", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "zebra", "/z/path")
		mustSet(t, store, "apple", "/a/path")
		mustSet(t, store, "mango", "/m/path")

		list := store.List()

		if len(list) != 3 {
			t.Fatalf("got %d aliases, want 3", len(list))
		}

		wantNames := []string{"apple", "mango", "zebra"}
		wantPaths := []string{"/a/path", "/m/path", "/z/path"}

		for i, a := range list {
			if a.Name != wantNames[i] {
				t.Errorf("list[%d].Name = %q, want %q", i, a.Name, wantNames[i])
			}
			if a.Path != wantPaths[i] {
				t.Errorf("list[%d].Path = %q, want %q", i, a.Path, wantPaths[i])
			}
		}
	})

	t.Run("returns empty list when no aliases", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		list := store.List()

		if len(list) != 0 {
			t.Errorf("got %d aliases, want 0", len(list))
		}
	})
}

func TestKeys(t *testing.T) {
	t.Run("returns alias names sorted", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "zebra", "/z/path")
		mustSet(t, store, "apple", "/a/path")
		mustSet(t, store, "mango", "/m/path")

		keys := store.Keys()

		want := []string{"apple", "mango", "zebra"}
		if len(keys) != len(want) {
			t.Fatalf("got %d keys, want %d", len(keys), len(want))
		}
		for i, k := range keys {
			if k != want[i] {
				t.Errorf("keys[%d] = %q, want %q", i, k, want[i])
			}
		}
	})

	t.Run("returns empty slice when no aliases", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		keys := store.Keys()

		if len(keys) != 0 {
			t.Errorf("got %d keys, want 0", len(keys))
		}
	})
}

func TestFileFormat(t *testing.T) {
	t.Run("writes flat key=value format one per line", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "aa", "/Users/leo/Code/airlift/api")
		mustSet(t, store, "m2api", "/Users/leo/Code/mod2/api")

		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("failed to read file: %v", err)
		}

		content := string(data)
		want := "aa=/Users/leo/Code/airlift/api\nm2api=/Users/leo/Code/mod2/api\n"
		if content != want {
			t.Errorf("file content = %q, want %q", content, want)
		}
	})
}

func TestRoundTrip(t *testing.T) {
	t.Run("another store loads the saved aliases", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "aliases")
		store := alias.NewStore(filePath)

		mustSet(t, store, "proj", "/Users/leo/Code/project")
		mustSet(t, store, "work", "/Users/leo/Code/work")

		store2 := alias.NewStore(filePath)
		aliases, err := store2.Load()
		if err != nil {
			t.Fatalf("load error: %v", err)
		}

		if len(aliases) != 2 {
			t.Fatalf("got %d aliases, want 2", len(aliases))
		}

		if aliases["proj"] != "/Users/leo/Code/project" {
			t.Errorf("proj = %q, want %q", aliases["proj"], "/Users/leo/Code/project")
		}
		if aliases["work"] != "/Users/leo/Code/work" {
			t.Errorf("work = %q, want %q", aliases["work"], "/Users/leo/Code/work")
		}
	})
}
