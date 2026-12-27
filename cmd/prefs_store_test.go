package cmd

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/themetest"
)

type prefsOnDisk struct {
	SessionListMode string `json:"session_list_mode"`
	Theme           string `json:"theme"`
	ThemeLight      string `json:"theme_light"`
	ThemeDark       string `json:"theme_dark"`
}

func readPrefsOnDisk(t *testing.T, path string) prefsOnDisk {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read prefs.json: %v", err)
	}
	var got prefsOnDisk
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode prefs.json (%s): %v", data, err)
	}
	return got
}

func assertPrefsOnDisk(t *testing.T, path string, want prefsOnDisk) {
	t.Helper()
	if got := readPrefsOnDisk(t, path); got != want {
		t.Errorf("prefs.json = %+v, want %+v", got, want)
	}
}

func prefsBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read prefs.json: %v", err)
	}
	return data
}

func assertPrefsUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	if got := prefsBytes(t, path); !bytes.Equal(got, want) {
		t.Errorf("prefs.json = %s, want it untouched: %s", got, want)
	}
}

// makePrefsDirUnwritable strips write permission from prefs.json's directory so
// AtomicWrite's temp-file creation fails while the file stays readable.
//
// The mode is restored before t.TempDir's own cleanup removes the directory:
// this cleanup is registered after it, and cleanups run last-registered-first.
func makePrefsDirUnwritable(t *testing.T, path string) {
	t.Helper()
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("make prefs dir unwritable: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestLoadPrefsStore_ComputesAndWritesNothing(t *testing.T) {
	t.Run("it returns a bound store against an unreadable file", func(t *testing.T) {
		// The theme key is seeded so the read below has something to return that
		// a zero value would not.
		before := []byte(`{"theme_dark":"` + nordSlug + `"}`)
		path := setPrefsFile(t, string(before))
		_ = themetest.DenyRead(t, path)

		store, err := loadPrefsStore()
		if err != nil {
			t.Fatalf("loadPrefsStore: %v", err)
		}
		if store == nil {
			t.Fatal("loadPrefsStore returned no store")
		}

		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatalf("chmod 0644 prefs.json: %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read back prefs.json: %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Errorf("prefs.json = %s, want it untouched: %s", after, before)
		}

		keys, err := store.LoadThemeKeys()
		if err != nil {
			t.Fatalf("LoadThemeKeys: %v", err)
		}
		// The file's own key, not a zero value: a store bound to nothing, or one
		// that read nothing at all, satisfies a zero expectation and the
		// assertion would distinguish neither from a real read.
		if want := (prefs.ThemeKeys{Dark: nordSlug}); keys != want {
			t.Errorf("keys = %+v, want %+v — the returned store reads the file's own keys", keys, want)
		}
	})

	t.Run("its body resolves the path and constructs the store, and nothing else", func(t *testing.T) {
		// A read whose error is discarded is invisible to the runtime half, and
		// is exactly the shape behaviour creeps in as. The closed call set is
		// the "must never gain behaviour" contract.
		want := map[string]bool{"prefsFilePath": true, "prefs.NewStore": true}

		var calls []string
		ast.Inspect(funcDeclForTest(t, "config.go", "loadPrefsStore"), func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch target := call.Fun.(type) {
			case *ast.Ident:
				calls = append(calls, target.Name)
			case *ast.SelectorExpr:
				if pkg, ok := target.X.(*ast.Ident); ok {
					calls = append(calls, pkg.Name+"."+target.Sel.Name)
				}
			}
			return true
		})

		for _, call := range calls {
			if !want[call] {
				t.Errorf("loadPrefsStore calls %s — it must never gain behaviour; doctor's read-only path is what a read or a mutation here would break", call)
			}
		}
		if len(calls) != len(want) {
			t.Errorf("loadPrefsStore makes %d calls (%v), want the %d that resolve the path and construct the store", len(calls), calls, len(want))
		}
	})
}

func funcDeclForTest(t *testing.T, file, name string) *ast.FuncDecl {
	t.Helper()

	parsed, ok := parsePackageFilesByName(t)[file]
	if !ok {
		t.Fatalf("cmd/%s is not a production source of the package", file)
	}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == name {
			return fn
		}
	}
	t.Fatalf("cmd/%s declares no func %s", file, name)
	return nil
}
