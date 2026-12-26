package scratch_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/scratch"
	"github.com/leeovery/portal/internal/xdg"
)

// machine is a machine of the test's own: a temporary directory, an account's
// home and a directory that is neither, each there and empty. Its environment
// names a scratch path for everything Portal uses, none made yet.
type machine struct {
	scratch.Machine
	base, tmp, home, elsewhere string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	base := t.TempDir()
	m := &machine{
		base:      base,
		tmp:       mkdir(t, base, "tmp"),
		home:      mkdir(t, base, "home"),
		elsewhere: mkdir(t, base, "elsewhere"),
	}
	m.Temp, m.Home = []string{m.tmp}, m.home
	for _, name := range pathVariables() {
		m.set(name, filepath.Join(m.tmp, "portal", name))
	}
	return m
}

func mkdir(t *testing.T, elem ...string) string {
	t.Helper()
	dir := filepath.Join(elem...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func symlink(t *testing.T, target, link string) string {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// pathVariables is every variable that names a path Portal uses.
func pathVariables() []string { return append(xdg.Variables(), "ZMX_DIR") }

func (m *machine) set(name, value string) {
	m.unset(name)
	m.Environ = append(m.Environ, name+"="+value)
}

func (m *machine) unset(name string) {
	m.Environ = slices.DeleteFunc(m.Environ, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
}

// refuses fails t unless m is refused in one line that holds each of says and
// how to run a build safely.
func refuses(t *testing.T, m *machine, says ...string) {
	t.Helper()
	err := m.Check()
	if err == nil {
		t.Fatalf("Check() = nil with %q, want a refusal", m.Environ)
	}
	for _, want := range append(says, "scripts/scratch-portal") {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Check() = %q, want %q in it", err, want)
		}
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("Check() = %q, want one line", err)
	}
}

func accepts(t *testing.T, m *machine) {
	t.Helper()
	if err := m.Check(); err != nil {
		t.Errorf("Check() with %q = %v, want it accepted", m.Environ, err)
	}
}

func TestCheck_AcceptsAnEnvironmentAllScratch(t *testing.T) {
	m := newMachine(t)

	accepts(t, m)

	if made, err := os.ReadDir(m.tmp); err != nil || len(made) != 0 {
		t.Errorf("the check left %v in the scratch directory, %v; want it to make nothing", made, err)
	}
}

func TestCheck_RefusesAnyPathNotScratch(t *testing.T) {
	for _, name := range pathVariables() {
		t.Run(name+" unset", func(t *testing.T) {
			t.Setenv("HOME", filepath.Join(t.TempDir(), "default-home"))
			m := newMachine(t)
			m.unset(name)

			refuses(t, m, name+" is unset, which means \"/")
		})
		t.Run(name+" empty", func(t *testing.T) {
			m := newMachine(t)
			m.set(name, "")

			refuses(t, m, name+" is unset")
		})
		t.Run(name+" elsewhere", func(t *testing.T) {
			m := newMachine(t)
			path := filepath.Join(m.elsewhere, "portal")
			m.set(name, path)

			refuses(t, m, name, strconv.Quote(path))
		})
	}
}

// Scratch HOME or not, a default is no path a person chose for this run.
func TestCheck_RefusesADefaultThatIsScratch(t *testing.T) {
	m := newMachine(t)
	m.unset("PORTAL_STATE_DIR")

	refuses(t, m, "PORTAL_STATE_DIR", filepath.Join(m.tmp, "portal", "XDG_CONFIG_HOME", "portal", "state"))
}

func TestCheck_AcceptsADirectoryNamedScratch(t *testing.T) {
	m := newMachine(t)
	m.set("PORTAL_STATE_DIR", filepath.Join(m.elsewhere, "state"))
	m.set(scratch.RootVar, m.elsewhere)

	accepts(t, m)
}

func TestCheck_RefusesADirectoryThatBoundsNothing(t *testing.T) {
	tests := map[string]func(m *machine) string{
		"one holding the home directory": func(m *machine) string { return m.base },
		"the whole disk":                 func(*machine) string { return "/" },
		"one that isn't there":           func(m *machine) string { return filepath.Join(m.elsewhere, "gone") },
		"a relative one":                 func(*machine) string { return "elsewhere" },
	}
	for name, root := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			t.Chdir(m.base)
			m.set("PORTAL_STATE_DIR", filepath.Join(m.elsewhere, "gone", "state"))
			m.set(scratch.RootVar, root(m))

			refuses(t, m, "PORTAL_STATE_DIR")
		})
	}
}

func TestCheck_RefusesTheHomeDirectoryWhateverNamesItScratch(t *testing.T) {
	tests := map[string]func(t *testing.T, m *machine) string{
		"itself":            func(_ *testing.T, m *machine) string { return m.home },
		"a directory in it": func(t *testing.T, m *machine) string { return mkdir(t, m.home, "scratch") },
		"a link to it":      func(t *testing.T, m *machine) string { return symlink(t, m.home, filepath.Join(m.tmp, "link")) },
		"a temporary directory in it": func(t *testing.T, m *machine) string {
			dir := mkdir(t, m.home, "tmp")
			m.Temp = append(m.Temp, dir)
			return dir
		},
		"another spelling of it": otherCase,
		"it when $HOME names another": func(t *testing.T, m *machine) string {
			t.Setenv("HOME", m.tmp)
			return m.home
		},
	}
	for name, root := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			dir := root(t, m)
			m.set(scratch.RootVar, dir)
			m.set("PORTAL_STATE_DIR", filepath.Join(dir, "state"))

			refuses(t, m, "PORTAL_STATE_DIR", "in the home directory")
		})
	}
}

// otherCase is m's home spelled in capitals, one directory on a volume that
// ignores case.
func otherCase(t *testing.T, m *machine) string {
	t.Helper()
	spelled := filepath.Join(m.base, strings.ToUpper(filepath.Base(m.home)))
	if _, err := os.Stat(spelled); err != nil {
		t.Skip("this volume tells cases apart")
	}
	return spelled
}

func TestCheck_FollowsLinks(t *testing.T) {
	out := map[string]func(t *testing.T, m *machine) string{
		"a link out of scratch": func(t *testing.T, m *machine) string {
			return symlink(t, m.elsewhere, filepath.Join(m.tmp, "link"))
		},
		"a path past a link out": func(t *testing.T, m *machine) string {
			return filepath.Join(symlink(t, m.elsewhere, filepath.Join(m.tmp, "link")), "not", "yet")
		},
		"a link into the home directory": func(t *testing.T, m *machine) string {
			return symlink(t, m.home, filepath.Join(m.tmp, "link"))
		},
		"a link to nothing": func(t *testing.T, m *machine) string {
			return symlink(t, filepath.Join(m.home, "gone"), filepath.Join(m.tmp, "link"))
		},
		"a path past a link to nothing": func(t *testing.T, m *machine) string {
			return filepath.Join(symlink(t, filepath.Join(m.home, "gone"), filepath.Join(m.tmp, "link")), "state")
		},
		"a link to itself": func(t *testing.T, m *machine) string {
			link := filepath.Join(m.tmp, "link")
			return symlink(t, link, link)
		},
		"a .. past a link": func(t *testing.T, m *machine) string {
			return symlink(t, mkdir(t, m.home, "deep"), filepath.Join(m.tmp, "link")) + "/../state"
		},
	}
	for name, path := range out {
		t.Run("it refuses "+name, func(t *testing.T) {
			m := newMachine(t)
			m.set("PORTAL_STATE_DIR", path(t, m))

			refuses(t, m, "PORTAL_STATE_DIR")
		})
	}

	t.Run("it accepts a scratch directory reached by a link", func(t *testing.T) {
		m := newMachine(t)
		m.Temp = []string{symlink(t, m.tmp, filepath.Join(m.base, "link"))}
		m.set("PORTAL_STATE_DIR", filepath.Join(m.Temp[0], "state"))

		accepts(t, m)
	})
}

// zmx's default directories are in temporary ones, and hold the real sessions
// of whoever sets no ZMX_DIR. zmx looks in each only without the variable that
// comes before it, which the process with the real sessions may lack.
func TestCheck_RefusesZmxsOwnDefaults(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	defaults := map[string]func(t *testing.T, m *machine) string{
		"in the runtime directory": func(t *testing.T, m *machine) string {
			m.set("XDG_RUNTIME_DIR", mkdir(t, m.tmp, "runtime"))
			return filepath.Join(m.tmp, "runtime", "zmx")
		},
		"in the temporary directory": func(_ *testing.T, m *machine) string { return filepath.Join(m.tmp, "zmx-"+uid) },
		"in the temporary directory, beside a runtime one": func(t *testing.T, m *machine) string {
			m.set("XDG_RUNTIME_DIR", mkdir(t, m.tmp, "runtime"))
			return filepath.Join(m.tmp, "zmx-"+uid)
		},
		"in /tmp": func(_ *testing.T, m *machine) string {
			m.Temp = append(m.Temp, "/tmp")
			return "/tmp/zmx-" + uid
		},
	}
	for name, dir := range defaults {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.set("TMPDIR", m.tmp)
			m.set("ZMX_DIR", dir(t, m))

			refuses(t, m, "ZMX_DIR", "by default")
		})
	}

	spellings := map[string]func(t *testing.T, dir string){
		"there":     func(t *testing.T, dir string) { mkdir(t, dir) },
		"not there": func(*testing.T, string) {},
	}
	for name, stage := range spellings {
		t.Run("in another case, "+name, func(t *testing.T) {
			m := newMachine(t)
			if _, err := os.Stat(strings.ToUpper(m.tmp)); err != nil {
				t.Skip("this volume tells cases apart")
			}
			m.set("TMPDIR", m.tmp)
			stage(t, filepath.Join(m.tmp, "zmx-"+uid))
			m.set("ZMX_DIR", filepath.Join(m.tmp, "ZMX-"+uid))

			refuses(t, m, "ZMX_DIR", "by default")
		})
	}
}

func TestCheck_AcceptsAZmxDirectoryBesideTheDefault(t *testing.T) {
	m := newMachine(t)
	m.set("TMPDIR", m.tmp)
	mkdir(t, m.tmp, "zmx-"+strconv.Itoa(os.Getuid()))
	m.set("ZMX_DIR", mkdir(t, m.tmp, "zmx"))

	accepts(t, m)
}

func TestCheck_ReadsARelativePathWhereItRuns(t *testing.T) {
	m := newMachine(t)
	m.set("PORTAL_STATE_DIR", "state")

	t.Chdir(m.tmp)
	accepts(t, m)

	t.Chdir(m.elsewhere)
	refuses(t, m, "PORTAL_STATE_DIR", filepath.Join(filepath.Base(m.elsewhere), "state"))
}

func TestCheck_RefusesWithNoHomeDirectoryToJudgeBy(t *testing.T) {
	m := newMachine(t)
	m.Home = filepath.Join(m.base, "gone")

	refuses(t, m, "can't tell the account's home directory")
}
