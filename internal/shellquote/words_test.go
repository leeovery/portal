package shellquote_test

import (
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/shellquote"
)

// Each was read back by /bin/sh itself.
func TestWords(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		want       []string
	}{
		{"bare words", "agent  --resume\t3f9c-11 ", []string{"agent", "--resume", "3f9c-11"}},
		{"single quotes", `agent --resume '3f9c 11'`, []string{"agent", "--resume", "3f9c 11"}},
		{"a backslash in single quotes", `'a\b'`, []string{`a\b`}},
		{"double quotes", `agent "it's \"here\" \\ \$HOME \n"`, []string{"agent", `it's "here" \ $HOME \n`}},
		{"quotes within a word", `--id='3f'"9c"-11`, []string{"--id=3f9c-11"}},
		{"a quote in single quotes", `'it'\''s'`, []string{"it's"}},
		{"escapes outside quotes", `my\ tool \"x\" \#y`, []string{"my tool", `"x"`, "#y"}},
		{"a line carried on", "agent \\\n--re\\\nsume \"a\\\nb\"", []string{"agent", "--resume", "ab"}},
		{"empty words", `a '' "" b`, []string{"a", "", "", "b"}},
		{"operators end a word", "cd /work&&agent 3f9c-11;ls|wc>out", []string{"cd", "/work", "agent", "3f9c-11", "ls", "wc", "out"}},
		{"operators quoted", `echo 'a;b' "c&d"`, []string{"echo", "a;b", "c&d"}},
		{"a line each", "one\ntwo", []string{"one", "two"}},
		{"a comment", "agent a#b # 3f9c-11 'it\nls", []string{"agent", "a#b", "ls"}},
		{"letters past ASCII", `echo café "naïve"`, []string{"echo", "café", "naïve"}},
		{"nothing expanded", `agent $ID "$HOME/x" ~`, []string{"agent", "$ID", "$HOME/x", "~"}},
		{"nothing", " ", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := shellquote.Words(tc.line); !ok || !slices.Equal(got, tc.want) {
				t.Errorf("Words(%q) = %q, %v; want %q", tc.line, got, ok, tc.want)
			}
		})
	}
}

func TestWords_RefusesALineCutShort(t *testing.T) {
	for _, line := range []string{`agent 'a b`, `agent "a b`, `agent "a\"`, `it's`, `agent \`} {
		t.Run(line, func(t *testing.T) {
			if got, ok := shellquote.Words(line); ok || got != nil {
				t.Errorf("Words(%q) = %q, %v; want none", line, got, ok)
			}
		})
	}
}

// What the package quotes, it reads back.
func FuzzWords(f *testing.F) {
	f.Add("it's", `a "b" \ $c`)
	f.Add("", "#\n")
	f.Fuzz(func(t *testing.T, a, b string) {
		argv := []string{a, b}
		for _, line := range []string{shellquote.Join(argv), shellquote.Readable(argv)} {
			if got, ok := shellquote.Words(line); !ok || !slices.Equal(got, argv) {
				t.Errorf("Words(%q) = %q, %v; want %q", line, got, ok, argv)
			}
		}
	})
}
