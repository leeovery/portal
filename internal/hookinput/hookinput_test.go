package hookinput_test

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/hookinput"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

// handed is what a start hook hands over, invented members beside the ones a
// command takes.
const handed = `{"session_id":"0a1b-2c3d","cwd":"/srv/it's here","source":"startup","turns":3,"nested":{"id":"x"},"none":null,"blank":""}`

func TestFill(t *testing.T) {
	for _, tt := range []struct{ name, command, want string }{
		{"a member's text is quoted for the shell", `agent --resume {session_id}`, `agent --resume '0a1b-2c3d'`},
		{"each {name} is filled in, wherever it stands", `cd {cwd} && agent --resume={session_id} {session_id}`, `cd '/srv/it'\''s here' && agent --resume='0a1b-2c3d' '0a1b-2c3d'`},
		{"a command with none is itself", `agent --continue`, `agent --continue`},
		{"the shell's own braces stay", `cd "${HOME}" && ls {a,b} {} && agent {session_id}`, `cd "${HOME}" && ls {a,b} {} && agent '0a1b-2c3d'`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := hookinput.Fill(tt.command, strings.NewReader(handed))
			if err != nil || got != tt.want {
				t.Errorf("Fill(%q) = %q, %v; want %q", tt.command, got, err, tt.want)
			}
		})
	}
}

// The shell itself says what each filled command reads as.
func TestFillReachesTheShellAsTheMembersText(t *testing.T) {
	const value = `it's "$(echo run)" \ $HOME` + "`echo run`"
	const input = `{"value":"it's \"$(echo run)\" \\ $HOME` + "`echo run`" + `"}`
	for name, tt := range map[string]struct{ command, want string }{
		"bare":                          {`printf %s {value}`, value},
		"inside double quotes":          {`printf %s "<{value}>"`, "<" + value + ">"},
		"inside single quotes":          {`printf %s '<{value}>'`, "<" + value + ">"},
		"after quotes that have closed": {`printf %s "a\"b"'c"d'{value}`, `a"bc"d` + value},
		"after an escaped quote":        {`printf %s \"{value}`, `"` + value},
		"in a $( ) in no quotes":        {`printf %s "$(date >/dev/null)" $(printf %s {value} | wc -c)`, fmt.Sprint(len(value))},
		"in quotes in a $( )":           {`printf %s $( (printf %s "{value}") | wc -c)`, fmt.Sprint(len(value))},
		"after a $( ) that has closed":  {`printf %s "$(printf '%s' ')')<{value}>"`, ")<" + value + ">"},
	} {
		t.Run(name, func(t *testing.T) {
			filled, err := hookinput.Fill(tt.command, strings.NewReader(input))
			if err != nil {
				t.Fatalf("Fill(%q) = %v", tt.command, err)
			}
			got, err := exec.Command("/bin/sh", "-c", filled).Output()
			if err != nil || string(got) != tt.want {
				t.Errorf("sh -c %q printed %q, %v; want %q", filled, got, err, tt.want)
			}
		})
	}
}

func TestFillRefusesAMemberItCannotUse(t *testing.T) {
	for _, tt := range []struct{ name, input, wantReason string }{
		{"missing", `{"other":"x"}`, "it is missing"},
		{"missing in another case", `{"ID":"x"}`, "it is missing"},
		{"empty", `{"id":""}`, "it is empty"},
		{"a number", `{"id":7}`, "it is not text"},
		{"null", `{"id":null}`, "it is not text"},
		{"an object", `{"id":{"id":"x"}}`, "it is not text"},
		{"holding a NUL", `{"id":"a\u0000b"}`, "it holds a control character"},
		{"holding a newline", `{"id":"a\nb"}`, "it holds a control character"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := hookinput.Fill("agent --resume {id}", strings.NewReader(tt.input))
			member, ok := errors.AsType[*hookinput.MemberError](err)
			if !ok || member.Name != "id" || member.Reason != tt.wantReason || got != "" {
				t.Errorf("Fill(%s) = %q, %v; want id refused as %q", tt.input, got, err, tt.wantReason)
			}
		})
	}
}

func TestFillRefusesANameTheShellWouldRunTheTextOf(t *testing.T) {
	for name, command := range map[string]string{
		"in a $( ) in double quotes":              `agent "$(cat {id})"`,
		"in quotes in a $( ) in double quotes":    `agent "$(cat "{id}")"`,
		"in single quotes there":                  `agent "$(cat '{id}')"`,
		"past a ( ) of the $( )'s own":            `agent "$( (date) ; cat {id})"`,
		"in backticks":                            "agent `cat {id}`",
		"in backticks in double quotes":           "agent \"`cat {id}`\"",
		"in quotes in backticks in double quotes": "agent \"`cat '{id}'`\"",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := hookinput.Fill(command, strings.NewReader(`{"id":"x"}`))
			member, ok := errors.AsType[*hookinput.MemberError](err)
			if !ok || member.Name != "id" || !strings.Contains(member.Reason, "the shell would run") || got != "" {
				t.Errorf("Fill(%q) = %q, %v; want it refused for where {id} stands", command, got, err)
			}
		})
	}
}

func TestFillRefusesAnInputThatIsNoObject(t *testing.T) {
	for name, input := range map[string]string{
		"nothing":            "",
		"not JSON":           "session_id=x",
		"cut short":          `{"id":"x"`,
		"an array":           `["x"]`,
		"null":               "null",
		"past what it reads": `{"id":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := hookinput.Fill("agent", strings.NewReader(input)); !errors.Is(err, hookinput.ErrNotObject) || got != "" {
				t.Errorf("Fill = %q, %v; want ErrNotObject", got, err)
			}
		})
	}
}

func TestFillRefusesAnEmptyCommand(t *testing.T) {
	if got, err := hookinput.Fill(" ", strings.NewReader(handed)); !errors.Is(err, hookinput.ErrNoCommand) || got != "" {
		t.Errorf("Fill = %q, %v; want ErrNoCommand", got, err)
	}
}

// A program may hold its hook's input open: the object alone is waited for.
func TestFillReadsNoFurtherThanTheObject(t *testing.T) {
	r, w := io.Pipe()
	defer func() { _ = w.Close() }()
	go func() { _, _ = io.WriteString(w, handed) }()

	got, err := hookinput.Fill("agent {session_id}", r)

	if err != nil || got != "agent '0a1b-2c3d'" {
		t.Errorf("Fill = %q, %v; want it filled with the input still open", got, err)
	}
}

func FuzzFill(f *testing.F) {
	f.Add("agent --resume {session_id}", handed)
	f.Add(`cd "{cwd}" && agent '{session_id}'`, handed)
	f.Add("{", `{"":""}`)
	f.Fuzz(func(t *testing.T, command, input string) {
		if got, err := hookinput.Fill(command, strings.NewReader(input)); err != nil && got != "" {
			t.Errorf("Fill(%q, %q) = %q with %v, want no command with an error", command, input, got, err)
		}
	})
}

const hookinputPkg = "github.com/leeovery/portal/internal/hookinput"

// It reads what a program outside Portal hands over, so it can reach nothing of
// Portal's but the one quoting rule.
func TestHookInputPackage_DependsOnTheStandardLibraryAndTheQuotingRule(t *testing.T) {
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, hookinputPkg, []string{"github.com/leeovery/portal/internal/shellquote"}, sourceguardtest.ForbiddingThirdParty(), lane)
	}
}
