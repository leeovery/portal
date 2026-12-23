package sourceguardtest_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

const (
	// modulePath is the one use of a personal name the source can't do without.
	modulePath = "github.com/leeovery/portal"
	moduleHost = "github.com/"
)

var (
	homePath    = regexp.MustCompile(`(?i)/(?:Users|home)/([a-z0-9._-]+)`)
	pathSegment = regexp.MustCompile(`^[A-Za-z0-9._-]`)

	inventedUsers = []string{"dev", "leo", "lucygray", "me", "process", "someone", "someone-with-a-long-name", "u", "user", "userX", "x"}
)

func TestNoGoSourceShowsAPersonalName(t *testing.T) {
	runPersonalNameGuard(t, sourceguardtest.ProjectRoot(t))
}

// runPersonalNameGuard reports where a name is and never the name, which its
// output would otherwise show.
func runPersonalNameGuard(t harnesstest.TestingT, root string) {
	t.Helper()
	paths, err := sourceguardtest.GoSourceFiles(root)
	if err != nil {
		t.Fatalf("enumerate .go files: %v", err)
		return
	}
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read source: %v", err)
			return
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("relativise %s: %v", path, err)
			return
		}
		checkPersonalNames(t, rel, string(src))
	}
}

func checkPersonalNames(t harnesstest.TestingT, path, src string) {
	t.Helper()
	for _, at := range sourceguardtest.FindPersonalNames(src) {
		if inModulePath(src, at) {
			continue
		}
		line, column := lineAndColumn(src, at)
		t.Errorf("%s:%d:%d shows a personal name, on its own or inside a longer word: use an invented name, or another word", path, line, column)
	}
	for _, match := range homePath.FindAllStringSubmatchIndex(src, -1) {
		if slices.Contains(inventedUsers, src[match[2]:match[3]]) {
			continue
		}
		line, column := lineAndColumn(src, match[0])
		t.Errorf("%s:%d:%d is in the home of a user this guard doesn't know: use one of %s", path, line, column, strings.Join(inventedUsers, ", "))
	}
}

// inModulePath reports whether the name at offset at is the module path's own:
// that path whole, and not the start of a longer repository's name.
func inModulePath(src string, at int) bool {
	rest, ok := strings.CutPrefix(src[max(at-len(moduleHost), 0):], modulePath)
	return ok && !pathSegment.MatchString(rest)
}

func lineAndColumn(src string, at int) (line, column int) {
	before := src[:at]
	return strings.Count(before, "\n") + 1, at - strings.LastIndexByte(before, '\n')
}

func TestPersonalNameGuard_Rule(t *testing.T) {
	// Built up, so that this file shows none of what it stages.
	handle := "lee" + "overy"
	company := "avi" + "va"
	users, home := "/Users"+"/", "/home"+"/"

	tests := []struct {
		name string
		line string
		want []string
	}{
		{"passes an invented user's path", `const dir = "` + users + `lucygray/Code/portal"`, nil},
		{"passes the module's path", `import _ "` + modulePath + `/internal/log"`, nil},
		{"passes the module's path ending a string", `const module = "` + modulePath + `"`, nil},
		{"reports the handle with another repository", `const repo = "` + moduleHost + handle + `/tools"`, []string{"a.go:2:26"}},
		{"reports the handle with a repository whose name starts as the module's", `const repo = "` + modulePath + `-tools"`, []string{"a.go:2:26"}},
		{"reports the handle with no repository", `const repo = "` + moduleHost + handle + `"`, []string{"a.go:2:26"}},
		{"reports an organisation of a listed name", `const repo = "` + moduleHost + company + `/portal"`, []string{"a.go:2:26"}},
		{"reports a name on its own", `const who = "` + handle + `"`, []string{"a.go:2:14"}},
		{"reports a name in another case", `const who = "` + strings.ToUpper(handle) + `"`, []string{"a.go:2:14"}},
		{"reports a name inside a longer word", `var x` + handle + `s int`, []string{"a.go:2:6"}},
		{"reports a name straight after an escape's last letter", `const who = "\x1b[1m` + handle + `"`, []string{"a.go:2:21"}},
		{"counts the column past a letter whose lower case is longer", `// Ⱥ ` + handle, []string{"a.go:2:7"}},
		{"reports each name on a line", `// ` + handle + ` ` + handle, []string{"a.go:2:4", "a.go:2:13"}},
		{"reports the home of a user it doesn't know", `const dir = "` + users + `sarah/Code"`, []string{"a.go:2:14"}},
		{"reports one under /home", `const dir = "` + home + `sarah/Code"`, []string{"a.go:2:14"}},
		{"reports one whose path is in another case", `const dir = "` + strings.ToLower(users) + `sarah/Code"`, []string{"a.go:2:14"}},
		{"passes an invented user's path under /home", `const dir = "` + home + `user/code"`, nil},
		{"reports a user whose name only starts as an invented one's", `const dir = "` + users + `leon/Code"`, []string{"a.go:2:14"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"+tt.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			rec := &harnesstest.Recorder{}
			rec.Run(func() { runPersonalNameGuard(rec, root) })

			if len(rec.Fatals) > 0 {
				t.Fatalf("fatals = %q, want none", rec.Fatals)
			}
			if len(rec.Errors) != len(tt.want) {
				t.Fatalf("errors = %q, want one at each of %q", rec.Errors, tt.want)
			}
			for i, at := range tt.want {
				if !strings.HasPrefix(rec.Errors[i], at+" ") {
					t.Errorf("error = %q, want it at %s", rec.Errors[i], at)
				}
				if strings.Contains(strings.ToLower(rec.Errors[i]), handle) {
					t.Error("the guard's own output shows the name")
				}
			}
		})
	}
}

func TestPersonalNameGuard_FailsWhenItScansNothing(t *testing.T) {
	rec := &harnesstest.Recorder{}
	rec.Run(func() { runPersonalNameGuard(rec, t.TempDir()) })
	if len(rec.Fatals) != 1 {
		t.Errorf("fatals = %q, want one", rec.Fatals)
	}
}
