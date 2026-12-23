package sourceguardtest_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

const (
	adaptersPkg   = "github.com/leeovery/portal/internal/spawn"
	adapterPoison = "PoisonAdaptersForTest"
)

// A package whose tests link the terminal adapters can ask the developer's own
// terminal for a window, detection walking a test's ancestry to it whatever the
// environment says. Whether they would isn't for a guard to work out: each one
// poisons them.
func TestEveryPackageWhoseTestsLinkTheAdaptersPoisonsThem(t *testing.T) {
	checkAdapterPoison(t, sourceguardtest.ProjectRoot(t), adaptersPkg)
}

// checkAdapterPoison reports each package of the module at root whose tests
// link adapters, in either lane, with no TestMain that poisons them in both.
func checkAdapterPoison(t harnesstest.TestingT, root, adapters string) {
	t.Helper()
	linking := map[string]string{}
	for _, lane := range sourceguardtest.Lanes() {
		listed := sourceguardtest.ModulePackages(t, root, lane)
		if len(listed) == 0 {
			return
		}
		for _, pkg := range testsLinking(t, listed, adapters) {
			linking[pkg.ImportPath] = pkg.Dir
		}
	}
	if len(linking) == 0 {
		t.Fatalf("no package's tests link %s, so the guard would pass by having stopped looking", adapters)
		return
	}
	for path, dir := range linking {
		if !poisonsAdapters(t, dir) {
			t.Errorf("%s's tests link %s, and no TestMain of theirs calls %s in both lanes: without it one of them can open a window in the developer's terminal", path, adapters, adapterPoison)
		}
	}
}

// testsLinking are the packages of listed holding tests whose binary links
// target: as the package itself, through what it imports, or through what
// its tests do.
func testsLinking(t harnesstest.TestingT, listed []sourceguardtest.ListedPackage, target string) []sourceguardtest.ListedPackage {
	t.Helper()
	links := map[string]bool{}
	for _, pkg := range listed {
		links[pkg.ImportPath] = pkg.ImportPath == target || slices.Contains(pkg.Deps, target)
	}
	return slices.DeleteFunc(slices.Clone(listed), func(pkg sourceguardtest.ListedPackage) bool {
		tests := testFilesOf(t, pkg.Dir)
		if len(tests) == 0 {
			return true
		}
		return !links[pkg.ImportPath] && !slices.ContainsFunc(tests, func(source sourceguardtest.ParsedSource) bool {
			return slices.ContainsFunc(source.File.Imports, func(imp *ast.ImportSpec) bool {
				path, _ := strconv.Unquote(imp.Path.Value)
				return links[path]
			})
		})
	})
}

func testFilesOf(t harnesstest.TestingT, dir string) []sourceguardtest.ParsedSource {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatalf("list %s's tests: %v", dir, err)
		return nil
	}
	if len(paths) == 0 {
		return nil
	}
	return sourceguardtest.ParseSources(t, paths)
}

// poisonsAdapters reports whether a TestMain in dir, built in both lanes,
// poisons the adapters.
func poisonsAdapters(t harnesstest.TestingT, dir string) bool {
	t.Helper()
	poisoned := false
	for _, source := range testFilesOf(t, dir) {
		if !builtInBothLanes(source.File) {
			continue
		}
		sourceguardtest.ForEachFuncCall(source.File, func(funcName string, call *ast.CallExpr) bool {
			poisoned = poisoned || funcName == "TestMain" && sourceguardtest.CalleeName(call) == adapterPoison
			return !poisoned
		})
	}
	return poisoned
}

func builtInBothLanes(file *ast.File) bool {
	expr, stated := sourceguardtest.BuildConstraint(file)
	return !stated || sourceguardtest.SatisfiedWith(expr, sourceguardtest.IntegrationTag) &&
		sourceguardtest.SatisfiedWithout(expr, sourceguardtest.IntegrationTag)
}

func TestAdapterPoisonGuard_Rule(t *testing.T) {
	const (
		poisons = "import (\n\t\"testing\"\n\n\t\"fixture/spawn\"\n)\n\nfunc TestMain(*testing.M) { spawn.PoisonAdaptersForTest() }\n"
		imports = "import _ \"fixture/spawn\"\n"
		plain   = "func helper() {}\n"
	)
	picker := map[string]string{"picker/picker.go": "package picker\n\n" + imports}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"it passes a package that poisons them", map[string]string{"picker/main_test.go": "package picker\n\n" + poisons}, nil},
		{"it reports one that links them itself", map[string]string{"picker/a_test.go": "package picker\n\n" + plain}, []string{"fixture/picker"}},
		{"it reports one that links them through another package", map[string]string{
			"picker/main_test.go": "package picker\n\n" + poisons,
			"cmd/cmd.go":          "package cmd\n\nimport _ \"fixture/picker\"\n",
			"cmd/a_test.go":       "package cmd\n\n" + plain,
		}, []string{"fixture/cmd"}},
		{"it reports one whose tests alone link them", map[string]string{
			"picker/main_test.go": "package picker\n\n" + poisons,
			"tool/tool.go":        "package tool\n",
			"tool/a_test.go":      "package tool_test\n\nimport _ \"fixture/picker\"\n",
		}, []string{"fixture/tool"}},
		{"it reports a poison only the integration lane builds", map[string]string{"picker/main_test.go": "//go:build integration\n\npackage picker\n\n" + poisons}, []string{"fixture/picker"}},
		{"it reports a poison no TestMain calls", map[string]string{"picker/a_test.go": "package picker\n\nimport \"fixture/spawn\"\n\nfunc helper() { spawn.PoisonAdaptersForTest() }\n"}, []string{"fixture/picker"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := stageModule(t, picker, tc.files)
			rec := &harnesstest.Recorder{}
			rec.Run(func() { checkAdapterPoison(rec, root, "fixture/spawn") })

			if len(rec.Fatals) > 0 || len(rec.Errors) != len(tc.want) {
				t.Fatalf("reported %s, want an error for each of %q", rec.Report(), tc.want)
			}
			for i, pkg := range tc.want {
				if !strings.HasPrefix(rec.Errors[i], pkg+"'s tests") {
					t.Errorf("error = %q, want it to name %s", rec.Errors[i], pkg)
				}
			}
		})
	}
}

func TestAdapterPoisonGuard_FailsWhenNothingLinksTheAdapters(t *testing.T) {
	root := stageModule(t)
	rec := &harnesstest.Recorder{}
	rec.Run(func() { checkAdapterPoison(rec, root, "fixture/spawn") })
	if len(rec.Fatals) != 1 {
		t.Errorf("reported %s, want one fatal", rec.Report())
	}
}

// stageModule stages the module fixture: a package of adapters with no tests
// of its own, and the files given by their paths.
func stageModule(t *testing.T, files ...map[string]string) string {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		"go.mod":         "module fixture\n",
		"spawn/spawn.go": "package spawn\n\nfunc PoisonAdaptersForTest() {}\n",
	}
	for _, set := range append([]map[string]string{base}, files...) {
		for name, body := range set {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("stage %s: %v", name, err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatalf("stage %s: %v", name, err)
			}
		}
	}
	return root
}
