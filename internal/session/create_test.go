package session_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/session"
	"github.com/leeovery/portal/internal/shellquote"
)

func TestShellCommand(t *testing.T) {
	t.Run("it runs the joined words in the interactive shell, then re-execs it", func(t *testing.T) {
		got := session.ShellCommand([]string{"claude", "--resume", "|", "tee", "'log'"}, "/bin/zsh")
		want := []string{"/bin/zsh", "-ic", "claude --resume | tee 'log'\nexec '/bin/zsh'"}
		if !slices.Equal(got, want) {
			t.Errorf("ShellCommand = %q, want %q", got, want)
		}
	})

	t.Run("in a login shell, both of its shells are login shells", func(t *testing.T) {
		got := session.LoginShellCommand([]string{"npm", "start"}, "/bin/zsh")
		want := []string{"/bin/zsh", "-lic", "npm start\nexec '/bin/zsh' -l"}
		if !slices.Equal(got, want) {
			t.Errorf("LoginShellCommand = %q, want %q", got, want)
		}
	})

	t.Run("no command is no argv, the backend's own shell", func(t *testing.T) {
		for _, command := range [][]string{nil, {}} {
			if got := session.ShellCommand(command, "/bin/zsh"); got != nil {
				t.Errorf("ShellCommand(%q) = %q, want nil", command, got)
			}
			if got := session.LoginShellCommand(command, "/bin/zsh"); got != nil {
				t.Errorf("LoginShellCommand(%q) = %q, want nil", command, got)
			}
		}
	})

	for name, dir := range map[string]string{
		"a space":        "My Apps",
		"a single quote": "it's",
		"nothing odd":    "bin",
	} {
		t.Run("a shell path holding "+name+" runs the command and re-execs that same shell", func(t *testing.T) {
			shell := stageFakeShell(t, filepath.Join(t.TempDir(), dir))
			if got, want := runShellCommand(t, []string{"echo", "cmd-ran"}, shell), fmt.Sprintf("flag=-ic\ncmd-ran\nreexec=%s\n", shell); got != want {
				t.Errorf("printed %q, want %q", got, want)
			}
		})
	}

	for name, command := range map[string][]string{
		"ends in &":            {"true &"},
		"ends in a comment":    {"echo cmd-ran # note"},
		"ends in a newline":    {"echo cmd-ran\n"},
		"spans lines":          {"echo one\necho two"},
		"is words ending in &": {"sleep", "0", "&"},
	} {
		t.Run("a command that "+name+" still reaches the re-exec", func(t *testing.T) {
			shell := stageFakeShell(t, t.TempDir())
			if got := runShellCommand(t, command, shell); !strings.HasSuffix(got, "reexec="+shell+"\n") {
				t.Errorf("printed %q, want it to end in the shell's re-exec", got)
			}
		})
	}
}

// Each shell here reads the flags its own way, so the line is run in the real
// ones, with a login file of a throwaway home.
func TestLoginShellCommand_InRealShells(t *testing.T) {
	for shell, file := range map[string]string{
		"/bin/zsh":  ".zprofile",
		"/bin/bash": ".bash_profile",
		"/bin/sh":   ".profile",
		"/bin/tcsh": ".cshrc",
	} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			if _, err := os.Stat(shell); err != nil {
				t.Skipf("no %s here", shell)
			}
			home := t.TempDir()
			set := "export FROM_PROFILE=yes\n"
			if file == ".cshrc" {
				set = "setenv FROM_PROFILE yes\n"
			}
			if err := os.WriteFile(filepath.Join(home, file), []byte(set), 0o600); err != nil {
				t.Fatal(err)
			}
			argv := session.LoginShellCommand([]string{`echo "command-$FROM_PROFILE"`}, shell)
			run := exec.Command(argv[0], argv[1:]...)
			run.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb"}
			// The login shell after the command reads this. An interactive shell
			// in a session of its own can take no terminal from the test's.
			run.Stdin = strings.NewReader("echo \"after-$FROM_PROFILE\"\n")
			run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

			out, err := run.Output()

			if err != nil || !strings.Contains(string(out), "command-yes\n") || !strings.Contains(string(out), "after-yes\n") {
				t.Errorf("printed %q, %v; want the command, then the shell after it, each with the profile's variable", out, err)
			}
		})
	}
}

// A shell Portal can't quote for is never given the command: sh runs it, and the
// user's own comes after, named as the backend names a login shell.
func TestLoginShellCommand_OfAShellItCannotQuoteFor(t *testing.T) {
	home := t.TempDir()
	nu := filepath.Join(t.TempDir(), "my shells", "nu")
	if err := os.Mkdir(filepath.Dir(nu), 0o700); err != nil {
		t.Fatal(err)
	}
	// Bash by another name still reads a login's files, and says its name.
	if err := os.Symlink("/bin/bash", nu); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("export FROM_PROFILE=yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, command := range map[string]string{
		"once it ends":               `echo "command-$0-$FROM_PROFILE"`,
		"once a Ctrl-C has ended it": `echo "command-$0-$FROM_PROFILE"; /bin/sh -c 'kill -INT 0'`,
	} {
		t.Run(name, func(t *testing.T) {
			argv := session.LoginShellCommand([]string{command}, nu)
			run := exec.Command(argv[0], argv[1:]...)
			run.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb"}
			run.Stdin = strings.NewReader("echo \"after-$0-$FROM_PROFILE\"\n")
			run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

			out, err := run.Output()

			if err != nil || string(out) != "command-/bin/sh-yes\nafter--nu-yes\n" {
				t.Errorf("printed %q, %v; want sh's own, then the user's login shell's", out, err)
			}
		})
	}
}

// hardArguments are what one shell or another reads as more than itself.
var hardArguments = []string{
	"it's", "$HOME", "`id`", "$(id)", "(id)", "a  b", "", "*", "?", "[a]", "{a,b}", "~", "#x", "%self", "=ls", "^a^b",
	`back\slash`, `two\\of them`, `ends\`, `\'`, "\\\n", "line\nbreak", "a!b", "!!", `\!`, "!$", `"q"`, "a;b&c|d", "tab\tx", "A=b", "--label", "L",
}

// Several arguments reach the program as they were given, whichever shell is
// the user's. A fish on PATH is tried too.
func TestLoginShellCommand_PassesArgumentsOnInRealShells(t *testing.T) {
	shells := []string{"/bin/zsh", "/bin/bash", "/bin/sh", "/bin/ksh", "/bin/dash", "/bin/tcsh", "/bin/csh"}
	nu := filepath.Join(t.TempDir(), "nu")
	if err := os.WriteFile(nu, []byte("#!/bin/sh\n[ $# -eq 0 ] || exit 64\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	shells = append(shells, nu)
	if fish, err := exec.LookPath("fish"); err == nil {
		shells = append(shells, fish)
	}
	for _, shell := range shells {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			if _, err := os.Stat(shell); err != nil {
				t.Skipf("no %s here", shell)
			}
			out := filepath.Join(t.TempDir(), "arguments")
			given := append([]string{"/bin/sh", "-c", `printf '%s\0' "$@" > "$0"`, out}, hardArguments...)
			home := t.TempDir()
			// zsh expands a global alias wherever it stands.
			if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("alias -g L='| wc -l'\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			argv := session.LoginShellCommand([]string{shellquote.Line(session.LineShell(shell), given)}, shell)
			run := exec.Command(argv[0], argv[1:]...)
			run.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb"}
			// An interactive shell in a session of its own can take no terminal
			// from the test's.
			run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

			said, err := run.CombinedOutput()

			got, _ := os.ReadFile(out)
			if want := strings.Join(hardArguments, "\x00") + "\x00"; err != nil || string(got) != want {
				t.Errorf("the program was given %q, want %q (%v, the shell saying %q)", got, want, err, said)
			}
		})
	}
}

// runShellCommand runs ShellCommand's argv for command and returns what it
// printed.
func runShellCommand(t *testing.T, command []string, shell string) string {
	t.Helper()
	argv := session.ShellCommand(command, shell)
	var stdout, stderr bytes.Buffer
	run := exec.Command(argv[0], argv[1:]...)
	run.Stdout, run.Stderr = &stdout, &stderr
	if err := run.Run(); err != nil {
		t.Fatalf("running %q: %v (stderr %q)", argv, err, stderr.String())
	}
	return stdout.String()
}

// stageFakeShell writes a stand-in for the user's shell in dir. Given
// arguments it reports its flag and runs the script; given none, as the
// script's exec tail calls it, it reports the re-exec and stops.
func stageFakeShell(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fake shell dir: %v", err)
	}
	path := filepath.Join(dir, "zsh")
	const body = `#!/bin/sh
if [ "$#" -eq 0 ]; then
	printf 'reexec=%s\n' "$0"
	exit 0
fi
printf 'flag=%s\n' "$1"
exec /bin/sh -c "$2"
`
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake shell: %v", err)
	}
	return path
}

func TestShellFromEnv(t *testing.T) {
	t.Run("returns SHELL env var when set", func(t *testing.T) {
		t.Setenv("SHELL", "/bin/zsh")
		if got := session.ShellFromEnv(); got != "/bin/zsh" {
			t.Errorf("ShellFromEnv() = %q, want %q", got, "/bin/zsh")
		}
	})

	t.Run("falls back to /bin/sh when SHELL not set", func(t *testing.T) {
		t.Setenv("SHELL", "")
		if got := session.ShellFromEnv(); got != "/bin/sh" {
			t.Errorf("ShellFromEnv() = %q, want %q", got, "/bin/sh")
		}
	})
}

type mockGitResolver struct {
	resolvedDir string
	err         error
	// project is the project resolvedDir is in, "" for itself.
	project    string
	projectErr error
}

func (m *mockGitResolver) Project(_ context.Context, dir string) (string, error) {
	return cmp.Or(m.project, dir), m.projectErr
}

func (m *mockGitResolver) Resolve(dir string) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	if m.resolvedDir != "" {
		return m.resolvedDir, nil
	}
	return dir, nil
}

type mockProjectStore struct {
	upsertPath  string
	upsertName  string
	upsertVia   string
	upsertCount int
	upsertErr   error
	// storedName is the name the project is stored under, "" for a new one.
	storedName string
}

func (m *mockProjectStore) Upsert(path, name, via string) (string, error) {
	m.upsertPath = path
	m.upsertName = name
	m.upsertVia = via
	m.upsertCount++
	return cmp.Or(m.storedName, name), m.upsertErr
}

// ids hands out each id in turn, failing once they run out.
func ids(id ...string) session.IDGenerator {
	return func() (string, error) {
		if len(id) == 0 {
			return "", errors.New("ids exhausted")
		}
		next := id[0]
		id = id[1:]
		return next, nil
	}
}

func fixedID(id string) session.IDGenerator {
	return func() (string, error) { return id, nil }
}

func newCreator(t *testing.T, root string, b session.Backend, gen session.IDGenerator) (*session.SessionCreator, *mockProjectStore) {
	t.Helper()
	t.Setenv("SHELL", "/bin/zsh")
	store := &mockProjectStore{}
	return session.NewSessionCreator(&mockGitResolver{resolvedDir: root}, store, b, gen), store
}

func TestSessionCreator_Create(t *testing.T) {
	ctx := context.Background()

	t.Run("it creates the session at the git root, named for the project", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		got, err := creator.Create(ctx, filepath.Join(root, "sub"), nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if got.Name != "portal-abc123" || got.Dir != root {
			t.Errorf("Create = %+v, want portal-abc123 at %s", got, root)
		}
		calls := fake.CallsTo(backendtest.OpCreate)
		if len(calls) != 1 || calls[0].Name != "portal-abc123" || calls[0].Dir != root || calls[0].Command != nil {
			t.Errorf("Create calls = %+v, want one for portal-abc123 at %s with no command", calls, root)
		}
	})

	t.Run("it hands a command to the backend as the shell's argv", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		if _, err := creator.Create(ctx, root, []string{"claude", "--resume"}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		want := session.ShellCommand([]string{"claude", "--resume"}, "/bin/zsh")
		if calls := fake.CallsTo(backendtest.OpCreate); len(calls) != 1 || !slices.Equal(calls[0].Command, want) {
			t.Errorf("Create calls = %+v, want command %q", calls, want)
		}
	})

	t.Run("a command runs under the helper given, and a shell under none", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		creator, _ := newCreator(t, root, fake, ids("abc123", "def456"))
		creator = creator.Under("/opt/portal", "wait", "--")

		for _, command := range [][]string{{"npm", "start"}, nil} {
			if _, err := creator.Create(ctx, root, command); err != nil {
				t.Fatalf("Create: %v", err)
			}
		}

		calls := fake.CallsTo(backendtest.OpCreate)
		want := slices.Concat([]string{"/opt/portal", "wait", "--"}, session.ShellCommand([]string{"npm", "start"}, "/bin/zsh"))
		if len(calls) != 2 || !slices.Equal(calls[0].Command, want) || calls[1].Command != nil {
			t.Errorf("Create calls = %+v, want %q, then the backend's own shell", calls, want)
		}
	})

	t.Run("it registers the project at the git root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		creator, store := newCreator(t, root, backendtest.New(), fixedID("abc123"))

		if _, err := creator.Create(ctx, root, nil); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if store.upsertCount != 1 || store.upsertPath != root || store.upsertName != "portal" || store.upsertVia != "internal" {
			t.Errorf("upsert = %d× (%q, %q, %q), want once (%q, portal, internal)", store.upsertCount, store.upsertPath, store.upsertName, store.upsertVia, root)
		}
	})

	t.Run("it draws a fresh nanoid for a name the backend holds", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New(backend.Session{Name: "portal-taken1"})
		creator, _ := newCreator(t, root, fake, ids("taken1", "fresh1"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if got.Name != "portal-fresh1" {
			t.Errorf("name = %q, want portal-fresh1", got.Name)
		}
	})

	t.Run("it draws a fresh nanoid when Create refuses a name held under another case", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New(backend.Session{Name: "PORTAL-TAKEN1"})
		creator, _ := newCreator(t, root, fake, ids("taken1", "fresh1"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if got.Name != "portal-fresh1" {
			t.Errorf("name = %q, want portal-fresh1", got.Name)
		}
		var refused []string
		for _, c := range fake.CallsTo(backendtest.OpCreate) {
			refused = append(refused, c.Name)
		}
		if !slices.Equal(refused, []string{"portal-taken1", "portal-fresh1"}) {
			t.Errorf("Create was asked for %q, want the refused name then the fresh one", refused)
		}
	})

	t.Run("it draws a fresh nanoid for a name held by a session not answering", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New(backend.Session{Name: "portal-taken1"})
		fake.StopAnswering("portal-taken1")
		creator, _ := newCreator(t, root, fake, ids("taken1", "fresh1"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if got.Name != "portal-fresh1" {
			t.Errorf("name = %q, want portal-fresh1", got.Name)
		}
	})

	t.Run("it gives up after a bounded number of held names", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New(backend.Session{Name: "portal-taken1"})
		creator, _ := newCreator(t, root, fake, fixedID("taken1"))

		if _, err := creator.Create(ctx, root, nil); err == nil || !strings.Contains(err.Error(), "unique session name") {
			t.Errorf("Create = %v, want the bounded-retry refusal", err)
		}
		if n := len(fake.CallsTo(backendtest.OpExists)); n != 10 {
			t.Errorf("Exists was asked %d times, want 10", n)
		}
	})

	t.Run("it shortens a long project name to the backend's limit", func(t *testing.T) {
		long := strings.Repeat("p", 80)
		root := filepath.Join(t.TempDir(), long)
		fake := backendtest.New()
		fake.Validate = maxLen(20)
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if want := strings.Repeat("p", 13) + "-abc123"; got.Name != want {
			t.Errorf("name = %q, want %q", got.Name, want)
		}
	})

	t.Run("a project that sanitises to nothing takes the fallback word", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "--")
		creator, _ := newCreator(t, root, backendtest.New(), fixedID("abc123"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if want := session.FallbackProject + "-abc123"; got.Name != want {
			t.Errorf("name = %q, want %q", got.Name, want)
		}
	})

	t.Run("it returns the created time and pid the backend reports for the session", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		at := time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC)
		fake.Now = func() time.Time { return at }
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		got, err := creator.Create(ctx, root, nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if !got.At.Equal(at) {
			t.Errorf("At = %v, want %v", got.At, at)
		}
		if held, _ := fake.Held(got.Name); got.PID == 0 || got.PID != held.PID {
			t.Errorf("PID = %d, want the pid the backend holds the session at, %d", got.PID, held.PID)
		}
		if n := len(fake.CallsTo(backendtest.OpList)); n != 0 {
			t.Errorf("List was called %d times; the created time comes from Create", n)
		}
	})

	t.Run("it runs commands in the shell $SHELL named at construction", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))
		t.Setenv("SHELL", "/bin/bash")

		if _, err := creator.Create(ctx, root, []string{"claude"}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if calls := fake.CallsTo(backendtest.OpCreate); len(calls) != 1 || calls[0].Command[0] != "/bin/zsh" {
			t.Errorf("Create calls = %+v, want the command under /bin/zsh, $SHELL when the creator was made", calls)
		}
	})

	t.Run("a failed create is returned", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		boom := errors.New("zmx attach: boom")
		fake.Fail(backendtest.OpCreate, boom)
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		if _, err := creator.Create(ctx, root, nil); !errors.Is(err, boom) {
			t.Errorf("Create = %v, want %v", err, boom)
		}
	})

	t.Run("a failed existence check is returned", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		fake := backendtest.New()
		boom := errors.New("unreadable zmx dir")
		fake.Fail(backendtest.OpExists, boom)
		creator, _ := newCreator(t, root, fake, fixedID("abc123"))

		if _, err := creator.Create(ctx, root, nil); !errors.Is(err, boom) {
			t.Errorf("Create = %v, want %v", err, boom)
		}
		if n := len(fake.CallsTo(backendtest.OpCreate)); n != 0 {
			t.Errorf("Create was called %d times, want none", n)
		}
	})

	t.Run("a failed id draw is returned", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "portal")
		creator, _ := newCreator(t, root, backendtest.New(), ids())

		if _, err := creator.Create(ctx, root, nil); err == nil || !strings.Contains(err.Error(), "ids exhausted") {
			t.Errorf("Create = %v, want the generator's error", err)
		}
	})

	for name, tt := range map[string]struct {
		root, project string
		projectErr    error
		wantName      string
		wantSaved     string
		wantSavedAs   string
		wantProject   string
	}{
		"in a repository's own folder": {
			root: "/code/api", project: "/code/api",
			wantName: "api-abc123", wantSaved: "/code/api", wantSavedAs: "api", wantProject: "/code/api",
		},
		"in a worktree, named after it, the repository remembered": {
			root: "/trees/api-fix", project: "/code/api",
			wantName: "api-fix-abc123", wantSaved: "/code/api", wantSavedAs: "api", wantProject: "/code/api",
		},
		"in a worktree of a bare repository": {
			root: "/trees/api-fix", project: "/code/api.git",
			wantName: "api-fix-abc123", wantSaved: "/code/api.git", wantSavedAs: "api", wantProject: "/code/api.git",
		},
		"where git gave no answer, recording none": {
			root: "/code/api", project: "/half/an/answer", projectErr: errors.New("git timed out"),
			wantName: "api-abc123", wantSaved: "/code/api", wantSavedAs: "api", wantProject: "",
		},
	} {
		t.Run("a session made "+name, func(t *testing.T) {
			t.Setenv("SHELL", "/bin/zsh")
			store := &mockProjectStore{}
			git := &mockGitResolver{resolvedDir: tt.root, project: tt.project, projectErr: tt.projectErr}
			got, err := session.NewSessionCreator(git, store, backendtest.New(), fixedID("abc123")).Create(ctx, tt.root, nil)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if got.Name != tt.wantName || got.Dir != tt.root || got.Project != tt.wantProject {
				t.Errorf("Create = %+v, want %s in %s of project %q", got, tt.wantName, tt.root, tt.wantProject)
			}
			if store.upsertCount != 1 || store.upsertPath != tt.wantSaved || store.upsertName != tt.wantSavedAs {
				t.Errorf("remembered %d projects, last %q as %q; want %q as %q alone", store.upsertCount, store.upsertPath, store.upsertName, tt.wantSaved, tt.wantSavedAs)
			}
		})
	}

	t.Run("a directory that does not resolve creates nothing", func(t *testing.T) {
		fake := backendtest.New()
		t.Setenv("SHELL", "/bin/zsh")
		creator := session.NewSessionCreator(&mockGitResolver{err: errors.New("no such dir")}, &mockProjectStore{}, fake, fixedID("abc123"))

		if _, err := creator.Create(ctx, "/gone", nil); err == nil {
			t.Fatal("Create = nil, want the resolve error")
		}
		if n := len(fake.Calls()); n != 0 {
			t.Errorf("backend calls = %d, want none", n)
		}
	})

	t.Run("a failed project upsert stops no session", func(t *testing.T) {
		creator, store := newCreator(t, "/code/api", backendtest.New(), fixedID("abc123"))
		store.upsertErr = errors.New("disk full")

		created, err := creator.Create(ctx, "/code/api", nil)
		if err != nil {
			t.Fatalf("Create = %v, want a session", err)
		}
		if created.Name != "api-abc123" {
			t.Errorf("Name = %q, want api-abc123", created.Name)
		}
	})

	t.Run("a saved project's session is named from its stored name, sanitised", func(t *testing.T) {
		creator, store := newCreator(t, "/code/api", backendtest.New(), fixedID("abc123"))
		store.storedName = "-Billing/API"

		created, err := creator.Create(ctx, "/code/api", nil)
		if err != nil {
			t.Fatalf("Create = %v, want a session", err)
		}
		if created.Name != "Billing-API-abc123" {
			t.Errorf("Name = %q, want Billing-API-abc123", created.Name)
		}
	})
}

// maxLen is a name rule refusing names longer than n bytes, as zmx refuses
// one whose socket path would not fit.
func maxLen(n int) func(string) error {
	return func(name string) error {
		if len(name) > n {
			return fmt.Errorf("%w: %q is longer than %d", backend.ErrInvalidName, name, n)
		}
		return nil
	}
}
