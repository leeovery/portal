package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/shellquote"
)

// maxAttempts bounds the fresh nanoids a mint draws when names it composes
// are held already.
const maxAttempts = 10

func ShellFromEnv() string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return "/bin/sh"
	}
	return shell
}

// ShellCommand is the argv that runs command in a new session as shell code:
// the words joined with spaces and read by the user's interactive shell, which
// then re-execs itself, so the session outlives the command. The re-exec takes
// a line of its own, so a command ending in "&", a comment or a newline still
// reaches it. The backend execs an argv directly and ends the session when it
// exits, so a nil argv, the backend's own login shell, stands for no command.
func ShellCommand(command []string, shell string) []string {
	if len(command) == 0 {
		return nil
	}
	return []string{shell, "-ic", strings.Join(command, " ") + "\nexec " + shellquote.SingleFor(shell, shell)}
}

// LoginShellCommand is ShellCommand with each of its shells a login shell, as a
// new terminal window's is, so the command has all that the user's profile sets.
// A csh takes -l with no other flag, so there the command runs in a shell that
// reads .cshrc alone, and only the one after it is a login shell. A command whose
// line the user's shell can't be given (LineShell) is run by another, which
// outlives a Ctrl-C the command dies of, as an interactive shell does.
func LoginShellCommand(command []string, shell string) []string {
	argv := ShellCommand(command, shell)
	if argv == nil {
		return nil
	}
	if by := LineShell(shell); by != shell {
		return []string{by, "-lc", "trap : INT QUIT TERM\n" + strings.Join(command, " ") + "\nexec " + loginShell(shell)}
	}
	flags := "-lic"
	if name := filepath.Base(shell); name == "csh" || name == "tcsh" {
		flags = "-ic"
	}
	return []string{shell, flags, argv[2] + " -l"}
}

// LineShell is the shell that reads a LoginShellCommand's line, and so the one
// its words are to be quoted for: the user's, shell, unless Portal can't quote
// for it.
func LineShell(shell string) string {
	if shellquote.Knows(shell) {
		return shell
	}
	return "/bin/sh"
}

// loginShell is the words that become shell as the backend starts a session's
// own, named after a dash, by a program every sh can run: not each can set an
// argv[0], nor each shell take a flag to be a login one.
func loginShell(shell string) string {
	return shellquote.Join([]string{"/bin/bash", "-c", `exec -a "-${0##*/}" "$0"`, shell})
}

// GitResolver asks git about a directory. Resolve is its git root, a worktree's
// being its own, and Project the project a session made there belongs to, a
// worktree's being the repository it was made from. A Project that fails has no
// answer, and logs its own failure.
type GitResolver interface {
	Resolve(dir string) (string, error)
	Project(ctx context.Context, dir string) (string, error)
}

// ProjectStore remembers the projects sessions are made in. Upsert returns the
// name the project goes by, valid whatever its error, and logs its own failure.
type ProjectStore interface {
	Upsert(path, name, via string) (string, error)
}

// Backend is what minting needs of the session backend.
type Backend interface {
	Exists(ctx context.Context, name string) (bool, error)
	ValidateName(name string) error
	Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error)
}

// Created is a session a SessionCreator made.
type Created struct {
	Name string
	// Dir is the directory the session was made in: the git root of the one
	// asked for.
	Dir string
	// Project is the directory of the project Dir is in, empty when git gave
	// no answer.
	Project string
	// At is when the backend made it, and PID the process it runs, each zero
	// when the new session did not say.
	At  time.Time
	PID int
}

type SessionCreator struct {
	git     GitResolver
	store   ProjectStore
	backend Backend
	gen     IDGenerator
	shell   string
	// wrap is the argv that runs a command in shell.
	wrap func(command []string, shell string) []string
	// under is the argv every command runs under, its own following it.
	under []string
}

// NewSessionCreator resolves the user's shell from $SHELL at construction time.
func NewSessionCreator(git GitResolver, store ProjectStore, b Backend, gen IDGenerator) *SessionCreator {
	return &SessionCreator{
		git:     git,
		store:   store,
		backend: b,
		gen:     gen,
		shell:   ShellFromEnv(),
		wrap:    ShellCommand,
	}
}

// Under is a copy of sc that runs each session's command under helper, a program
// and its arguments, which is handed the command's own argv after them. A
// session with no command runs its shell with no helper.
func (sc *SessionCreator) Under(helper ...string) *SessionCreator {
	c := *sc
	c.under = helper
	return &c
}

// InLoginShell is a copy of sc that runs each session's command in a login shell.
func (sc *SessionCreator) InLoginShell() *SessionCreator {
	c := *sc
	c.wrap = LoginShellCommand
	return &c
}

// Create makes a detached session at dir's git root, in the project that is in,
// which is remembered. A non-empty command runs in the session's shell.
func (sc *SessionCreator) Create(ctx context.Context, dir string, command []string) (Created, error) {
	root, err := sc.git.Resolve(dir)
	if err != nil {
		return Created{}, fmt.Errorf("failed to resolve directory: %w", err)
	}
	found, err := sc.git.Project(ctx, root)
	if err != nil {
		found = ""
	}
	argv := sc.wrap(command, sc.shell)
	if len(argv) > 0 {
		argv = slices.Concat(sc.under, argv)
	}
	made, err := sc.mint(ctx, sc.remember(root, found), root, argv)
	if err != nil {
		return Created{}, err
	}
	return Created{Name: made.Name, Dir: root, Project: found, At: made.Created, PID: made.PID}, nil
}

// remember saves the project found, or root itself when git found none, and
// returns the name a session made in root opens with: the project's stored
// one, or a worktree's own folder's, which tells its sessions from those of
// the repository it was made from. A project the store cannot record stops no
// session.
func (sc *SessionCreator) remember(root, found string) string {
	saved := cmp.Or(found, root)
	name, _ := sc.store.Upsert(saved, project.DefaultName(saved), "internal")
	if saved != root {
		return filepath.Base(root)
	}
	return name
}

// mint creates the session under a fresh name opening with opening, drawing
// another nanoid for a name held already: one Exists reports, one that does not
// answer, or one Create refuses, as it refuses a name held under another case.
func (sc *SessionCreator) mint(ctx context.Context, opening, dir string, argv []string) (backend.Session, error) {
	for range maxAttempts {
		suffix, err := sc.gen()
		if err != nil {
			return backend.Session{}, fmt.Errorf("failed to generate session ID: %w", err)
		}
		name, err := SessionName(opening, suffix, sc.backend.ValidateName)
		if err != nil {
			return backend.Session{}, fmt.Errorf("failed to name a session for %q: %w", opening, err)
		}
		held, err := sc.backend.Exists(ctx, name)
		if err != nil && !errors.Is(err, backend.ErrTimeout) {
			return backend.Session{}, fmt.Errorf("failed to check session %q: %w", name, err)
		}
		if held || err != nil {
			continue
		}
		made, err := sc.backend.Create(ctx, name, dir, argv)
		if errors.Is(err, backend.ErrSessionExists) {
			continue
		}
		if err != nil {
			return backend.Session{}, fmt.Errorf("failed to create session: %w", err)
		}
		return made, nil
	}
	return backend.Session{}, fmt.Errorf("failed to generate a unique session name after %d attempts", maxAttempts)
}
