// Package hookinput makes a command out of what a program's hook hands over:
// one JSON object on standard input, whose members fill the {name}s a command
// is written with. It knows no program and none of their members.
package hookinput

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/leeovery/portal/internal/shellquote"
)

// maxInput is the most read for one object, far past what any hook hands over.
const maxInput = 1 << 20

// ErrNoCommand is a command with nothing in it to run.
var ErrNoCommand = errors.New("the command is empty")

// ErrNotObject is an input that holds no JSON object whole within maxInput.
var ErrNotObject = errors.New("the hook handed over no JSON object")

// MemberError is a {name} whose member can't fill it.
type MemberError struct {
	Name string
	// Reason says what is wrong with the member, as "it is empty" does, or with
	// where the {name} stands.
	Reason string
}

func (e *MemberError) Error() string {
	return fmt.Sprintf("{%s} can't be filled in: %s", e.Name, e.Reason)
}

// placeholder is a {name}, or the shell's own ${name}, which stays as it is.
var placeholder = regexp.MustCompile(`\$?\{[A-Za-z_][A-Za-z0-9_-]*\}`)

// Fill reads one JSON object from input, and returns command with each {name}
// replaced by the text of that member, quoted to reach the shell as one word
// or as part of one, inside quotes of the command's own too. It reads no
// further than the object's end, so an input left open doesn't hold it up. A
// member that is missing, empty or not text fails the whole command, as does
// one holding a control character, which no id or path has and which would
// break the command's line, and a {name} where no quotes keep the shell from
// running what is put there.
func Fill(command string, input io.Reader) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", ErrNoCommand
	}
	members, err := object(input)
	if err != nil {
		return "", err
	}
	var filled strings.Builder
	end := 0
	for _, at := range placeholder.FindAllStringIndex(command, -1) {
		if command[at[0]] == '$' {
			continue
		}
		name := command[at[0]+1 : at[1]-1]
		quote, safe := openQuote(command[:at[0]])
		if !safe {
			return "", &MemberError{Name: name, Reason: "it stands in a $( ) inside quotes, or in backticks, where the shell would run what it holds"}
		}
		value, err := text(members, name)
		if err != nil {
			return "", err
		}
		filled.WriteString(command[end:at[0]] + quote + shellquote.Single(value) + quote)
		end = at[1]
	}
	return filled.String() + command[end:], nil
}

func object(input io.Reader) (map[string]json.RawMessage, error) {
	var members map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(input, maxInput)).Decode(&members); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotObject, err)
	}
	if members == nil {
		return nil, ErrNotObject
	}
	return members, nil
}

func text(members map[string]json.RawMessage, name string) (string, error) {
	raw, ok := members[name]
	if !ok {
		return "", &MemberError{Name: name, Reason: "it is missing"}
	}
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return "", &MemberError{Name: name, Reason: "it is not text"}
	}
	switch {
	case *value == "":
		return "", &MemberError{Name: name, Reason: "it is empty"}
	case strings.ContainsFunc(*value, unicode.IsControl):
		return "", &MemberError{Name: name, Reason: "it holds a control character"}
	}
	return *value, nil
}

// openQuote is the quote a shell reading script is inside at its end, "" for
// none: a value put there closes it, stands in quotes of its own and opens it
// again. safe is false where that isn't sure to hold the value: anywhere in
// backticks, which the shell reads once for their own escapes first, and in a
// $( ) that stands in double quotes.
func openQuote(script string) (quote string, safe bool) {
	open := unclosed(script)
	quoted := slices.Index(open, `"`)
	if slices.Contains(open, "`") || quoted >= 0 && slices.Contains(open[quoted:], "(") {
		return "", false
	}
	if len(open) == 0 || open[len(open)-1] == "(" {
		return "", true
	}
	return open[len(open)-1], true
}

// unclosed is each quote, backtick and $( that script opens and doesn't close,
// outermost first, a ( inside a $( ) among them.
func unclosed(script string) []string {
	var open []string
	for i := 0; i < len(script); i++ {
		in := ""
		if len(open) > 0 {
			in = open[len(open)-1]
		}
		switch c := script[i : i+1]; {
		case in == "'" && c != "'":
		case c == `\`:
			i++
		case in != "(" && c == in, in == "(" && c == ")":
			open = open[:len(open)-1]
		case c == `"`, c == "`", c == "'" && in != `"`, c == "(" && (in == "(" || strings.HasSuffix(script[:i], "$")):
			open = append(open, c)
		}
	}
	return open
}
