package shellquote_test

import (
	"testing"

	"github.com/leeovery/portal/internal/shellquote"
)

func TestSingle(t *testing.T) {
	t.Run("it wraps a plain string in single quotes", func(t *testing.T) {
		got := shellquote.Single("/usr/local/bin/portal")
		const want = `'/usr/local/bin/portal'`
		if got != want {
			t.Errorf("Single = %q, want %q", got, want)
		}
	})

	t.Run("it re-quotes an embedded single quote", func(t *testing.T) {
		got := shellquote.Single("it's")
		const want = `'it'\''s'`
		if got != want {
			t.Errorf("Single = %q, want %q", got, want)
		}
	})

	t.Run("it quotes an empty string", func(t *testing.T) {
		got := shellquote.Single("")
		const want = `''`
		if got != want {
			t.Errorf("Single = %q, want %q (an empty argument must survive as one word)", got, want)
		}
	})
}

func TestJoin(t *testing.T) {
	t.Run("it POSIX-single-quotes each element and space-joins them", func(t *testing.T) {
		argv := []string{"/usr/bin/env", "-u", "TMUX", "-u", "TMUX_PANE", "PATH=/b", "/abs/portal", "open", "--session", "proj-x", "--ack", "b1:t1"}

		got := shellquote.Join(argv)

		want := "'/usr/bin/env' '-u' 'TMUX' '-u' 'TMUX_PANE' 'PATH=/b' '/abs/portal' 'open' '--session' 'proj-x' '--ack' 'b1:t1'"
		if got != want {
			t.Errorf("Join = %q, want %q", got, want)
		}
	})

	t.Run("it keeps an element containing a space as one quoted word so a shell re-split reproduces the argv", func(t *testing.T) {
		// A session name can carry a space; a naive space-join would let a
		// downstream shell re-split it and shred the attach target.
		got := shellquote.Join([]string{"/abs/portal", "open", "My Project-abc123"})

		want := "'/abs/portal' 'open' 'My Project-abc123'"
		if got != want {
			t.Errorf("Join = %q, want %q (spaced element stays one quoted word)", got, want)
		}
	})

	t.Run("it escapes an embedded single quote with the close-escape-reopen sequence", func(t *testing.T) {
		got := shellquote.Join([]string{"it's"})

		want := `'it'\''s'`
		if got != want {
			t.Errorf("Join = %q, want %q", got, want)
		}
	})

	t.Run("it renders an empty argv as the empty string", func(t *testing.T) {
		got := shellquote.Join(nil)
		if got != "" {
			t.Errorf("Join = %q, want the empty string", got)
		}
	})

	t.Run("it keeps an empty element as an empty quoted word", func(t *testing.T) {
		got := shellquote.Join([]string{"portal", ""})

		const want = `'portal' ''`
		if got != want {
			t.Errorf("Join = %q, want %q (an empty argument must survive as one word)", got, want)
		}
	})
}

func TestReadable(t *testing.T) {
	t.Run("it leaves a word a shell reads back unchanged bare", func(t *testing.T) {
		got := shellquote.Readable([]string{"state", "hydrate", "--session", "proj-x_1", "--file", "/a/b.bin", "--ack", "b1:t1", "PATH=/b", "a@b%c+d,e"})

		const want = "state hydrate --session proj-x_1 --file /a/b.bin --ack b1:t1 PATH=/b a@b%c+d,e"
		if got != want {
			t.Errorf("Readable = %q, want %q", got, want)
		}
	})

	t.Run("it quotes a word a shell would split, expand or glob", func(t *testing.T) {
		got := shellquote.Readable([]string{"--session", "portal-xn85z5 zmw rework", "$HOME", "~/x", "*.go", "a;b", "it's", "café"})

		want := `--session 'portal-xn85z5 zmw rework' '$HOME' '~/x' '*.go' 'a;b' 'it'\''s' 'café'`
		if got != want {
			t.Errorf("Readable = %q, want %q", got, want)
		}
	})

	t.Run("it quotes a word starting with = and leaves one holding it bare", func(t *testing.T) {
		if got, want := shellquote.Readable([]string{"=ls", "--key=value"}), `'=ls' --key=value`; got != want {
			t.Errorf("Readable = %q, want %q (zsh expands a word starting with =, and only there)", got, want)
		}
	})

	t.Run("it keeps an empty element as an empty quoted word", func(t *testing.T) {
		if got, want := shellquote.Readable([]string{"portal", ""}), `portal ''`; got != want {
			t.Errorf("Readable = %q, want %q (an empty argument must survive as one word)", got, want)
		}
	})

	t.Run("it renders an empty argv as the empty string", func(t *testing.T) {
		if got := shellquote.Readable(nil); got != "" {
			t.Errorf("Readable = %q, want the empty string", got)
		}
	})
}

// Each form was read back by the shell itself: fish 4.10, and macOS's tcsh.
func TestSingleFor(t *testing.T) {
	for _, tc := range []struct{ shell, arg, want string }{
		{"/bin/zsh", `it's a \ !`, `'it'\''s a \ !'`},
		{"/bin/sh", "a\nb", "'a\nb'"},
		{"/opt/homebrew/bin/fish", `it's`, `'it\'s'`},
		{"/opt/homebrew/bin/fish", `two\\ends\`, `'two\\\\ends\\'`},
		{"/opt/homebrew/bin/fish", "! a\nb", "'! a\nb'"},
		{"/bin/tcsh", `it's!`, `'it'\''s\!'`},
		{"/bin/tcsh", `a\b\!`, `'a\b\\!'`},
		{"/bin/csh", "a\nb", "'a\\\nb'"},
	} {
		if got := shellquote.SingleFor(tc.shell, tc.arg); got != tc.want {
			t.Errorf("SingleFor(%s, %q) = %s, want %s", tc.shell, tc.arg, got, tc.want)
		}
	}
}

func TestLine(t *testing.T) {
	for _, tc := range []struct {
		shell string
		argv  []string
		want  string
	}{
		{"/bin/zsh", []string{"claude", "L", "a=b", "--label", ""}, `claude 'L' 'a=b' '--label' ''`},
		{"/bin/zsh", []string{"my tool", "go"}, `'my tool' 'go'`},
		{"/bin/zsh", []string{"=ls"}, `'=ls'`},
		{"/usr/local/bin/fish", []string{"claude", `C:\dir`, "%self"}, `claude 'C:\\dir' '%self'`},
		{"/bin/tcsh", []string{"claude", "go!"}, `claude 'go\!'`},
		{"/bin/sh", nil, ""},
	} {
		if got := shellquote.Line(tc.shell, tc.argv); got != tc.want {
			t.Errorf("Line(%s, %q) = %s, want %s", tc.shell, tc.argv, got, tc.want)
		}
	}
}

func TestKnows(t *testing.T) {
	for shell, want := range map[string]bool{
		"/bin/zsh": true, "/opt/homebrew/bin/bash": true, "/bin/sh": true, "/usr/local/bin/fish": true, "/bin/tcsh": true,
		"/opt/homebrew/bin/nu": false, "/usr/local/bin/pwsh": false, "/opt/homebrew/bin/elvish": false, "": false,
	} {
		if got := shellquote.Knows(shell); got != want {
			t.Errorf("Knows(%q) = %v, want %v", shell, got, want)
		}
	}
}
