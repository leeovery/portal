package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

// soleCallers are the functions one production source alone may name: what an
// agent is doing has one writer, and only an attach is a look at a session, so
// that a preview, a listing or a snooze can't take an agent's finishing for
// seen.
var soleCallers = []struct {
	pkg, fn string
	file    string
}{
	{modulePath + "/internal/agents", "Write", "internal/hearing/hearing.go"},
	{modulePath + "/internal/state", "Look", "cmd/open_looked.go"},
	{modulePath + "/cmd", "look", "cmd/open_attach.go"},
}

// naming is each source naming the package-level function fn of the package at
// pkg, but for its declaration: through an import of it under any name, or bare
// within the package itself.
func naming(sources []sourceguardtest.ParsedSource, pkg, fn string) []string {
	var found []string
	for _, source := range sources {
		file := filepath.ToSlash(source.Path)
		if names(source.File, modulePath+"/"+path.Dir(file) == pkg, pkg, fn) {
			found = append(found, file)
		}
	}
	return found
}

func names(file *ast.File, within bool, pkg, fn string) bool {
	alias := ""
	for _, spec := range file.Imports {
		if p, err := strconv.Unquote(spec.Path.Value); err == nil && p == pkg {
			alias = path.Base(pkg)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
		}
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			// Its body alone: its own name is no use of it.
			if n.Body != nil {
				ast.Inspect(n.Body, func(n ast.Node) bool {
					found = found || refersTo(n, within, alias, fn)
					return !found
				})
			}
			return false
		default:
			found = found || refersTo(n, within, alias, fn)
		}
		return !found
	})
	return found
}

func refersTo(n ast.Node, within bool, alias, fn string) bool {
	switch n := n.(type) {
	case *ast.SelectorExpr:
		x, ok := n.X.(*ast.Ident)
		return ok && alias != "" && x.Name == alias && n.Sel.Name == fn
	case *ast.Ident:
		return within && n.Name == fn
	}
	return false
}

func TestWhatHearsAndWhatLooksHaveOneCallerEach(t *testing.T) {
	_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources)
	for _, rule := range soleCallers {
		if got, want := naming(sources, rule.pkg, rule.fn), []string{rule.file}; !slices.Equal(got, want) {
			t.Errorf("%s.%s is named in %q, want %q alone", path.Base(rule.pkg), rule.fn, got, want)
		}
	}
}

func TestNaming(t *testing.T) {
	const pkg = modulePath + "/internal/state"
	for _, tc := range []struct {
		name, file, src string
		want            bool
	}{
		{"a call", "internal/tui/x.go", `import "` + pkg + `"; func f() { state.Look() }`, true},
		{"under another name", "internal/tui/x.go", `import s "` + pkg + `"; var see = s.Look`, true},
		{"within its package", "internal/state/x.go", `func f() { Look() }`, true},
		{"its declaration", "internal/state/x.go", `func Look() {}`, false},
		{"another package's", "internal/tui/x.go", `import "example.com/state"; func f() { state.Look() }`, false},
		{"another function", "internal/tui/x.go", `import "` + pkg + `"; func f() { state.LookedAt() }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			parsed, err := parser.ParseFile(fset, tc.file, "package x; "+tc.src, sourceguardtest.ParseMode)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(naming([]sourceguardtest.ParsedSource{{Path: tc.file, Fset: fset, File: parsed}}, pkg, "Look")) == 1; got != tc.want {
				t.Errorf("naming = %v, want %v", got, tc.want)
			}
		})
	}
}
