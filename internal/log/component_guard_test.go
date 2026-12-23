package log_test

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

// logComponents is the closed set of names a log line starts with, which a
// search of the log relies on. log-rotate, which this package binds for itself,
// is the one more there is.
var logComponents = []string{
	"aliases", "attach", "bootstrap", "capture", "clean", "daemon", "hooks", "hydrate",
	"process", "projects", "resolve", "restore", "saver", "sessions", "spawn", "theme",
}

// migrationFile's migrationFunc binds the component of the config file it moves,
// a name xdg's ConfigFileID states and this guard reads there.
var migrationFile = filepath.Join("cmd", "config.go")

const migrationFunc = "migrateConfigFile"

func TestLogComponentsAreAClosedSet(t *testing.T) {
	checkLogComponents(t, logComponents)
}

// checkLogComponents reports each component production code names outside
// known, each it names some way this can't read, and each of known it never
// names.
func checkLogComponents(t harnesstest.TestingT, known []string, opts ...sourceguardtest.ScanOption) {
	t.Helper()
	_, sources := sourceguardtest.RepoSources(t, sourceguardtest.NonTestSources, opts...)
	named := map[string]bool{}
	judge := func(site string, name ast.Expr) {
		component, ok := stringLiteral(name)
		switch {
		case !ok:
			t.Errorf("%s names its log component by more than a string literal, so no one can read which it is", site)
		case !slices.Contains(known, component):
			t.Errorf("%s names the log component %q, which is none of the closed set: use one of %s", site, component, strings.Join(known, ", "))
		default:
			named[component] = true
		}
	}
	for _, source := range sources {
		if filepath.Dir(source.Path) != filepath.Join("internal", "log") {
			eachLogComponent(source, judge)
		}
	}
	for _, component := range known {
		if !named[component] {
			t.Errorf("nothing names the log component %q any more; drop it from the closed set", component)
		}
	}
}

// eachLogComponent hands judge every component source names: the argument of
// each log.For, bar the migration's, and each LogComponent a config file is
// given. What names none it could read, a log.For held as a value or a
// ConfigFileID without its fields' names, it hands over whole.
func eachLogComponent(source sourceguardtest.ParsedSource, judge func(site string, name ast.Expr)) {
	logNames := importNames(source.File, "github.com/leeovery/portal/internal/log")
	for _, decl := range source.File.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && source.Path == migrationFile && fn.Name.Name == migrationFunc {
			continue
		}
		called := map[ast.Expr]bool{}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if refersTo(n.Fun, logNames, "For") && len(n.Args) == 1 {
					called[n.Fun] = true
					judge(siteOf(source, n), n.Args[0])
				}
			case *ast.SelectorExpr:
				if refersTo(n, logNames, "For") && !called[n] {
					judge(siteOf(source, n), n)
				}
			case *ast.CompositeLit:
				if isUnkeyedConfigFileID(n) {
					judge(siteOf(source, n), n)
				}
			case *ast.AssignStmt:
				for i, target := range n.Lhs {
					if field, ok := target.(*ast.SelectorExpr); ok && field.Sel.Name == "LogComponent" {
						judge(siteOf(source, field), assignedTo(n, i))
					}
				}
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "LogComponent" {
					judge(siteOf(source, n), n.Value)
				}
			}
			return true
		})
	}
}

// isUnkeyedConfigFileID reports whether lit is a ConfigFileID, inside xdg or
// out, whose fields it doesn't name.
func isUnkeyedConfigFileID(lit *ast.CompositeLit) bool {
	typ := lit.Type
	if sel, ok := typ.(*ast.SelectorExpr); ok {
		typ = sel.Sel
	}
	name, ok := typ.(*ast.Ident)
	if !ok || name.Name != "ConfigFileID" || len(lit.Elts) == 0 {
		return false
	}
	_, keyed := lit.Elts[0].(*ast.KeyValueExpr)
	return !keyed
}

// assignedTo is what assign gives its target at i: a call giving several at
// once is the whole call.
func assignedTo(assign *ast.AssignStmt, i int) ast.Expr {
	if len(assign.Rhs) == len(assign.Lhs) {
		return assign.Rhs[i]
	}
	return assign.Rhs[0]
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	return value, err == nil
}

func TestLogComponentGuard_Rule(t *testing.T) {
	const source = `package fixture

import %s"github.com/leeovery/portal/internal/log"

%s
`
	file := filepath.Join("internal", "saver", "saver.go")
	const migration = "var a = ID{LogComponent: \"saver\"}\nfunc migrateConfigFile(name string) { log.For(name).Info(\"migrate\") }"
	unread := func(line int) string {
		return fmt.Sprintf("%s:%d names its log component by more than a string literal", file, line)
	}
	for _, tc := range []struct {
		name, file, alias, body string
		want                    []string
	}{
		{"it passes a known name", file, "", `var logger = log.For("saver")`, nil},
		{"it reports a name outside the set", file, "", "var a = log.For(\"saver\")\nvar b = log.For(\"savers\")", []string{file + ":6 names the log component \"savers\""}},
		{"it reads the package under the name a file imports it by", file, "plog ", "var a = plog.For(\"saver\")\nvar b = plog.For(\"savers\")", []string{file + ":6 names"}},
		{"it reports a name it can't read", file, "", "var a = log.For(\"saver\")\nvar b = log.For(name)", []string{unread(6)}},
		{"it reports log.For held as a value", file, "", "var a = log.For(\"saver\")\nvar bind = log.For", []string{unread(6)}},
		{"it reads a config file's component", file, "", "var a = log.For(\"saver\")\nvar b = ID{LogComponent: \"savers\"}", []string{file + ":6 names"}},
		{"it reports a config file whose fields go unnamed", file, "", "var a = log.For(\"saver\")\nvar b = xdg.ConfigFileID{\"ENV\", \"file\", \"saver\"}\nvar c = ConfigFileID{\"ENV\", \"file\", \"saver\"}", []string{unread(6), unread(7)}},
		{"it reads a component a config file is given later", file, "", "var a = log.For(\"saver\")\nfunc f() { id.LogComponent = \"savers\" }", []string{file + ":6 names the log component \"savers\""}},
		{"it reports a component given from a call", file, "", "var a = log.For(\"saver\")\nfunc f() { id.LogComponent, err = g() }", []string{unread(6)}},
		{"it passes the migration, whose name the config file states", migrationFile, "", migration, nil},
		{"it exempts no other function of the migration's name", file, "", migration, []string{unread(6)}},
		{"it reports a known name nothing uses", file, "", `var logger = other.For("saver")`, []string{`nothing names the log component "saver"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := stageGuardTree(t, map[string]string{tc.file: fmt.Sprintf(source, tc.alias, tc.body)})
			rec := &harnesstest.Recorder{}
			rec.Run(func() { checkLogComponents(rec, []string{"saver"}, sourceguardtest.Rooted(root)) })
			requireErrors(t, rec, tc.want)
		})
	}
}

func TestLogComponentGuard_FailsWhenItScansNothing(t *testing.T) {
	rec := &harnesstest.Recorder{}
	rec.Run(func() { checkLogComponents(rec, nil, sourceguardtest.Rooted(t.TempDir())) })
	if len(rec.Fatals) != 1 {
		t.Errorf("reported %s, want one fatal", rec.Report())
	}
}

// requireErrors holds rec to one error for each of want, in order, starting
// as it does.
func requireErrors(t *testing.T, rec *harnesstest.Recorder, want []string) {
	t.Helper()
	if len(rec.Fatals) > 0 || len(rec.Errors) != len(want) {
		t.Fatalf("reported %s, want an error for each of %q", rec.Report(), want)
	}
	for i, start := range want {
		if !strings.HasPrefix(rec.Errors[i], start) {
			t.Errorf("error = %q, want it to start %q", rec.Errors[i], start)
		}
	}
}
