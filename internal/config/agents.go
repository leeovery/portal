package config

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/leeovery/portal/internal/printable"
)

// Agent is a program the new-session card starts: its name there, and the command
// that starts it, as the user wrote each. Run may hold a secret, so nothing but the
// session it starts is ever given it.
type Agent struct {
	Name, Run string
}

// parseAgents is each agent raw lists, and why each entry left out was: by its place in
// the list, the first being 1, and never by anything it holds.
func parseAgents(raw json.RawMessage) (agents []Agent, leftOut []string) {
	if len(raw) == 0 {
		return nil, nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, []string{"the setting is not a list, so there are none"}
	}
	for i, entry := range entries {
		a, wrong := parseAgent(entry)
		if wrong != "" {
			leftOut = append(leftOut, fmt.Sprintf("entry %d %s, so it is left out", i+1, wrong))
			continue
		}
		agents = append(agents, a)
	}
	return agents, leftOut
}

func parseAgent(entry json.RawMessage) (a Agent, wrong string) {
	var fields struct{ Name, Run json.RawMessage }
	if json.Unmarshal(entry, &fields) != nil {
		return Agent{}, "is not an object"
	}
	a = Agent{Name: textOf(fields.Name), Run: textOf(fields.Run)}
	switch {
	case blank(a.Name):
		return Agent{}, "has no usable name"
	case blank(a.Run):
		return Agent{}, "has no usable run"
	}
	return a, ""
}

// textOf is value's text, empty where it is no string, or one the decoder would change
// to read: another command would run than was written.
func textOf(value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) != nil || !utf8.Valid(value) || halfEscaped(value) {
		return ""
	}
	return text
}

// halfEscaped is whether quoted, a valid JSON string, escapes half of a surrogate pair
// without the other.
func halfEscaped(quoted []byte) bool {
	for i := 0; i < len(quoted); i++ {
		if quoted[i] != '\\' {
			continue
		}
		first := escapedUnit(quoted[i:])
		i++
		if !utf16.IsSurrogate(first) {
			continue
		}
		i += len(`uXXXX`)
		if utf16.DecodeRune(first, escapedUnit(quoted[i:])) == unicode.ReplacementChar {
			return true
		}
		i += len(`\uXXXX`) - 1
	}
	return false
}

// escapedUnit is the code unit text begins by escaping, -1 where it begins with none.
func escapedUnit(text []byte) rune {
	if len(text) < len(`\uXXXX`) || text[0] != '\\' || text[1] != 'u' {
		return -1
	}
	unit, err := strconv.ParseUint(string(text[2:6]), 16, 16)
	if err != nil {
		return -1
	}
	return rune(unit)
}

// blank is whether text holds nothing that is drawn, a joiner with nothing to join
// among it.
func blank(text string) bool {
	return !strings.ContainsFunc(printable.Blanked(text), func(r rune) bool { return r != zeroWidthJoiner && !unicode.IsSpace(r) })
}

const zeroWidthJoiner = '\u200d'
