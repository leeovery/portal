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

// options are those of a shell's that take a value, which is never taken for its
// script: letters, and whole words.
type options struct {
	letters string
	words   []string
	// joined is that a letter's value is the rest of its argument, where there is
	// any. Without it each takes the next argument, whatever is joined to it.
	joined bool
}

var (
	bashOptions = options{letters: "oO", words: []string{"rcfile", "init-file"}}
	zshOptions  = options{letters: "o", words: []string{"emulate"}, joined: true}
	fishOptions = options{letters: "CdDfop", joined: true, words: []string{
		"init-command", "debug", "debug-output", "debug-stack-frames", "features", "profile", "profile-startup",
	}}
)

// optionsOf are those of the shell the kernel calls command. ksh's are read as
// zsh's are, and dash's as bash's.
func optionsOf(command string) options {
	switch command {
	case "fish":
		return fishOptions
	case "zsh", "ksh", "mksh":
		return zshOptions
	}
	return bashOptions
}

// unknownOptions are the shells whose options Portal doesn't know, by the
// kernel's names for them. One given any says no script.
var unknownOptions = []string{"nu", "pwsh", "elvish"}

// Shell is what the shell the kernel calls command was started for, by the argv
// it was exec'd with, and the name of its script. One given nothing to run is at a
// prompt only where typed says that it is typed at: any other runs what it reads,
// as "curl … | bash" has it do. It fails as typed does.
func Shell(command string, argv []string, typed func() (bool, error)) (Role, string, error) {
	role, script := givenBy(command, argv)
	if role != Prompt {
		return role, script, nil
	}
	at, err := typed()
	if err == nil && !at {
		role = Wrapper
	}
	return role, "", err
}

// givenBy is Shell by argv alone. The script is the one argument used, and nothing
// after it is looked at.
func givenBy(command string, argv []string) (Role, string) {
	if len(argv) == 0 {
		return Prompt, ""
	}
	known, takes := !slices.Contains(unknownOptions, command), optionsOf(command)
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
	typed := false
	for i, letter := range arg[1:] {
		switch {
		case letter == 'c':
			return Wrapper, true, 0
		case letter == 's':
			// It reads what is typed, or piped, to it: what follows are its parameters.
			typed = true
		case !strings.ContainsRune(o.letters, letter):
		case !o.joined || i == len(arg)-2:
			valued++
		default:
			return Prompt, typed, 0
		}
	}
	return Prompt, typed, valued
}
