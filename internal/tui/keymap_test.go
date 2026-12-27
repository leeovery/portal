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
		want := []string{"↑↓", "^↑/↓", "⏎", "␣", "⇧↑/↓", "PgUp/PgDn", "s", "⇥", "→", "h", "g", "n", "/", "z", "r", "k", "e", "m", "t", "q", "esc", "?"}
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
		for _, keys := range [][]string{footerKeys, groupedFooterKeys, emptyListKeys, foundKeys} {
			if got := keysNamed(entries, keys); len(got) != len(keys) {
				t.Errorf("%q finds %+v", keys, got)
			}
		}
	})
}
