// Package proctable reads this user's processes from the kernel: which are
// running and which have exited, their parents, when each started, whether it
// has a controlling terminal, the argv and environment each was exec'd with,
// the directory each works in, whether each reads a terminal, and the Unix
// sockets each is connected to. It reads them on darwin alone; elsewhere every
// read fails with ErrUnsupported.
package proctable

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// ErrUnsupported is every read on a system the package can't read.
var ErrUnsupported = errors.New("the process table is read only on darwin")

// ErrGone is a read of a process that has exited or is exiting, a zombie
// among them.
var ErrGone = errors.New("the process has exited")

// errMalformed is a kern.procargs2 buffer that doesn't parse.
var errMalformed = errors.New("malformed kern.procargs2")

// pathAlign is what the kernel pads the executable path to, with NULs, before
// argv: the pointer size.
const pathAlign = 8

// Process is one of this user's processes as the kernel lists it.
type Process struct {
	PID, PPID int
	// Started is when the process was made, to the microsecond, which tells it
	// from a later one given the same pid. An exec doesn't change it.
	Started time.Time
	// Group is the process's process group.
	Group int
	// Terminal reports whether the process has a controlling terminal.
	Terminal bool
	// ForegroundGroup is the process group in the foreground of the
	// process's controlling terminal, the one the terminal's input reaches;
	// meaningless without a terminal.
	ForegroundGroup int
	// Forked reports a process that has exec'd nothing since it was forked, as a
	// subshell has not, so that its arguments are its parent's.
	Forked bool
	// Stopped reports a process that runs no further until it is continued, as
	// one suspended with ctrl-Z doesn't.
	Stopped bool
	// Gone reports a process that has exited or is exiting, a zombie among
	// them, which List still lists.
	Gone bool
	// Command is the name the kernel keeps for the file the process exec'd,
	// cut to 16 bytes: zmx for zmx however argv[0] reads, and zsh for a login
	// shell whose argv[0] is -zsh.
	Command string
}

// shells are the kernel's names for the shells. A login shell's name, unlike
// its argv[0], has no dash, and a script run by its #! line has its shell's.
var shells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true,
	"ksh": true, "mksh": true, "tcsh": true, "csh": true,
	"nu": true, "pwsh": true, "elvish": true,
}

// Table is a listing of the processes, by pid.
type Table map[int]Process

// TableOf is the listing procs as a Table.
func TableOf(procs []Process) Table {
	t := make(Table, len(procs))
	for _, p := range procs {
		t[p.PID] = p
	}
	return t
}

// HavingTerminal is every process that has the terminal p is on: each live one
// in its foreground group, and each ancestor of one, as a program that waits on
// a shell it runs, whose jobs have groups of their own, is. A process on no
// terminal is on none that any has.
func (t Table) HavingTerminal(p Process) map[int]bool {
	having := map[int]bool{}
	if !p.Terminal {
		return having
	}
	for _, member := range t {
		if member.Group != p.ForegroundGroup || member.Gone {
			continue
		}
		for at := member.PID; at > 0 && !having[at]; at = t[at].PPID {
			having[at] = true
		}
	}
	return having
}

// Shell reports whether the process runs a shell, a shell script's included.
func (p Process) Shell() bool { return shells[p.Command] }

// TypedAt reports whether the process, a shell given nothing to run, is one typed at,
// by reads, which is ReadsTerminal: it reads the terminal and leads its process group,
// as a shell at a prompt does. Any other runs what it reads, as "curl … | bash" has it
// do, a line of which may read the terminal in its place. One forked from another
// leads no group that says so, and runs only what the shell does itself.
func (p Process) TypedAt(reads func(pid int) (bool, error)) (bool, error) {
	if !p.Forked && p.Group != p.PID {
		return false, nil
	}
	return reads(p.PID)
}

// Describe names pid for an error or the log, by the kernel's name for what it
// runs while it can be read. It says nothing of its arguments, which are
// somebody's own command and may hold a secret.
func Describe(pid int) string {
	p, err := Read(pid)
	if err != nil {
		return fmt.Sprintf("process %d", pid)
	}
	return fmt.Sprintf("process %d, a %q", pid, p.Command)
}

// Args is a process's argv and environment as the kernel keeps them from its
// exec, and the path of the file it exec'd, a script's being its interpreter. A
// process that forked without exec, as a zmx daemon does, keeps its parent's. macOS hides a platform binary's environment, /bin/sh's among
// them, so Env is empty for one.
type Args struct {
	Path string
	Argv []string
	Env  []string
}

// parseArgs reads kern.procargs2: argc as a native int32, the executable's
// path, NUL padding to a multiple of pathAlign, argc NUL-terminated
// arguments, then the environment's NUL-terminated entries, up to an empty one
// or the end. What follows the environment is the loader's. Only the padding
// is skipped, so an empty argv[0] is read as one.
func parseArgs(raw []byte) (Args, error) {
	if len(raw) < 4 {
		return Args{}, fmt.Errorf("%w: %d bytes", errMalformed, len(raw))
	}
	argc := int(int32(binary.NativeEndian.Uint32(raw)))
	if argc < 0 {
		return Args{}, fmt.Errorf("%w: argc %d", errMalformed, argc)
	}
	rest := raw[4:]
	path := bytes.IndexByte(rest, 0)
	if path < 0 {
		return Args{}, fmt.Errorf("%w: unterminated executable path", errMalformed)
	}
	argv := (path + pathAlign) &^ (pathAlign - 1)
	if argv > len(rest) || bytes.ContainsFunc(rest[path:argv], func(r rune) bool { return r != 0 }) {
		return Args{}, fmt.Errorf("%w: executable path padding", errMalformed)
	}
	args := Args{Path: string(rest[:path])}
	rest = rest[argv:]
	for range argc {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			return Args{}, fmt.Errorf("%w: %d of %d arguments", errMalformed, len(args.Argv), argc)
		}
		args.Argv = append(args.Argv, string(rest[:end]))
		rest = rest[end+1:]
	}
	for {
		end := bytes.IndexByte(rest, 0)
		if end <= 0 {
			return args, nil
		}
		args.Env = append(args.Env, string(rest[:end]))
		rest = rest[end+1:]
	}
}
