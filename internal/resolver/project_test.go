package resolver_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/resolver"
)

// gitLayout is a directory holding repositories of every shape a session may
// be started in, its own symlinks resolved, as git answers.
func gitLayout(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	for key, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "Sarah Collins", "GIT_AUTHOR_EMAIL": "sarah@example.com",
		"GIT_COMMITTER_NAME": "Sarah Collins", "GIT_COMMITTER_EMAIL": "sarah@example.com",
	} {
		t.Setenv(key, value)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "api"},
		{"-C", "api", "commit", "-q", "--allow-empty", "-m", "start"},
		{"-C", "api", "worktree", "add", "-q", "../api-fix"},
		{"clone", "-q", "--bare", "api", "store.git"},
		{"-C", "store.git", "worktree", "add", "-q", "../store-fix"},
		{"clone", "-q", "--bare", "api", "shop/.bare"},
		{"-C", "shop/.bare", "worktree", "add", "-q", "../fix"},
		{"init", "-q", "harbour"},
		{"-C", "harbour", "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", "-q", "../api", "vendor"},
		{"-C", "harbour", "commit", "-q", "-m", "start"},
		{"-C", "harbour/vendor", "worktree", "add", "-q", "../../vendor-fix"},
		{"init", "-q", "harbour/nested"},
		{"init", "-q", "broken"},
		{"-C", "broken", "commit", "-q", "--allow-empty", "-m", "start"},
		{"-C", "broken", "worktree", "add", "-q", "../broken-fix"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	for _, sub := range []string{"api/cmd/serve", "plain"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "shop", ".git"), []byte("gitdir: ./.bare\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "broken")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResolveProject(t *testing.T) {
	layout := gitLayout(t)
	tests := []struct{ name, dir, want string }{
		{"a repository's root is itself", "api", "api"},
		{"a folder inside a repository is the repository's root", "api/cmd/serve", "api"},
		{"a worktree is the repository it was made from", "api-fix", "api"},
		{"a repository inside another is itself", "harbour/nested", "harbour/nested"},
		{"a submodule is itself", "harbour/vendor", "harbour/vendor"},
		{"a submodule's worktree is the submodule", "vendor-fix", "harbour/vendor"},
		{"a bare repository is itself", "store.git", "store.git"},
		{"a bare repository's worktree is the bare repository", "store-fix", "store.git"},
		{"a worktree beside .bare is the folder that holds them", "shop/fix", "shop"},
		{"the folder that holds .bare is itself", "shop", "shop"},
		{"a folder in no repository is itself", "plain", "plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolver.ResolveProject(filepath.Join(layout, tt.dir), resolver.NewGitRunner(t.Context()))
			if err != nil {
				t.Fatalf("ResolveProject(%q) error = %v", tt.dir, err)
			}
			if want := filepath.Join(layout, tt.want); got != want {
				t.Errorf("ResolveProject(%q) = %q, want %q", tt.dir, got, want)
			}
		})
	}

	t.Run("a worktree whose repository isn't there is no answer, never the worktree", func(t *testing.T) {
		got, err := resolver.ResolveProject(filepath.Join(layout, "broken-fix"), resolver.NewGitRunner(t.Context()))
		if err == nil {
			t.Errorf("ResolveProject = %q, want an error", got)
		}
	})

	t.Run("a repository named in the environment doesn't answer for the directory asked about", func(t *testing.T) {
		t.Setenv("GIT_DIR", filepath.Join(layout, "harbour", ".git"))
		t.Setenv("GIT_WORK_TREE", filepath.Join(layout, "harbour"))
		dir := filepath.Join(layout, "api")
		if got, err := resolver.ResolveProject(dir, resolver.NewGitRunner(t.Context())); err != nil || got != dir {
			t.Errorf("ResolveProject = %q, %v; want %q", got, err, dir)
		}
	})
}

func TestResolveProject_ReportsWhatItCannotAnswer(t *testing.T) {
	t.Run("a directory gone from disk", func(t *testing.T) {
		_, err := resolver.ResolveProject(filepath.Join(t.TempDir(), "gone"), &MockCommandRunner{OnRun: func(string, ...string) {
			t.Error("git was asked about a directory that isn't there")
		}})
		if !errors.Is(err, resolver.ErrDirGone) {
			t.Errorf("err = %v, want ErrDirGone", err)
		}
	})

	t.Run("a directory on a disk that never answers", func(t *testing.T) {
		held := make(chan struct{})
		t.Cleanup(func() { close(held) })
		resolver.StubStatForTest(t, 20*time.Millisecond, func(string) (os.FileInfo, error) { <-held; return nil, nil })
		_, err := resolver.ResolveProject(t.TempDir(), &MockCommandRunner{})
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, resolver.ErrDirGone) {
			t.Errorf("err = %v, want the bound's, which says nothing of the directory", err)
		}
	})

	t.Run("a git that fails", func(t *testing.T) {
		refused := errors.New("detected dubious ownership")
		if got, err := resolver.ResolveProject(t.TempDir(), &MockCommandRunner{Err: refused}); !errors.Is(err, refused) {
			t.Errorf("ResolveProject = %q, %v; want git's error", got, err)
		}
	})

	t.Run("a git whose interpreter isn't there", func(t *testing.T) {
		dir, bin := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!"+filepath.Join(bin, "no-interpreter")+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		_, err := resolver.ResolveProject(dir, resolver.NewGitRunner(t.Context()))
		if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, resolver.ErrDirGone) {
			t.Errorf("err = %v, want the missing interpreter's, which says nothing of the directory", err)
		}
	})

	t.Run("a git that answers something else", func(t *testing.T) {
		if got, err := resolver.ResolveProject(t.TempDir(), &MockCommandRunner{Output: "/code/api\n"}); err == nil {
			t.Errorf("ResolveProject = %q, want an error", got)
		}
	})
}

func TestGitRunner(t *testing.T) {
	t.Run("a command that outlasts its bound is ended", func(t *testing.T) {
		start := time.Now()
		_, err := resolver.GitRunnerWithin(t.Context(), 20*time.Millisecond).Run("sleep", "60")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the bound's", err)
		}
		if took := time.Since(start); took > 30*time.Second {
			t.Errorf("gave up after %s", took)
		}
	})

	t.Run("a command is ended with its context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := resolver.NewGitRunner(ctx).Run("sleep", "60"); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want the context's", err)
		}
	})
}
