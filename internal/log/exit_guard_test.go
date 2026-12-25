package log_test

import (
	"go/ast"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

// processEnds are the functions that end the process there and then, by the
// package each is in.
var processEnds = map[string][]string{
	"os":                    {"Exit"},
	"syscall":               {"Exit"},
	"golang.org/x/sys/unix": {"Exit"},
	"log":                   {"Fatal", "Fatalf", "Fatalln"},
}

// exitSites are the files that may name os.Exit, once each, and why. Anywhere
// else it ends the process with no exit marker and the log left open, as the
// rest of processEnds do everywhere.
var exitSites = map[string]string{
	"main.go":                                        "the portal binary's one exit, once log.Close has run",
	filepath.Join("cmd", "state_common.go"):          "the osExit seam, whose callers each run log.Close first",
	filepath.Join("cmd", "capturetool", "main.go"):   "a binary of its own, which logs nothing",
	filepath.Join("cmd", "scratchportal", "main.go"): "a binary of its own, which logs nothing",
}

func TestOnlyTheSanctionedSitesExitTheProcess(t *testing.T) {
	checkExitSites(t, exitSites)
}

// checkExitSites reports each of processEnds production code names, bar one
// os.Exit in each of sites, and each site that names no os.Exit.
func checkExitSites(t harnesstest.TestingT, sites map[string]string, opts ...sourceguardtest.ScanOption) {
	t.Helper()
	_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources, opts...)
	seen := map[string]bool{}
	for _, source := range sources {
		for _, exit := range exitsIn(source) {
			reason, sanctioned := sites[source.Path]
			switch {
			case !sanctioned || exit.name != "os.Exit":
				t.Errorf("%s names %s, which writes no exit marker and leaves the log open: return the error to main, or go through cmd's osExit seam", exit.site, exit.name)
			case seen[source.Path]:
				t.Errorf("%s names os.Exit a second time in %s, which has it once: %s", exit.site, source.Path, reason)
			default:
				seen[source.Path] = true
			}
		}
	}
	for path, reason := range sites {
		if !seen[path] {
			t.Errorf("%s names no os.Exit any more; drop its sanction (%s)", path, reason)
		}
	}
}

// processExit is one place that names a function of processEnds, under its
// package's import path.
type processExit struct{ site, name string }

// exitsIn are the places source names one of processEnds, called or not: the
// seam holds os.Exit as a value.
func exitsIn(source sourceguardtest.ParsedSource) []processExit {
	var exits []processExit
	for pkg, funcs := range processEnds {
		pkgNames := importNames(source.File, pkg)
		ast.Inspect(source.File, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if ok && slices.Contains(funcs, sel.Sel.Name) && refersTo(sel, pkgNames, sel.Sel.Name) {
				exits = append(exits, processExit{siteOf(source, sel), pkg + "." + sel.Sel.Name})
			}
			return true
		})
	}
	return exits
}

func TestExitGuard_Rule(t *testing.T) {
	const (
		exits   = "package fixture\n\nimport \"os\"\n\nfunc run() { os.Exit(1) }\n"
		aliased = "package fixture\n\nimport system \"os\"\n\nvar exit = system.Exit\n"
		twice   = "package fixture\n\nimport \"os\"\n\nfunc run() {\n\tos.Exit(1)\n\tos.Exit(2)\n}\n"
		system  = "package fixture\n\nimport \"syscall\"\n\nfunc run() { syscall.Exit(1) }\n"
		unix    = "package fixture\n\nimport \"golang.org/x/sys/unix\"\n\nfunc run() { unix.Exit(1) }\n"
		fatal   = "package fixture\n\nimport \"log\"\n\nfunc run() {\n\tlog.Fatal(1)\n\tlog.Fatalf(\"%d\", 1)\n\tlog.Fatalln(1)\n}\n"
		ours    = "package fixture\n\nimport \"github.com/leeovery/portal/internal/log\"\n\nfunc run() { log.Fatal(1) }\n"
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
		{"it reports syscall.Exit", map[string]string{"main.go": exits, stray: system}, []string{stray + ":5 names syscall.Exit"}},
		{"it reports unix.Exit", map[string]string{"main.go": exits, stray: unix}, []string{stray + ":5 names golang.org/x/sys/unix.Exit"}},
		{"it reports the standard library's log.Fatal family", map[string]string{"main.go": exits, stray: fatal}, []string{stray + ":6 names log.Fatal,", stray + ":7 names log.Fatalf,", stray + ":8 names log.Fatalln,"}},
		{"it takes no other package named log for the standard one", map[string]string{"main.go": exits, stray: ours}, nil},
		{"it reports another way out of a sanctioned site", map[string]string{"main.go": system}, []string{"main.go:5 names syscall.Exit", "main.go names no os.Exit any more"}},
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
