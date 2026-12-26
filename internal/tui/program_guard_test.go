package tui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

const bubbleTeaPath = "charm.land/bubbletea/v2"

var programFile = filepath.Join("internal", "tui", "program.go")

// programMakers are Bubble Tea's names that only tui.NewProgram may use: a
// program made or paced anywhere else could run at another frame rate.
var programMakers = []string{"NewProgram", "WithFPS"}

func TestOnlyNewProgramMakesAProgram(t *testing.T) {
	_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources)
	runProgramGuard(t, sources)
}

func runProgramGuard(t harnesstest.TestingT, sources []sourceguardtest.ParsedSource) {
	t.Helper()
	allowed := map[string]bool{}
	for _, source := range sources {
		local := bubbleTeaName(source.File)
		if local == "." {
			t.Errorf("%s imports Bubble Tea with a dot, which hides a program made there", source.Path)
		}
		ast.Inspect(source.File, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || !slices.Contains(programMakers, sel.Sel.Name) {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || local == "" || pkg.Name != local {
				return true
			}
			if source.Path == programFile {
				allowed[sel.Sel.Name] = true
				return true
			}
			t.Errorf("%s uses Bubble Tea's %s: start the program through tui.NewProgram, so every one runs at its frame rate", source.Position(sel.Pos()), sel.Sel.Name)
			return true
		})
	}
	for _, name := range programMakers {
		if !allowed[name] {
			t.Errorf("%s doesn't use Bubble Tea's %s, so this guard proves nothing", programFile, name)
		}
	}
}

// A quit anywhere else would leave the picker acting on what is typed behind it.
func TestOnlyLeavingQuitsThePicker(t *testing.T) {
	const leaving = "leaving.go"
	quits := map[string]int{}
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		local := bubbleTeaName(source.File)
		ast.Inspect(source.File, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Quit" && sel.Sel.Name != "QuitMsg" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || local == "" || pkg.Name != local {
				return true
			}
			if quits[filepath.Base(source.Path)]++; filepath.Base(source.Path) != leaving {
				t.Errorf("%s quits Bubble Tea itself: use Model.quit, after which no key acts", source.Position(sel.Pos()))
			}
			return true
		})
	}
	if quits[leaving] == 0 {
		t.Errorf("%s doesn't quit Bubble Tea, so this guard proves nothing", leaving)
	}
}

// bubbleTeaName is the name file refers to Bubble Tea by, empty when it doesn't
// import it.
func bubbleTeaName(file *ast.File) string {
	for _, spec := range file.Imports {
		if path, err := strconv.Unquote(spec.Path.Value); err != nil || path != bubbleTeaPath {
			continue
		}
		if spec.Name != nil {
			return spec.Name.Name
		}
		return "tea"
	}
	return ""
}

func TestProgramGuard_FailurePaths(t *testing.T) {
	const bubbleTea = `import tea "` + bubbleTeaPath + "\"\n"
	const newProgram = "package tui\n" + bubbleTea + "var _ = tea.NewProgram(nil, tea.WithFPS(120))\n"

	tests := []struct {
		name       string
		here, open string
		want       int
	}{
		{"passes a program made by tui.NewProgram alone", newProgram, "package cmd\nvar _ = tui.NewProgram(nil)\n", 0},
		{"reports one made elsewhere", newProgram, "package cmd\n" + bubbleTea + "var _ = tea.NewProgram(nil)\n", 1},
		{"reports one made under another import name", newProgram, "package cmd\nimport bt \"" + bubbleTeaPath + "\"\nvar make = bt.NewProgram\n", 1},
		{"reports a frame rate set elsewhere", newProgram, "package cmd\n" + bubbleTea + "var _ = tui.NewProgram(nil, tea.WithFPS(60))\n", 1},
		{"reports a dot import", newProgram, "package cmd\nimport . \"" + bubbleTeaPath + "\"\nvar _ = NewProgram(nil)\n", 1},
		{"reports each name tui.NewProgram has stopped using", "package tui\n", "package cmd\n", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &harnesstest.Recorder{}
			runProgramGuard(rec, []sourceguardtest.ParsedSource{
				parsedFixture(t, programFile, tt.here),
				parsedFixture(t, filepath.Join("cmd", "open.go"), tt.open),
			})
			if len(rec.Errors) != tt.want {
				t.Errorf("errors = %q, want %d", rec.Errors, tt.want)
			}
		})
	}
}

func parsedFixture(t *testing.T, path, src string) sourceguardtest.ParsedSource {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, sourceguardtest.ParseMode)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return sourceguardtest.ParsedSource{Path: path, Fset: fset, File: file}
}
