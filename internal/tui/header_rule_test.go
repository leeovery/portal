package tui

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

// The page's header and its footer have the one rule, so exactly one
// production function may build the glyph run; the scan covers production
// sources only, so test files that build the run to assert against it are not
// scanned and are no breach.
func TestRuleGlyphRun_HasASingleRenderer(t *testing.T) {
	var renderers []string
	for _, file := range parsePackageFilesByName(t) {
		sourceguardtest.ForEachFuncCall(file, func(funcName string, call *ast.CallExpr) bool {
			if repeatsRuleGlyph(call) {
				renderers = append(renderers, funcName)
			}
			return true
		})
	}

	if len(renderers) != 1 {
		t.Errorf("%d call sites build the rule glyph run (%s); want exactly 1 so the page's two cannot drift",
			len(renderers), strings.Join(renderers, ", "))
	}
}

func repeatsRuleGlyph(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Repeat" || len(call.Args) == 0 {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "strings" {
		return false
	}
	glyph, ok := call.Args[0].(*ast.Ident)
	return ok && glyph.Name == headerRuleGlyphIdent
}

const headerRuleGlyphIdent = "headerRuleGlyph"
