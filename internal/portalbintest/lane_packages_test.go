package portalbintest_test

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

// laneScript runs the integration lane. It names each package holding an
// integration-tagged test, rather than run every other package's unit tests
// over again, so a package that gains its first is never run until the script
// names it.
const laneScript = "scripts/integration-lane"

func TestTheIntegrationLaneNamesEveryPackageHoldingAnIntegrationTest(t *testing.T) {
	root, sources := sourceguardtest.RepoSources(t, sourceguardtest.TestSources)
	script, err := os.ReadFile(filepath.Join(root, laneScript))
	if err != nil {
		t.Fatal(err)
	}

	unnamed, idle := judgeLanePackages(string(script), sources)

	for _, pkg := range unnamed {
		t.Errorf("%s holds an integration-tagged test, but %s never runs it: name it there", pkg, laneScript)
	}
	for _, pkg := range idle {
		t.Errorf("%s names %s, which holds no integration-tagged test: take it out", laneScript, pkg)
	}
}

// judgeLanePackages compares the ./ packages script's go test runs with those
// holding one of sources only the integration lane compiles: unnamed are the
// holders it leaves out, idle those it names for nothing, a pattern among them.
func judgeLanePackages(script string, sources []sourceguardtest.ParsedSource) (unnamed, idle []string) {
	named := lanePackages(script)
	var holders []string
	for _, source := range sources {
		pkg := "./" + path.Dir(filepath.ToSlash(source.Path))
		if onlyInIntegrationLane(source) && !slices.Contains(holders, pkg) {
			holders = append(holders, pkg)
		}
	}
	return without(holders, named), without(named, holders)
}

// lanePackages is the ./ packages script's go test command names, read as far
// as a shell reads it: over each line that ends in a backslash, up to the first
// that doesn't, or that holds a comment, whose backslash continues nothing.
func lanePackages(script string) []string {
	var named []string
	reading := false
	for line := range strings.Lines(script) {
		line = strings.TrimSuffix(line, "\n")
		reading = reading || strings.HasPrefix(line, "exec go test ")
		if !reading {
			continue
		}
		for word := range strings.FieldsSeq(line) {
			if strings.HasPrefix(word, "#") {
				return named
			}
			if strings.HasPrefix(word, "./") {
				named = append(named, word)
			}
		}
		if !strings.HasSuffix(line, `\`) {
			return named
		}
	}
	return named
}

func without(all, drop []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(s string) bool { return slices.Contains(drop, s) })
}

// onlyInIntegrationLane reports whether the integration lane compiles source
// and the unit lane doesn't.
func onlyInIntegrationLane(source sourceguardtest.ParsedSource) bool {
	expr, stated := sourceguardtest.BuildConstraint(source.File)
	return stated && !compiledInUnitLane(source.File) && sourceguardtest.SatisfiedWithout(expr)
}

func TestLanePackages(t *testing.T) {
	sources := []sourceguardtest.ParsedSource{
		stageSource(t, "cmd/open_test.go", "package cmd\n"),
		stageSource(t, "cmd/open_integration_test.go", "//go:build integration\n\npackage cmd\n"),
		stageSource(t, "internal/tui/model_test.go", "package tui\n"),
		stageSource(t, "internal/state/sandbox_prod_test.go", "//go:build !integration\n\npackage state\n"),
	}

	for _, tc := range []struct {
		name, script  string
		unnamed, idle []string
	}{
		{name: "it passes a script naming the packages that hold one", script: "exec go test ./cmd # ./internal/tui"},
		{name: "it reports a package that holds one, unnamed", script: "exec go test ./internal", unnamed: []string{"./cmd"}, idle: []string{"./internal"}},
		{name: "it reads the command over its continued lines", script: "cd ..\nexec go test -p 1 \"$@\" \\\n    ./cmd\n"},
		{name: "it reports a package a comment in the list cuts off", script: "exec go test \\\n    # the rest \\\n    ./cmd\n", unnamed: []string{"./cmd"}},
		{name: "it reports a package past a line that ends the command", script: "exec go test -p 1\n    ./cmd\n", unnamed: []string{"./cmd"}},
		{name: "it reports a package only a comment names", script: "# exec go test ./cmd\n", unnamed: []string{"./cmd"}},
		{name: "it reports a package named that holds none", script: "exec go test ./cmd ./internal/state", idle: []string{"./internal/state"}},
		{name: "it takes no pattern for the packages it covers", script: "exec go test ./...", unnamed: []string{"./cmd"}, idle: []string{"./..."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unnamed, idle := judgeLanePackages(tc.script, sources)
			if !slices.Equal(unnamed, tc.unnamed) || !slices.Equal(idle, tc.idle) {
				t.Errorf("unnamed %v, idle %v; want %v and %v", unnamed, idle, tc.unnamed, tc.idle)
			}
		})
	}
}
