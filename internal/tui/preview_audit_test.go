package tui

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

// Space is bound once on the Sessions page, so no second binding can shadow the
// preview's.
func TestExactlyOneSpaceBranchInUpdateSessionList(t *testing.T) {
	const handler = "updateSessionList"
	var found bool
	var spaces int
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		for _, decl := range source.File.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != handler {
				continue
			}
			found = true
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && isSelector(sel, "tea", "KeySpace") {
					spaces++
				}
				return true
			})
		}
	}
	if !found {
		t.Fatalf("no %s in the package; the scan read nothing", handler)
	}
	if spaces != 1 {
		t.Errorf("%s names tea.KeySpace %d times, want exactly one", handler, spaces)
	}
}

func TestPreviewHermetic_NoHooksDependency(t *testing.T) {
	const forbidden = `"github.com/leeovery/portal/internal/hooks"`
	files := readAllTUIProductionFiles(t)
	for path, src := range files {
		if strings.Contains(src, forbidden) {
			t.Errorf("%s imports forbidden package %s — preview code path must not depend on hooks",
				path, forbidden)
		}
	}
}

// zmxtest drives a real zmx, which runs only in the integration lane: the
// preview's tests stay hermetic, reading history through the seam's fake.
func TestPreviewHermetic_TestFilesDoNotImportZmxtest(t *testing.T) {
	const forbidden = `"github.com/leeovery/portal/internal/zmxtest"`
	var scanned int
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", true) {
		if !strings.HasSuffix(source.Path, "_test.go") {
			continue
		}
		scanned++
		for _, imp := range source.File.Imports {
			if imp.Path.Value == forbidden {
				t.Errorf("%s imports %s; internal/tui's tests must not drive a real zmx", source.Path, forbidden)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no internal/tui test sources scanned; the guard is vacuous")
	}
}

// The saved scrollback files belong to internal/state, which the preview's
// files never reach.
func TestSurfaceAudit_PreviewReadsNoSavedScrollback(t *testing.T) {
	forbidden := map[string]string{
		`"github.com/leeovery/portal/internal/state"`: "saved scrollback",
	}
	files, err := filepath.Glob("*preview*.go")
	if err != nil {
		t.Fatalf("glob preview sources: %v", err)
	}
	var scanned int
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		scanned++
		source := sourceguardtest.PackageSource(t, ".", path)
		for _, imp := range source.File.Imports {
			if what, ok := forbidden[imp.Path.Value]; ok {
				t.Errorf("%s imports %s; the preview reads the session's history, never %s", path, imp.Path.Value, what)
			}
		}
	}
	if scanned == 0 {
		t.Fatalf("no preview production sources matched; the audit scanned nothing")
	}
}

// The history seam is read in one place, whose caller says how much of it: a
// second would be a second way to a preview's body.
func TestSurfaceAudit_ThePreviewReadsHistoryInOnePlace(t *testing.T) {
	var calls []string
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		sourceguardtest.ForEachFuncCall(source.File, func(funcName string, call *ast.CallExpr) bool {
			if sourceguardtest.CalleeName(call) == "History" {
				calls = append(calls, filepath.Base(source.Path)+":"+funcName)
			}
			return true
		})
	}
	if len(calls) != 1 || calls[0] != "preview_history.go:read" {
		t.Errorf("History is called from %v, want exactly once, from previewHistory.read in preview_history.go", calls)
	}
}
