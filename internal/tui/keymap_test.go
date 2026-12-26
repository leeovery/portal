package tui

import (
	"slices"
	"testing"
)

func TestSessionsKeymap(t *testing.T) {
	entries := sessionsKeymap()

	t.Run("it names each of the list's keys once, in the order help lists them", func(t *testing.T) {
		var keys []string
		for _, e := range entries {
			keys = append(keys, e.Key)
			if e.Action == "" || e.HelpAction == "" {
				t.Errorf("%q says nothing of what it does: %+v", e.Key, e)
			}
		}
		want := []string{"↑↓", "^↑/↓", "⏎", "␣", "⇧↑/↓", "Home/End", "s", "→", "h", "g", "n", "/", "z", "r", "k", "e", "m", "x", "t", "q", "esc", "?"}
		if !slices.Equal(keys, want) {
			t.Errorf("keys %q, want %q", keys, want)
		}
	})

	t.Run("only a kill is destructive", func(t *testing.T) {
		for _, e := range entries {
			if e.Destructive != (e.Key == "k") {
				t.Errorf("%q Destructive = %v", e.Key, e.Destructive)
			}
		}
	})

	t.Run("every key a footer names is one of them", func(t *testing.T) {
		for _, keys := range [][]string{footerKeys, groupedFooterKeys, emptyListKeys} {
			if got := keysNamed(entries, keys); len(got) != len(keys) {
				t.Errorf("%q finds %+v", keys, got)
			}
		}
	})
}

func TestNavKeymapEntries(t *testing.T) {
	shared := navKeymapEntries()

	t.Run("it declares the non-core nav and page rows in that order", func(t *testing.T) {
		want := []keymapEntry{
			{Key: "↑↓", HelpKey: "↑/↓", Action: "navigate", HelpAction: "Move selection"},
			{Key: "^↑/↓", Action: "page", HelpAction: "Next / prev page"},
		}
		if len(shared) != len(want) {
			t.Fatalf("shared nav entries = %d, want %d: %+v", len(shared), len(want), shared)
		}
		for i, w := range want {
			if shared[i] != w {
				t.Errorf("entry[%d] = %+v, want %+v", i, shared[i], w)
			}
		}
	})

	t.Run("every list descriptor leads with the shared pair", func(t *testing.T) {
		descriptors := map[string][]keymapEntry{
			"projectsKeymap":   projectsKeymap(),
			"themePanelKeymap": themePanelKeymap(),
		}
		for name, entries := range descriptors {
			if len(entries) < len(shared) {
				t.Fatalf("%s has %d entries, want at least %d", name, len(entries), len(shared))
			}
			for i, w := range shared {
				if entries[i] != w {
					t.Errorf("%s entry[%d] = %+v, want the shared %+v", name, i, entries[i], w)
				}
			}
		}
	})
}
