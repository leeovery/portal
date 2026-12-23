package log_test

import (
	"go/ast"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

// exitSites are the files that may name os.Exit, once each, and why. Anywhere
// else it ends the process with no exit marker and the log left open.
var exitSites = map[string]string{
	"main.go":                                      "the portal binary's one exit, once log.Close has run",
	filepath.Join("cmd", "state_common.go"):        "the osExit seam, whose callers each run log.Close first",
	filepath.Join("cmd", "capturetool", "main.go"): "a binary of its own, which logs nothing",
}

func TestOnlyTheSanctionedSitesExitTheProcess(t *testing.T) {
	checkExitSites(t, exitSites)
}

// checkExitSites reports each os.Exit production code names outside sites,
// each a site names past its first, and each site that names none.
func checkExitSites(t harnesstest.TestingT, sites map[string]string, opts ...sourceguardtest.ScanOption) {
	t.Helper()
	_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources, opts...)
	seen := map[string]bool{}
	for _, source := range sources {
		for _, site := range exitsIn(source) {
			reason, sanctioned := sites[source.Path]
			switch {
			case !sanctioned:
				t.Errorf("%s names os.Exit, which writes no exit marker and leaves the log open: return the error to main, or go through cmd's osExit seam", site)
			case seen[source.Path]:
				t.Errorf("%s names os.Exit a second time in %s, which has it once: %s", site, source.Path, reason)
			}
			seen[source.Path] = true
		}
	}
	for path, reason := range sites {
		if !seen[path] {
			t.Errorf("%s names no os.Exit any more; drop its sanction (%s)", path, reason)
		}
	}
}

// exitsIn are the places source names os.Exit, called or not: the seam holds
// it as a value.
func exitsIn(source sourceguardtest.ParsedSource) []string {
	osNames := importNames(source.File, "os")
	var sites []string
	ast.Inspect(source.File, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && refersTo(sel, osNames, "Exit") {
			sites = append(sites, siteOf(source, sel))
		}
		return true
	})
	return sites
}

func TestExitGuard_Rule(t *testing.T) {
	const (
		exits   = "package fixture\n\nimport \"os\"\n\nfunc run() { os.Exit(1) }\n"
		aliased = "package fixture\n\nimport system \"os\"\n\nvar exit = system.Exit\n"
		twice   = "package fixture\n\nimport \"os\"\n\nfunc run() {\n\tos.Exit(1)\n\tos.Exit(2)\n}\n"
		clean   = "package fixture\n\nfunc run() { os.Exit(1) }\n"
	)
	stray := filepath.Join("internal", "saver", "saver.go")
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"it passes a sanctioned site", map[string]string{"main.go": exits}, nil},
		{"it reports a site that has none", map[string]string{"main.go": exits, stray: exits}, []string{stray + ":5 names os.Exit"}},
		{"it reports os.Exit held as a value, under the name the file imports os by", map[string]string{"main.go": exits, stray: aliased}, []string{stray + ":5 names os.Exit"}},
		{"it reports a sanctioned site's second", map[string]string{"main.go": twice}, []string{"main.go:7 names os.Exit a second time"}},
		{"it reports a sanction naming none", map[string]string{"main.go": clean}, []string{"main.go names no os.Exit any more"}},
		{"it leaves tests alone", map[string]string{"main.go": exits, "main_test.go": exits}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := stageGuardTree(t, tc.files)
			rec := &harnesstest.Recorder{}
			rec.Run(func() {
				checkExitSites(rec, map[string]string{"main.go": "the one exit"}, sourceguardtest.Rooted(root))
			})
			requireErrors(t, rec, tc.want)
		})
	}
}

func TestExitGuard_FailsWhenItScansNothing(t *testing.T) {
	rec := &harnesstest.Recorder{}
	rec.Run(func() { checkExitSites(rec, nil, sourceguardtest.Rooted(t.TempDir())) })
	if len(rec.Fatals) != 1 {
		t.Errorf("reported %s, want one fatal", rec.Report())
	}
}
