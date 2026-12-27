package foreground

import (
	"path"
	"slices"
	"strings"
)

// Role is what a shell was started for.
type Role uint8

const (
	// Prompt is to be typed at.
	Prompt Role = iota
	// Wrapper is to run the command it was given, as a resume command's is, so it
	// is what runs under it that counts.
	Wrapper
	// Script is to run a script file, which is a program like any other.
	Script
)

// options are those of a shell's that take the next argument for their value,
// which is never taken for its script: letters, and whole words.
type options struct {
	letters string
	words   []string
}

var (
	posixOptions = options{letters: "oO", words: []string{"rcfile", "init-file", "emulate"}}
	fishOptions  = options{letters: "CdDfop", words: []string{
		"init-command", "debug", "debug-output", "debug-stack-frames", "features", "profile", "profile-startup",
	}}
)

// unknownOptions are the shells whose options Portal doesn't know, by the
// kernel's names for them. One given any says no script.
var unknownOptions = []string{"nu", "pwsh", "elvish"}

// Shell is what the shell the kernel calls command was started for, by the argv
// it was exec'd with, and the name of its script. The script is the one argument
// used, and nothing after it is looked at.
func Shell(command string, argv []string) (Role, string) {
	if len(argv) == 0 {
		return Prompt, ""
	}
	known, takes := !slices.Contains(unknownOptions, command), posixOptions
	if command == "fish" {
		takes = fishOptions
	}
	for args := argv[1:]; len(args) > 0; {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "-", arg == "--":
			if len(args) == 0 {
				return Prompt, ""
			}
			return scriptAt(args[0])
		case !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+"):
			return scriptAt(arg)
		case arg == "-c":
			return Wrapper, ""
		case !known:
			return Prompt, ""
		}
		role, decided, valued := takes.read(arg)
		if decided {
			return role, ""
		}
		args = args[min(valued, len(args)):]
	}
	return Prompt, ""
}

// scriptAt is a shell running the script at file. One no file's name tells, as a
// pipe is, says no more than a command does.
func scriptAt(file string) (Role, string) {
	if name := shown(path.Base(file)); name != "" && !strings.HasPrefix(file, "/dev/") {
		return Script, name
	}
	return Wrapper, ""
}

// read is what the option arg says of its shell, decided where it settles that,
// and how many arguments after it are its value.
func (o options) read(arg string) (role Role, decided bool, valued int) {
	if word, long := strings.CutPrefix(arg, "--"); long {
		word, _, attached := strings.Cut(word, "=")
		if !attached && slices.Contains(o.words, word) {
			valued = 1
		}
		return Wrapper, word == "command", valued
	}
	letters := arg[1:]
	for i, letter := range letters {
		switch {
		case letter == 'c':
			return Wrapper, true, 0
		case letter == 's':
			// It reads what is typed, or piped, to it: what follows are its parameters.
			return Prompt, true, 0
		case strings.ContainsRune(o.letters, letter):
			if i == len(letters)-1 {
				valued = 1
			}
			return Prompt, false, valued
		}
	}
	return Prompt, false, 0
}
