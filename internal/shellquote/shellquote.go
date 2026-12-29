// Package shellquote holds the rule for composing a string a shell will later
// word-split: quoting one value as exactly one word, rendering a whole argv as one
// command line, and splitting such a line into its words again. It depends on the
// standard library alone, so packages that must not import each other — the
// restore engine, the session tree and the host-terminal spawn service among them
// — can each reach the rule without an edge between them.
package shellquote

import (
	"path/filepath"
	"strings"
)

// Single wraps s in POSIX single quotes so it survives as one word when a shell
// word-splits the string it is composed into. An embedded single quote is
// escaped with the close-escape-reopen idiom, since single quotes admit no
// backslash escape of their own; an empty s renders as an empty quoted word
// rather than disappearing.
func Single(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SingleFor is Single for a line that the shell at the path shell reads, which
// may be no POSIX one. A fish reads a backslash in single quotes, and a csh a !,
// which is its history there too, and the end of a line.
func SingleFor(shell, s string) string {
	switch filepath.Base(shell) {
	case "fish":
		return "'" + inFish.Replace(s) + "'"
	case "csh", "tcsh":
		return inCsh.Replace(Single(s))
	}
	return Single(s)
}

var (
	inFish = strings.NewReplacer(`\`, `\\`, "'", `\'`)
	inCsh  = strings.NewReplacer("!", `\!`, "\n", "\\\n")
)

// Join renders argv as one shell command line: every element quoted through
// Single, joined by the separator a shell reads as a word boundary, so a value
// holding spaces, quotes, an expansion or a newline reaches the command it is
// composed into as the single argument it left as. An empty argv renders as the
// empty string.
func Join(argv []string) string {
	words := make([]string, len(argv))
	for i, arg := range argv {
		words[i] = Single(arg)
	}
	return strings.Join(words, " ")
}

// Readable renders argv as one command line for a person to read: a word a
// shell reads back unchanged is left bare and any other is quoted through
// Single, so where one argument ends stays plain without every word carrying
// quotes. An empty argv renders as the empty string.
func Readable(argv []string) string {
	words := make([]string, len(argv))
	for i, arg := range argv {
		words[i] = arg
		if !bare(arg) {
			words[i] = Single(arg)
		}
	}
	return strings.Join(words, " ")
}

// Knows reports whether SingleFor and Line quote for the shell at the path
// shell: a POSIX one by its name, a fish or a csh.
func Knows(shell string) bool {
	switch filepath.Base(shell) {
	case "sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "yash", "fish", "csh", "tcsh":
		return true
	}
	return false
}

// Line renders argv as one line for the shell at the path shell to run, quoting
// as SingleFor does. The first word is left bare where it can be, so an alias
// answers to it, and no other is: a zsh expands a global alias wherever it
// stands. An empty argv renders as the empty string.
func Line(shell string, argv []string) string {
	words := make([]string, len(argv))
	for i, arg := range argv {
		words[i] = arg
		if i > 0 || !bare(arg) {
			words[i] = SingleFor(shell, arg)
		}
	}
	return strings.Join(words, " ")
}

// bare reports whether a shell reads arg back unchanged with no quotes. One
// starting with = is expanded by zsh to a command's path, and one starting with
// % may be by a fish.
func bare(arg string) bool {
	return arg != "" && !strings.ContainsAny(arg[:1], "=%") && !strings.ContainsFunc(arg, needsQuoting)
}

func needsQuoting(r rune) bool {
	switch {
	case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
		return false
	}
	return !strings.ContainsRune("_@%+=:,./-", r)
}
