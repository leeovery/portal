package tui

import (
	"go/ast"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

func repoRelative(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}

// The preview's body is the session's live history, read through the history
// seam: the one History call in the package asks for all of it, rows 0.
func TestSurfaceAudit_PreviewReadsTheWholeHistoryThroughTheSeam(t *testing.T) {
	var calls []string
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		sourceguardtest.ForEachFuncCall(source.File, func(funcName string, call *ast.CallExpr) bool {
			if sourceguardtest.CalleeName(call) != "History" {
				return true
			}
			where := filepath.Base(source.Path) + ":" + funcName
			calls = append(calls, where)
			if len(call.Args) != 3 {
				t.Errorf("%s calls History with %d arguments, want ctx, name and rows", where, len(call.Args))
				return true
			}
			if rows, ok := call.Args[2].(*ast.BasicLit); !ok || rows.Value != strconv.Itoa(0) {
				t.Errorf("%s asks History for a bounded number of rows; the preview shows the whole history, rows 0", where)
			}
			return true
		})
	}
	if len(calls) != 1 || calls[0] != "preview_history.go:read" {
		t.Errorf("History is called from %v, want exactly once, from previewHistory.read in preview_history.go", calls)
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
