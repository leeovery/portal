package tui_test

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

const wrapHelperFile = "text_wrap.go"

func TestWrapsThroughOneImplementation(t *testing.T) {
	t.Run("it wraps through one implementation", func(t *testing.T) {
		var sites []string
		for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
			ast.Inspect(source.File, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !isAnsiWrapCall(call) {
					return true
				}
				sites = append(sites, fmt.Sprintf("%s:%d", filepath.Base(source.Path), source.Position(call.Pos()).Line))
				return true
			})
		}
		if len(sites) != 1 {
			t.Fatalf("ansi.Wrap is called at %d sites (%q); every wrapping screen reaches it through the one in %s", len(sites), sites, wrapHelperFile)
		}
		if !strings.HasPrefix(sites[0], wrapHelperFile+":") {
			t.Errorf("the single ansi.Wrap call is at %s, want it in %s", sites[0], wrapHelperFile)
		}
	})
}

func isAnsiWrapCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Wrap" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ansi"
}

// ansi's own cuts miscount a keycap, so none is made past cutCells.
func TestCutsThroughOneImplementation(t *testing.T) {
	banned := []string{"Truncate", "TruncateWc", "TruncateLeft", "TruncateLeftWc", "Cut", "CutWc", "Hardwrap", "HardwrapWc"}
	calls := 0
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		ast.Inspect(source.File, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "ansi" {
				return true
			}
			calls++
			if slices.Contains(banned, sel.Sel.Name) {
				t.Errorf("%s:%d uses ansi.%s; cut through cutCells or dropCells, in text_cut.go", filepath.Base(source.Path), source.Position(sel.Pos()).Line, sel.Sel.Name)
			}
			return true
		})
	}
	if calls == 0 {
		t.Fatal("found no use of ansi in the package")
	}
}
