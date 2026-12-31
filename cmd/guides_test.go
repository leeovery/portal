package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/sourceguardtest"
	"github.com/spf13/cobra"
)

var guides = map[string]*string{"setup": &setupGuide, "agent": &agentGuide}

// indentedLine is a line of a guide to run, less any explanation after it.
var indentedLine = regexp.MustCompile(`(?m)^    (portal .*?)(?:   .*)?$`)

// inlineCommand is a command a guide names in a sentence or in another line.
var inlineCommand = regexp.MustCompile(`portal ([a-z]+(?: [a-z]+)?)`)

// words are line's arguments as the shell splits them.
func words(t *testing.T, line string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", `printf '%s\0' `+line).Output()
	if err != nil {
		t.Fatalf("split %q: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// assertAccepted checks Portal has the command line gives, taking its flags and
// arguments, without running it.
func assertAccepted(t *testing.T, line string) {
	t.Helper()
	resetRootCmd()
	t.Cleanup(resetRootCmd)
	c, args, err := rootCmd.Find(words(t, line)[1:])
	if err != nil || !c.Runnable() {
		t.Errorf("%q names no command Portal runs: %v", line, err)
		return
	}
	if err := c.ParseFlags(args); err != nil {
		t.Errorf("%q: %v", line, err)
		return
	}
	if err := c.ValidateArgs(c.Flags().Args()); err != nil {
		t.Errorf("%q: %v", line, err)
	}
}

func TestGuides_PrintAndTouchNothing(t *testing.T) {
	for name, guide := range guides {
		t.Run(name, func(t *testing.T) {
			withBootstrapDeps(t, BootstrapDeps{Orchestrator: panicRunner{}})
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
			t.Setenv("PATH", "/nonexistent")
			// A state the check refuses, and no zmx, which is how the setup
			// guide may find a machine.
			dir := isolateStateDir(t)
			writeSessionsJSON(t, dir, []byte("{"))

			stdout, stderr, err := runRootCmd(t, name)

			if err != nil || stdout.String() != *guide || stderr.Len() != 0 {
				t.Errorf("printed %d bytes and %q, %v; want the guide alone", stdout.Len(), stderr, err)
			}
			for _, made := range []string{home, dir} {
				if entries, err := os.ReadDir(made); err != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() != "sessions.json" }) {
					t.Errorf("%s holds %v, %v; want nothing made", made, entries, err)
				}
			}
		})
	}

	t.Run("neither takes an argument", func(t *testing.T) {
		if _, _, err := runRootCmd(t, "agent", "start"); err == nil {
			t.Error("portal agent start succeeded, want it refused")
		}
	})
}

func TestGuides_AreFitToFollow(t *testing.T) {
	for name, guide := range guides {
		t.Run(name, func(t *testing.T) {
			for _, private := range []string{".ledger", "CLAUDE.md", "/Users/", "scratch-portal"} {
				if strings.Contains(*guide, private) {
					t.Errorf("it names %s, which is no user's", private)
				}
			}
			if strings.ContainsAny(*guide, "\t\x1b\r") || !strings.HasSuffix(*guide, ".\n") && !strings.HasSuffix(*guide, "portal agent\n") {
				t.Error("it isn't plain text ending in a line")
			}
			for _, untried := range []string{"Codex", "Gemini"} {
				if strings.Contains(*guide, untried) {
					t.Errorf("it names %s, whose line nobody has tried", untried)
				}
			}
			lines := indentedLine.FindAllStringSubmatch(*guide, -1)
			if len(lines) == 0 {
				t.Fatal("it gives no portal line, so nothing here was checked")
			}
			for _, line := range lines {
				assertAccepted(t, line[1])
			}
			sentences := strings.ReplaceAll(*guide, "any other portal command", "")
			for _, named := range inlineCommand.FindAllStringSubmatch(sentences, -1) {
				name, _, _ := strings.Cut(named[1], " ")
				if !slices.ContainsFunc(rootCmd.Commands(), func(c *cobra.Command) bool { return c.Name() == name }) {
					t.Errorf("%q names no command Portal has", named[0])
				}
			}
		})
	}
}

// startHookOf is the settings the setup guide gives, and the command in them.
func startHookOf(t *testing.T) (settings, command string) {
	t.Helper()
	settings = regexp.MustCompile(`(?ms)^\{\n.*?^\}\n`).FindString(setupGuide)
	var read struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(settings), &read); err != nil {
		t.Fatalf("the settings aren't JSON: %v\n%s", err, settings)
	}
	start := read.Hooks["SessionStart"]
	if len(read.Hooks) != 1 || len(start) != 1 || len(start[0].Hooks) != 1 || start[0].Hooks[0].Type != "command" {
		t.Fatalf("settings = %+v, want one start hook", read)
	}
	return settings, start[0].Hooks[0].Command
}

func TestSetupGuide_TheStartHook(t *testing.T) {
	settings, line := startHookOf(t)

	t.Run("it stores the conversation it is handed", func(t *testing.T) {
		w := newHandoverWorld(t)
		argv := words(t, line)
		if argv[0] != "portal" {
			t.Fatalf("the hook runs %q, want portal itself", argv[0])
		}
		handLine(t, strings.NewReader(handoverInput), argv[1:]...)
		if got, want := w.stored(t).Command, "claude --resume 'first-1'"; got != want {
			t.Errorf("stored %q, want %q", got, want)
		}
	})

	t.Run("docs/resume.md gives the same one", func(t *testing.T) {
		if docs := repoFile(t, "docs/resume.md"); !strings.Contains(docs, "```json\n"+settings+"```\n") {
			t.Error("docs/resume.md gives other settings than portal setup does")
		}
	})
}

// Two hooks that both store the conversation overwrite each other's command.
func TestSetupGuide_ReplacesAScriptOfTheUsersOnceTheyAgree(t *testing.T) {
	flat := strings.Join(strings.Fields(setupGuide), " ")
	for _, rule := range []string{
		"Keep every setting and hook already there, but for one",
		"Read what each SessionStart hook in the settings runs, and open the script",
		"It does the same job if it runs portal hook set",
		"If it has --from-hook, it is Portal's line already. Leave it.",
		"show the user the hook and what its script does, and ask whether Portal's line may take its place",
		"If they say yes, take that hook out of the settings, add Portal's line, and leave the script's file where it is.",
		"If they say no, leave theirs and don't add Portal's.",
	} {
		if !strings.Contains(flat, rule) {
			t.Errorf("the guide doesn't say %q", rule)
		}
	}
}

// The shell lines are run by hand by every user, so the guide gives README's.
func TestSetupGuide_TheShellLines(t *testing.T) {
	readme := repoFile(t, "README.md")
	for _, line := range []string{`eval "$(portal init zsh)"`, `eval "$(portal init bash)"`, "portal init fish | source", "~/.bash_profile", "~/.bashrc", "brew install neurosnap/tap/zmx"} {
		if !strings.Contains(setupGuide, line) || !strings.Contains(readme, line) {
			t.Errorf("%q is in the guide %v, in README %v; want it in both", line, strings.Contains(setupGuide, line), strings.Contains(readme, line))
		}
	}
	if !strings.Contains(setupGuide, "zmx "+neededZmx+" or later") {
		t.Errorf("the guide doesn't ask for zmx %s", neededZmx)
	}
}

func TestSetupGuide_TheSkill(t *testing.T) {
	const skill = `
---
name: portal
description: Portal keeps this machine's terminal sessions. Use when the user asks to list, find, start, open, snooze, resume, label or group sessions, to start or fork a Claude session in the background, or about Portal itself.
---

Run ` + "`portal agent`" + ` and follow what it prints before running any other portal command.
`
	if !strings.Contains(setupGuide, skill) {
		t.Error("the guide doesn't give the skill whole")
	}
}

// What the agent guide says of the list is what the list prints.
func TestAgentGuide_TheListsColumns(t *testing.T) {
	w := newStartWorld(t)
	stdout, _, err := runRootCmd(t, "list", "--long")
	if err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(stdout.String(), "\n")
	columns := regexp.MustCompile(`(?m)^    ([1-9])  (.*?)(?:  .*)?$`).FindAllStringSubmatch(agentGuide, -1)
	if got := strings.Split(line, listColumnGap); len(got) != len(columns) || len(columns) == 0 {
		t.Errorf("the list has %d columns, %q, and the guide says %d", len(got), got, len(columns))
	}
	for _, state := range []string{"working", "asking (it can't go on without the user)", "waiting (it has ended its turn, or has nothing under way)", "running", "shell", listAsleep, listNotAnswering, startedNew, startedAgain, startedAlready} {
		if !strings.Contains(strings.Join(strings.Fields(agentGuide), " "), state) {
			t.Errorf("the guide says nothing of %q", state)
		}
	}
	w.rec.assertNone(t)
}

func TestAgentGuide_SendsAMistakeToSnooze(t *testing.T) {
	flat := strings.Join(strings.Fields(agentGuide), " ")
	for _, rule := range []string{
		"Run this before you start, snooze or name any session, every time",
		"use the exact name from its first column",
		"Never pass a loose word",
		"If its line said new or brought back, snooze it. If it said already running, there is nothing to undo",
		"attached is open in front of somebody: snooze it only when the user asks",
		"Never run portal kill unless the user asks",
		"A program that reports nothing says running",
		"Nor is shell proof of that",
		"Ask the user before you snooze a session that you didn't start and that says running or shell",
		"one argument alone is a line of shell",
		"-- env NAME=value program",
		"Never put a secret there",
		"with a command or with a sleeping session that has a resume command",
		"hasn't been trusted in, Claude Code asks the user first",
		"One that says asking can still have a part at work",
		"Ask the user before you add --force",
	} {
		if !strings.Contains(flat, rule) {
			t.Errorf("the guide doesn't say %q", rule)
		}
	}
}

func repoFile(t *testing.T, path string) string {
	t.Helper()
	return string(readFileBytes(t, filepath.Join(sourceguardtest.ProjectRoot(t), path)))
}
