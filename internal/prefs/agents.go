package prefs

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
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

// textOf is value's text, empty where it is no string.
func textOf(value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) != nil {
		return ""
	}
	return text
}

// blank is whether text holds nothing that shows.
func blank(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r != ' ' && unicode.IsPrint(r) })
}
