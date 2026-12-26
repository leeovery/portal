package resolver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// gitBound is how long one git command that finds a project may run: a disk
// that has gone away holds git without limit, and a mint waits on the answer.
const gitBound = 2 * time.Second

// diskBound is how long looking for the directory itself may take, for the same
// reason.
var diskBound = gitBound

var stat = os.Stat

// ErrDirGone reports a directory that isn't on disk. No failure to ask git is
// one, though a git that can't be run gives fs.ErrNotExist too.
var ErrDirGone = errors.New("the directory isn't there")

// What git says where a directory is in no repository, and where it is in one
// but in none of its working trees, as inside a bare repository.
var (
	errNotRepository = errors.New("not in a git repository")
	errNoWorkTree    = errors.New("in no git working tree")
)

// within is what ask answers, or ctx's error once ctx is done. A disk that has
// gone away can hold a system call past any end put to it, so an ask that
// doesn't answer in time is left behind.
func within[T any](ctx context.Context, ask func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	answered := make(chan answer, 1)
	go func() {
		value, err := ask()
		answered <- answer{value, err}
	}()
	select {
	case a := <-answered:
		return a.value, a.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

// GitRunner runs commands for ResolveProject, each ended once gitBound passes
// or ctx is done.
type GitRunner struct {
	ctx   context.Context
	bound time.Duration
}

func NewGitRunner(ctx context.Context) GitRunner { return GitRunner{ctx: ctx, bound: gitBound} }

// Run executes a command, returning what it printed. The error of one that
// failed holds what it wrote to stderr.
func (r GitRunner) Run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(r.ctx, r.bound)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = gitEnv(os.Environ())
	// A process git leaves behind may hold its output open past its end.
	cmd.WaitDelay = 100 * time.Millisecond

	out, err := within(ctx, cmd.Output)
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), ctx.Err())
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), gitRefusal(exit))
	}
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// gitRefusal is what a git that exited with exit said, as an error. Its
// answers about where a directory is are told apart only by their words, which
// gitEnv keeps in English.
func gitRefusal(exit *exec.ExitError) error {
	said := strings.TrimSpace(string(exit.Stderr))
	switch {
	case strings.Contains(said, "not a git repository (or any"):
		return errNotRepository
	case strings.Contains(said, "must be run in a work tree"):
		return errNoWorkTree
	}
	return fmt.Errorf("%w (stderr: %s)", exit, said)
}

// repositoryVars point git at a repository whatever directory it is asked
// about, as a git hook's environment does.
var repositoryVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"}

func gitEnv(env []string) []string {
	kept := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(repositoryVars, name)
	})
	return append(kept, "LC_ALL=C")
}

// ResolveProject returns the directory of the project a session started in dir
// belongs to: the root of dir's repository, a worktree's being the repository
// it was made from, or dir itself outside one. A bare repository is its own
// root, but for one kept as .bare inside its project's folder, which is that
// folder's. One not on disk is ErrDirGone. Any other error says nothing of
// where dir is, git having given no answer.
func ResolveProject(dir string, runner CommandRunner) (string, error) {
	if err := lookFor(dir); err != nil {
		return "", fmt.Errorf("read directory %s: %w", dir, err)
	}
	found, err := revParse(dir, runner, "--show-toplevel", "--git-dir", "--git-common-dir")
	switch {
	case errors.Is(err, errNotRepository):
		return dir, nil
	case errors.Is(err, errNoWorkTree):
		found, err = revParse(dir, runner, "--git-common-dir")
		if err != nil {
			return "", err
		}
		return repositoryRoot(found[0], runner)
	case err != nil:
		return "", err
	}
	root, gitDir, commonDir := found[0], found[1], found[2]
	if gitDir == commonDir {
		return root, nil
	}
	return repositoryRoot(commonDir, runner)
}

// lookFor is nil when dir is on disk, and ErrDirGone when it isn't.
func lookFor(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), diskBound)
	defer cancel()
	_, err := within(ctx, func() (os.FileInfo, error) { return stat(dir) })
	if errors.Is(err, fs.ErrNotExist) {
		return ErrDirGone
	}
	return err
}

// repositoryRoot is the root of the repository whose own directory is
// commonDir: the folder that holds it, or, for one kept elsewhere, the main
// working tree it names, as a submodule's does, else commonDir itself.
func repositoryRoot(commonDir string, runner CommandRunner) (string, error) {
	switch filepath.Base(commonDir) {
	case ".git", ".bare":
		return filepath.Dir(commonDir), nil
	}
	out, err := runner.Run("git", "-C", commonDir, "config", "--default", "", "--get", "core.worktree")
	if err != nil {
		return "", err
	}
	switch tree := strings.TrimSpace(out); {
	case tree == "":
		return commonDir, nil
	case filepath.IsAbs(tree):
		return filepath.Clean(tree), nil
	default:
		return filepath.Join(commonDir, tree), nil
	}
}

// revParse asks git, in dir, for each of the paths asked, all absolute.
func revParse(dir string, runner CommandRunner, asked ...string) ([]string, error) {
	out, err := runner.Run("git", append([]string{"-C", dir, "rev-parse", "--path-format=absolute"}, asked...)...)
	if err != nil {
		return nil, err
	}
	paths := strings.Split(strings.TrimSpace(out), "\n")
	if len(paths) != len(asked) {
		return nil, fmt.Errorf("git answered %q for %s in %s", out, strings.Join(asked, " "), dir)
	}
	return paths, nil
}
