package attachkeys

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

var defaultKeys = map[Action]Key{
	Detach:        {mods: modAlt, char: 'd'},
	DetachToShell: {mods: modAlt | modShift, char: 'd'},
	Kill:          {mods: modAlt, char: 'q'},
	KillToShell:   {mods: modAlt | modShift, char: 'q'},
	Snooze:        {mods: modAlt, char: 'z'},
	SnoozeToShell: {mods: modAlt | modShift, char: 'z'},
}

// Bindings holds the keys bound to each action. An action bound to none is
// off.
type Bindings map[Action][]Key

// Defaults binds each action to its default key.
func Defaults() Bindings {
	b := Bindings{}
	for a, k := range defaultKeys {
		b[a] = []Key{k}
	}
	return b
}

// String names each action and its keys, or off.
func (b Bindings) String() string {
	parts := make([]string, 0, len(actions))
	for _, a := range actions {
		keys := "off"
		if bound := b[a]; len(bound) > 0 {
			names := make([]string, 0, len(bound))
			for _, k := range bound {
				names = append(names, k.String())
			}
			keys = strings.Join(names, ", ")
		}
		parts = append(parts, a.String()+" "+keys)
	}
	return strings.Join(parts, "; ")
}

// Warning names something in the keys config the runner can't use, and why.
type Warning struct {
	// Action fell back to its default or, with TakenBy, lost it to that, which
	// configured the key, and has none; zero for a warning about no one action.
	Action, TakenBy Action
	// Value is what the warning is about: the default lost, a key or an entry's
	// name quoted, any other value as JSON.
	Value string
	// Reason completes a sentence whose subject is Value. For a warning about
	// no one action, it also says what the runner does instead. A default lost has
	// none.
	Reason string
}

// String says what became of what, and why.
func (w Warning) String() string {
	switch {
	case w.Action == 0:
		return fmt.Sprintf("keys: %s %s", w.Value, w.Reason)
	case w.TakenBy != 0:
		return fmt.Sprintf("%s has no key: its default, %s, is bound to %s", w.Action, w.Value, w.TakenBy)
	}
	return fmt.Sprintf("%s falls back to %s: %s %s", w.Action, defaultKeys[w.Action], w.Value, w.Reason)
}

// Parse reads config.json's keys object. A missing entry keeps its action's
// default, and an unknown one is ignored. An entry that doesn't parse, or
// binds a key the runner refuses, falls back to its action's default; so does
// each of two actions configured with one key. A key configured for one action
// is no other's: one that has it only by default is left with none. Every
// fallback, default lost and unknown entry returns a warning.
func Parse(raw json.RawMessage) (Bindings, []Warning) {
	b := Defaults()
	if len(raw) == 0 {
		return b, nil
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return b, []Warning{{Value: compactJSON(raw), Reason: "is not an object, so every action keeps its default"}}
	}

	var warnings []Warning
	configured := map[Action]bool{}
	for _, a := range actions {
		value, ok := entries[a.String()]
		if !ok {
			continue
		}
		keys, w := parseEntry(value)
		if w != nil {
			w.Action = a
			warnings = append(warnings, *w)
			continue
		}
		b[a], configured[a] = keys, true
	}
	warnings = append(warnings, settleClashes(b, configured)...)
	warnings = append(warnings, giveUpDefaults(b, configured)...)
	return b, append(warnings, unknownEntries(entries)...)
}

// unknownEntries names each entry that is no action's, in sorted order.
func unknownEntries(entries map[string]json.RawMessage) []Warning {
	var warnings []Warning
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		if !slices.ContainsFunc(actions, func(a Action) bool { return a.String() == name }) {
			warnings = append(warnings, Warning{Value: strconv.Quote(name), Reason: "is not an action, so it is ignored"})
		}
	}
	return warnings
}

// parseEntry reads one action's value: a key, or a list of keys. The warning
// it returns names no action.
func parseEntry(value json.RawMessage) ([]Key, *Warning) {
	texts, ok := keyTexts(value)
	if !ok {
		return nil, &Warning{Value: compactJSON(value), Reason: "is not a key or a list of keys"}
	}
	keys := []Key{}
	for _, text := range texts {
		k, err := bindable(text)
		if err != nil {
			return nil, &Warning{Value: strconv.Quote(text), Reason: err.Error()}
		}
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func keyTexts(value json.RawMessage) ([]string, bool) {
	var v any
	if err := json.Unmarshal(value, &v); err != nil {
		return nil, false
	}
	switch v := v.(type) {
	case string:
		return []string{v}, true
	case []any:
		texts := make([]string, 0, len(v))
		for _, e := range v {
			text, ok := e.(string)
			if !ok {
				return nil, false
			}
			texts = append(texts, text)
		}
		return texts, true
	}
	return nil, false
}

func bindable(text string) (Key, error) {
	k, err := parseKey(text)
	if err != nil {
		return Key{}, err
	}
	return k, refusal(k)
}

// settleClashes falls back each of two actions configured with one key, but for one
// configured with its own default alone, which holds it, until no two share one. Each
// round leaves at least one fewer configured, since no two actions have one default.
func settleClashes(b Bindings, configured map[Action]bool) []Warning {
	var warnings []Warning
	for {
		k, first, second, ok := findClash(b, configured)
		if !ok {
			return warnings
		}
		for _, pair := range [][2]Action{{first, second}, {second, first}} {
			mine, theirs := pair[0], pair[1]
			if holdsDefault(b, mine) {
				continue
			}
			warnings = append(warnings, Warning{
				Action: mine,
				Value:  strconv.Quote(k.String()),
				Reason: "is also bound to " + theirs.String(),
			})
			b[mine] = []Key{defaultKeys[mine]}
			configured[mine] = false
		}
	}
}

func holdsDefault(b Bindings, a Action) bool { return slices.Equal(b[a], []Key{defaultKeys[a]}) }

// giveUpDefaults leaves each action that isn't configured with no key where another is
// configured with its default.
func giveUpDefaults(b Bindings, configured map[Action]bool) []Warning {
	var warnings []Warning
	for _, a := range actions {
		key := defaultKeys[a]
		taker := slices.IndexFunc(actions, func(other Action) bool { return configured[other] && slices.Contains(b[other], key) })
		if configured[a] || taker < 0 {
			continue
		}
		warnings = append(warnings, Warning{Action: a, Value: key.String(), TakenBy: actions[taker]})
		b[a] = nil
	}
	return warnings
}

// findClash finds a key two actions are configured with. Two bindable keys never
// send the same bytes, as refusal sees to and a test pins, so a key is the
// whole of what the matcher tells apart.
func findClash(b Bindings, configured map[Action]bool) (Key, Action, Action, bool) {
	owners := map[Key]Action{}
	for _, a := range actions {
		if !configured[a] {
			continue
		}
		for _, k := range b[a] {
			if owner, ok := owners[k]; ok && owner != a {
				return k, owner, a, true
			}
			owners[k] = a
		}
	}
	return Key{}, 0, 0, false
}

func compactJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}
