package cmd

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/themetest"
)

// setConfigFile points Portal at a config.json holding content, absent where that is
// empty.
func setConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write config file: %v", err)
		}
	}
	t.Setenv("PORTAL_CONFIG_FILE", path)
	return path
}

type configOnDisk struct {
	ResumeMode string `json:"resume_mode"`
	Theme      string `json:"theme"`
	ThemeLight string `json:"theme_light"`
	ThemeDark  string `json:"theme_dark"`
}

func readConfigOnDisk(t *testing.T, path string) configOnDisk {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	var got configOnDisk
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode config.json (%s): %v", data, err)
	}
	return got
}

func assertConfigOnDisk(t *testing.T, path string, want configOnDisk) {
	t.Helper()
	if got := readConfigOnDisk(t, path); got != want {
		t.Errorf("config.json = %+v, want %+v", got, want)
	}
}

func configBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	return data
}

func assertConfigUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	if got := configBytes(t, path); !bytes.Equal(got, want) {
		t.Errorf("config.json = %s, want it untouched: %s", got, want)
	}
}

// makeConfigDirUnwritable strips write permission from config.json's directory so
// AtomicWrite's temp-file creation fails while the file stays readable.
//
// The mode is restored before t.TempDir's own cleanup removes the directory:
// this cleanup is registered after it, and cleanups run last-registered-first.
func makeConfigDirUnwritable(t *testing.T, path string) {
	t.Helper()
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("make config dir unwritable: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestLoadConfigStore_ComputesAndWritesNothing(t *testing.T) {
	t.Run("it returns a bound store against an unreadable file", func(t *testing.T) {
		// The theme key is seeded so the read below has something to return that
		// a zero value would not.
		before := []byte(`{"theme_dark":"` + nordSlug + `"}`)
		path := setConfigFile(t, string(before))
		_ = themetest.DenyRead(t, path)

		store, err := loadConfigStore()
		if err != nil {
			t.Fatalf("loadConfigStore: %v", err)
		}
		if store == nil {
			t.Fatal("loadConfigStore returned no store")
		}

		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatalf("chmod 0644 config.json: %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read back config.json: %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Errorf("config.json = %s, want it untouched: %s", after, before)
		}

		keys, err := store.LoadThemeKeys()
		if err != nil {
			t.Fatalf("LoadThemeKeys: %v", err)
		}
		// The file's own key, not a zero value: a store bound to nothing, or one
		// that read nothing at all, satisfies a zero expectation and the
		// assertion would distinguish neither from a real read.
		if want := (config.ThemeKeys{Dark: nordSlug}); keys != want {
			t.Errorf("keys = %+v, want %+v — the returned store reads the file's own keys", keys, want)
		}
	})

	t.Run("its body resolves the path and constructs the store, and nothing else", func(t *testing.T) {
		// A read whose error is discarded is invisible to the runtime half, and
		// is exactly the shape behaviour creeps in as. The closed call set is
		// the "must never gain behaviour" contract.
		assertLoadsAStoreAndNothingElse(t, "loadConfigStore", "configFilePath", "config.NewStore")
	})
}

// assertLoadsAStoreAndNothingElse holds the body of loader, in config.go, to calls alone.
func assertLoadsAStoreAndNothingElse(t *testing.T, loader string, calls ...string) {
	t.Helper()

	var made []string
	ast.Inspect(funcDeclForTest(t, "config.go", loader), func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch target := call.Fun.(type) {
		case *ast.Ident:
			made = append(made, target.Name)
		case *ast.SelectorExpr:
			if pkg, ok := target.X.(*ast.Ident); ok {
				made = append(made, pkg.Name+"."+target.Sel.Name)
			}
		}
		return true
	})
	if !slices.Equal(made, calls) {
		t.Errorf("%s calls %v, want %v alone — it must never gain behaviour; doctor's read-only path is what a read or a mutation here would break", loader, made, calls)
	}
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
