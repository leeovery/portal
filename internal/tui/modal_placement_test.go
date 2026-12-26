package tui

import (
	"go/ast"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

func TestModalCentringAppearsInExactlyOnePlace(t *testing.T) {
	source := sourceguardtest.PackageSource(t, ".", "modal.go")

	var hosts []string
	sourceguardtest.ForEachFuncCall(source.File, func(funcName string, call *ast.CallExpr) bool {
		if isClearedCanvasPlaceCall(call) {
			hosts = append(hosts, funcName)
		}
		return true
	})

	if len(hosts) != 1 {
		t.Fatalf("cleared-canvas centring lipgloss.Place(width, height, Center, Center, panel) must appear in exactly one function; found in %v", hosts)
	}
	if hosts[0] != "placeModalOnClearedCanvas" {
		t.Errorf("cleared-canvas centring lives in %q, want placeModalOnClearedCanvas", hosts[0])
	}
}

func isClearedCanvasPlaceCall(call *ast.CallExpr) bool {
	if !isSelector(call.Fun, "lipgloss", "Place") {
		return false
	}
	if len(call.Args) != 5 {
		return false
	}
	return isIdent(call.Args[0], "width") &&
		isIdent(call.Args[1], "height") &&
		isSelector(call.Args[2], "lipgloss", "Center") &&
		isSelector(call.Args[3], "lipgloss", "Center")
}

func isSelector(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	return isIdent(sel.X, pkg)
}

func isIdent(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}
