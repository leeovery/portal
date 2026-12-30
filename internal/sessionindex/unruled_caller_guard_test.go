package sessionindex_test

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

const (
	modulePath          = "github.com/leeovery/portal"
	sessionindexPkgPath = modulePath + "/internal/sessionindex"
)

// unruledCaller is a place a change the claim rule never judges may be made
// from: a package-level function of a package, or anywhere in the package when
// fn is empty.
type unruledCaller struct{ pkg, fn string }

// Remove, Restored, Owe, Hydrated, Sleep and Wake change an entry with no claim
// rule consulted: Remove drops one, Restored adopts whatever creation an entry
// records, Owe and Sleep keep one from every drop, Hydrated ends the restore
// that kept it, and Wake takes back that it was left asleep. Anywhere else, the
// first two would stand for a replace the rule never judged, Owe and Sleep
// would bring back a session the saver saw end, Hydrated would let a session
// whose helper never finished its replay be dropped as the user's close, and Wake
// one that a snooze has ended. Remove's caller is the saver's drop of a session
// that ended. Restored's is restore. Owe's are restore and the saver's marking of
// a mass vanish, which it takes for a crash. Hydrated's is the hydrate helper's
// claim. Sleep's is the snooze, before it ends the session. Wake's are that
// snooze and the saver's poll, each of which has asked the session.
//
// Kill, Reopen and DeleteKilled are all that touch the killed: Kill puts a
// session out of reach of everything but its user, Reopen brings one back, and
// DeleteKilled ends it for good. Kill's caller is the kill, once the session has
// ended. Reopen's is the restore of one its user opened. DeleteKilled's are the
// user's own delete and the saver's, once its time is up.
var unruledCallers = map[string][]unruledCaller{
	"Remove":   {{pkg: modulePath + "/internal/saver", fn: "drop"}},
	"Restored": {{pkg: modulePath + "/internal/restore"}},
	"Owe": {
		{pkg: modulePath + "/internal/restore"},
		{pkg: modulePath + "/internal/saver", fn: "owe"},
	},
	"Hydrated": {{pkg: modulePath + "/cmd", fn: "claimCreation"}},
	"Sleep":    {{pkg: modulePath + "/internal/snooze"}},
	"Wake": {
		{pkg: modulePath + "/internal/snooze"},
		{pkg: modulePath + "/internal/saver", fn: "(*Saver).settleAsleep"},
	},
	"Kill":   {{pkg: modulePath + "/internal/snooze", fn: "(*snooze).moveToKilled"}},
	"Reopen": {{pkg: modulePath + "/internal/restore", fn: "(*run).reopen"}},
	"DeleteKilled": {
		{pkg: modulePath + "/cmd", fn: "(pickerKiller).DeleteKilled"},
		{pkg: modulePath + "/internal/saver", fn: "(*Saver).DeletePast"},
	},
}

// guardLane is a build the guard scans.
type guardLane struct {
	name string
	opts []sourceguardtest.DepsOption
}

// guardLanes are the host's build and linux's, each with and without the
// integration tag, so no file behind a platform or a tag escapes the guard.
var guardLanes = []guardLane{
	{name: "the host build"},
	{name: "the host build with the integration tag", opts: []sourceguardtest.DepsOption{sourceguardtest.WithBuildTags(sourceguardtest.IntegrationTag)}},
	{name: "linux", opts: []sourceguardtest.DepsOption{sourceguardtest.ForGOOS("linux")}},
	{name: "linux with the integration tag", opts: []sourceguardtest.DepsOption{sourceguardtest.ForGOOS("linux"), sourceguardtest.WithBuildTags(sourceguardtest.IntegrationTag)}},
}

func TestUnruledChanges_ComeOnlyFromTheirNamedCallers(t *testing.T) {
	methods := unruledMethods(t)
	for _, lane := range guardLanes {
		t.Run(lane.name, func(t *testing.T) {
			runUnruledCallerGuard(t, methods, sessionindexDependents(t, lane))
		})
	}
}

func TestUnruledCallerGuard_Lanes(t *testing.T) {
	var names []string
	for _, lane := range guardLanes {
		names = append(names, lane.name)
	}
	want := []string{"the host build", "the host build with the integration tag", "linux", "linux with the integration tag"}
	if !slices.Equal(names, want) {
		t.Errorf("lanes = %v, want %v", names, want)
	}
}

func TestUnruledCallerGuard_Rule(t *testing.T) {
	methods := unruledMethods(t)
	checker := sourceguardtest.NewTypeChecker(t, filepath.Join(sourceguardtest.ProjectRoot(t), "internal", "state"))
	const reaches = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

var remove = (*sessionindex.Index).Remove

func drop(idx *sessionindex.Index) {
	func() { idx.Remove("a") }()
}

func elsewhere(idx *sessionindex.Index) {
	idx.Restored(sessionindex.Entry{Name: "a"}, at, 0)
	remove := idx.Remove
	_ = remove
}
`
	const embeds = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

type wrapped struct{ *sessionindex.Index }

func elsewhere(w wrapped) { w.Remove("a") }
`
	const viaInterface = `package fixture

import (
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

type remover interface {
	Remove(name string) bool
	Other()
}

type restorer interface {
	Restored(sessionindex.Entry, time.Time, int) bool
}

func elsewhere(r remover, s restorer) {
	r.Remove("a")
	s.Restored(sessionindex.Entry{Name: "a"}, at, 0)
}
`
	const viaConstraint = `package fixture

import (
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

func restore[T interface {
	Restored(sessionindex.Entry, time.Time, int) bool
}](x T) {
	x.Restored(sessionindex.Entry{Name: "a"}, at, 0)
}
`
	const savesDrop = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

func drop(idx *sessionindex.Index, names []string) {
	for _, name := range names {
		idx.Remove(name)
	}
}

func claim(idx *sessionindex.Index) {
	idx.Remove("a")
}
`
	const owes = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

func owe(idx *sessionindex.Index, names []string) {
	for _, name := range names {
		idx.Owe(name, at)
	}
}

func mark(idx *sessionindex.Index) {
	idx.Owe("a", at)
}
`
	const sleeps = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

type Saver struct{}

func (s *Saver) settleAsleep(idx *sessionindex.Index) {
	idx.Wake("a", at, 0, sessionindex.Rule{})
}

func elsewhere(idx *sessionindex.Index) {
	idx.Sleep("a", at, 0, at)
	idx.Wake("a", at, 0, sessionindex.Rule{})
}
`
	const hydrates = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

func claimCreation(idx *sessionindex.Index) {
	func() { idx.Hydrated("a", at, 0) }()
}

func elsewhere(idx *sessionindex.Index) {
	idx.Hydrated("a", at, 0)
}
`
	const kills = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

type (
	snooze       struct{}
	run          struct{}
	pickerKiller struct{}
	Saver        struct{}
)

func (s *snooze) moveToKilled(idx *sessionindex.Index)    { idx.Kill(sessionindex.Entry{}, at) }
func (r *run) reopen(idx *sessionindex.Index)             { idx.Reopen(sessionindex.Killed{}) }
func (k pickerKiller) DeleteKilled(idx *sessionindex.Index) { idx.DeleteKilled("a", at) }
func (s *Saver) DeletePast(idx *sessionindex.Index)       { idx.DeleteKilled("a", at) }
`
	killReaches := map[string]string{
		"kill":   "fixture.go:12: Kill in (*snooze).moveToKilled",
		"reopen": "fixture.go:13: Reopen in (*run).reopen",
		"delete": "fixture.go:14: DeleteKilled in (pickerKiller).DeleteKilled",
		"past":   "fixture.go:15: DeleteKilled in (*Saver).DeletePast",
	}
	const methodNamedAsAllowed = `package fixture

import "github.com/leeovery/portal/internal/sessionindex"

type dropper struct{}

func (dropper) drop(idx *sessionindex.Index) { idx.Remove("a") }
`
	const unrelated = `package fixture

import "os"

type store struct{}

func (store) Remove(string) bool { return false }
func (store) Restored(string) bool { return false }

type remover interface{ Remove(string) error }

func elsewhere(s store, r remover) {
	_ = os.Remove("a")
	s.Remove("a")
	s.Restored("a")
	_ = r.Remove("a")
}
`
	for _, tc := range []struct {
		name, pkg, src string
		want           []string
	}{
		{
			name: "it reports a reach for either from a package not named, however it is spelled",
			pkg:  modulePath + "/internal/capture", src: reaches,
			want: []string{
				"fixture.go:5: Remove at package level",
				"fixture.go:8: Remove in drop",
				"fixture.go:12: Restored in elsewhere",
				"fixture.go:13: Remove in elsewhere",
			},
		},
		{
			name: "it allows Remove from the saver's drop alone, however another spells it",
			pkg:  modulePath + "/internal/saver", src: reaches,
			want: []string{
				"fixture.go:5: Remove at package level",
				"fixture.go:12: Restored in elsewhere",
				"fixture.go:13: Remove in elsewhere",
			},
		},
		{
			name: "it allows Remove from the saver's drop alone in internal/saver",
			pkg:  modulePath + "/internal/saver", src: savesDrop,
			want: []string{"fixture.go:12: Remove in claim"},
		},
		{
			name: "it allows a method named drop nothing, only the package-level func",
			pkg:  modulePath + "/internal/saver", src: methodNamedAsAllowed,
			want: []string{"fixture.go:7: Remove in (dropper).drop"},
		},
		{
			name: "it allows internal/state neither",
			pkg:  modulePath + "/internal/state", src: reaches,
			want: []string{
				"fixture.go:5: Remove at package level",
				"fixture.go:8: Remove in drop",
				"fixture.go:12: Restored in elsewhere",
				"fixture.go:13: Remove in elsewhere",
			},
		},
		{
			name: "it allows Restored anywhere in internal/restore",
			pkg:  modulePath + "/internal/restore", src: reaches,
			want: []string{
				"fixture.go:5: Remove at package level",
				"fixture.go:8: Remove in drop",
				"fixture.go:13: Remove in elsewhere",
			},
		},
		{
			name: "it reports Owe from a package not named",
			pkg:  modulePath + "/cmd", src: owes,
			want: []string{"fixture.go:7: Owe in owe", "fixture.go:12: Owe in mark"},
		},
		{
			name: "it allows Owe from the saver's owe alone in internal/saver",
			pkg:  modulePath + "/internal/saver", src: owes,
			want: []string{"fixture.go:12: Owe in mark"},
		},
		{
			name: "it allows Owe anywhere in internal/restore",
			pkg:  modulePath + "/internal/restore", src: owes,
		},
		{
			name: "it allows Hydrated from the hydrate helper's claimCreation alone in cmd",
			pkg:  modulePath + "/cmd", src: hydrates,
			want: []string{"fixture.go:10: Hydrated in elsewhere"},
		},
		{
			name: "it reports Hydrated from a package not named, restore's and the saver's among them",
			pkg:  modulePath + "/internal/restore", src: hydrates,
			want: []string{"fixture.go:6: Hydrated in claimCreation", "fixture.go:10: Hydrated in elsewhere"},
		},
		{
			name: "it allows Sleep and Wake anywhere in internal/snooze",
			pkg:  modulePath + "/internal/snooze", src: sleeps,
		},
		{
			name: "it allows Wake from the poll's settleAsleep alone in internal/saver, and Sleep nowhere there",
			pkg:  modulePath + "/internal/saver", src: sleeps,
			want: []string{"fixture.go:12: Sleep in elsewhere", "fixture.go:13: Wake in elsewhere"},
		},
		{
			name: "it reports Sleep and Wake from a package not named",
			pkg:  modulePath + "/cmd", src: sleeps,
			want: []string{
				"fixture.go:8: Wake in (*Saver).settleAsleep",
				"fixture.go:12: Sleep in elsewhere",
				"fixture.go:13: Wake in elsewhere",
			},
		},
		{
			name: "it allows Kill from the snooze's move to the killed alone",
			pkg:  modulePath + "/internal/snooze", src: kills,
			want: []string{killReaches["reopen"], killReaches["delete"], killReaches["past"]},
		},
		{
			name: "it allows Reopen from restore's alone, so nothing but an open of a killed session brings it back",
			pkg:  modulePath + "/internal/restore", src: kills,
			want: []string{killReaches["kill"], killReaches["delete"], killReaches["past"]},
		},
		{
			name: "it allows DeleteKilled from the user's own delete alone in cmd",
			pkg:  modulePath + "/cmd", src: kills,
			want: []string{killReaches["kill"], killReaches["reopen"], killReaches["past"]},
		},
		{
			name: "it allows DeleteKilled from the saver's look at whose time is up alone in internal/saver",
			pkg:  modulePath + "/internal/saver", src: kills,
			want: []string{killReaches["kill"], killReaches["reopen"], killReaches["delete"]},
		},
		{
			name: "it reports a Remove promoted through an embedded index",
			pkg:  modulePath + "/cmd", src: embeds,
			want: []string{"fixture.go:7: Remove in elsewhere"},
		},
		{
			name: "it reports a call through an interface method an Index satisfies by name and signature",
			pkg:  modulePath + "/cmd", src: viaInterface,
			want: []string{
				"fixture.go:19: Remove through an interface in elsewhere",
				"fixture.go:20: Restored through an interface in elsewhere",
			},
		},
		{
			name: "it reports a call through a generic constraint",
			pkg:  modulePath + "/cmd", src: viaConstraint,
			want: []string{"fixture.go:12: Restored through an interface in restore"},
		},
		{
			name: "it allows an interface method through restore's package, as the method itself",
			pkg:  modulePath + "/internal/restore", src: viaConstraint,
		},
		{
			name: "it ignores methods of the same names on other types, and interface methods of other signatures",
			pkg:  modulePath + "/cmd", src: unrelated,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := checker.Sources(t, map[string]string{"fixture.go": tc.src, "at.go": "package fixture\n\nimport \"time\"\n\nvar at time.Time\n"})
			fixture.Path = tc.pkg

			if got := unruledReaches(methods, fixture); !slices.Equal(got, tc.want) {
				t.Errorf("reaches = %v\nwant %v", got, tc.want)
			}
		})
	}
}

// A guard that scanned no package would report a clean tree forever.
func TestUnruledCallerGuard_FatalsWhenItScansNothing(t *testing.T) {
	recorder := &harnesstest.Recorder{}
	recorder.Run(func() { runUnruledCallerGuard(recorder, unruledMethods(t), nil) })

	if len(recorder.Fatals) != 1 {
		t.Fatalf("a scan of no packages reported %d fatals, want 1: %v", len(recorder.Fatals), recorder.Fatals)
	}
}

func runUnruledCallerGuard(t harnesstest.TestingT, methods map[string]string, scanned []sourceguardtest.TypedPackage) {
	t.Helper()
	if len(scanned) == 0 {
		t.Fatalf("no package depending on %s was scanned, so the guard would pass by having stopped looking", sessionindexPkgPath)
		return
	}
	for _, pkg := range scanned {
		for _, reach := range unruledReaches(methods, pkg) {
			t.Errorf("%s: %s; only its named callers may change an entry the claim rule never judges", pkg.Path, reach)
		}
	}
}

// unruledMethods gives each Index method unruledCallers bounds its signature's
// shape, read from the package's own declaration of it.
func unruledMethods(t harnesstest.TestingT) map[string]string {
	t.Helper()
	pkg := sourceguardtest.NewTypeChecker(t, filepath.Join(sourceguardtest.ProjectRoot(t), "internal", "sessionindex")).Package(t)
	shapes := map[string]string{}
	for _, source := range pkg.Sources {
		for _, decl := range source.File.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || unruledCallers[fd.Name.Name] == nil || receiverName(fd) != "*Index" {
				continue
			}
			if fn, ok := pkg.Object(fd.Name).(*types.Func); ok {
				shapes[fd.Name.Name] = shape(fn.Signature(), fn.Pkg())
			}
		}
	}
	if len(shapes) != len(unruledCallers) {
		t.Fatalf("found the Index methods %v, want every one of %d the guard bounds", shapes, len(unruledCallers))
	}
	return shapes
}

// unruledReaches reports each "<file>:<line>: <method> in <func>" where pkg's
// sources reach a method of unruledCallers from outside the callers named for it: called, taken as a value or a method expression,
// promoted through an embedded index, or reached through an interface or a
// constraint whose method of the name has the Index method's signature. Each
// is judged by the object an identifier uses rather than by how the source
// spelled it.
func unruledReaches(methods map[string]string, pkg sourceguardtest.TypedPackage) []string {
	var found []string
	for _, source := range pkg.Sources {
		for _, decl := range source.File.Decls {
			fn := funcName(decl)
			ast.Inspect(decl, func(n ast.Node) bool {
				ident, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				method, how := unruledMethod(methods, pkg.Info.Uses[ident])
				if method == "" || callerAllowed(method, pkg.Path, fn) {
					return true
				}
				where := "at package level"
				if fn != "" {
					where = "in " + fn
				}
				found = append(found, fmt.Sprintf("%s:%d: %s%s %s", filepath.Base(source.Path), source.Position(ident.Pos()).Line, method, how, where))
				return true
			})
		}
	}
	return found
}

// funcName names the function decl declares, a method by its receiver, so no
// method answers to a package-level function's name; empty for any other
// declaration.
func funcName(decl ast.Decl) string {
	fd, ok := decl.(*ast.FuncDecl)
	switch {
	case !ok:
		return ""
	case fd.Recv == nil:
		return fd.Name.Name
	}
	return "(" + receiverName(fd) + ")." + fd.Name.Name
}

func receiverName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	return types.ExprString(fd.Recv.List[0].Type)
}

// unruledMethod names the Index method of methods obj is or stands for, with
// how it does, empty for any other object.
func unruledMethod(methods map[string]string, obj types.Object) (method, how string) {
	fn, ok := obj.(*types.Func)
	if !ok {
		return "", ""
	}
	if _, bounded := methods[fn.Name()]; bounded && fn.FullName() == "(*"+sessionindexPkgPath+".Index)."+fn.Name() {
		return fn.Name(), ""
	}
	if want, bounded := methods[fn.Name()]; bounded && isInterfaceMethod(fn) && shape(fn.Signature(), nil) == want {
		return fn.Name(), " through an interface"
	}
	return "", ""
}

func isInterfaceMethod(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	return recv != nil && types.IsInterface(recv.Type())
}

// shape renders sig's parameter and result types, packages by import path and
// without names, so a method and an interface's can be compared across
// type-checks. A type-check of sessionindex's own sources knows it by its name
// alone, so own, when given, is that package, rendered by its import path.
func shape(sig *types.Signature, own *types.Package) string {
	qualifier := func(p *types.Package) string {
		if p == own {
			return sessionindexPkgPath
		}
		return p.Path()
	}
	render := func(tuple *types.Tuple) string {
		var rendered []string
		for v := range tuple.Variables() {
			rendered = append(rendered, types.TypeString(v.Type(), qualifier))
		}
		return "(" + strings.Join(rendered, ", ") + ")"
	}
	variadic := ""
	if sig.Variadic() {
		variadic = "..."
	}
	return render(sig.Params()) + variadic + render(sig.Results())
}

func callerAllowed(method, pkg, fn string) bool {
	return slices.ContainsFunc(unruledCallers[method], func(c unruledCaller) bool {
		return c.pkg == pkg && (c.fn == "" || c.fn == fn)
	})
}

// sessionindexDependents type-checks every package of the module whose build
// in lane depends on sessionindex, directly or not: a method is reached through
// any value of the type, imported or handed over.
func sessionindexDependents(t *testing.T, lane guardLane) []sourceguardtest.TypedPackage {
	t.Helper()
	root := sourceguardtest.ProjectRoot(t)
	var paths []string
	for _, listed := range sourceguardtest.ModulePackages(t, root, lane.opts...) {
		if slices.Contains(listed.Deps, sessionindexPkgPath) {
			paths = append(paths, listed.ImportPath)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return sourceguardtest.NewPackagesTypeChecker(t, root, paths, lane.opts...).Packages(t)
}
