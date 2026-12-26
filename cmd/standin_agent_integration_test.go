//go:build integration

package cmd_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/shellquote"
)

// standInVar has the test binary run as a stand-in agent rather than its
// tests, and names the directory it is driven through.
const standInVar = "PORTAL_TEST_STANDIN_AGENT"

// The files of a stand-in agent's directory: the start hook's line it runs, the
// next thing it is asked to do, and what it has done, a line each.
const (
	standInHook = "hook"
	standInDo   = "do"
	standInSaid = "said"
)

// It runs ahead of TestMain, whose poisoned environment the agent's hook would
// inherit.
func init() {
	if dir := os.Getenv(standInVar); dir != "" {
		if err := runStandInAgent(dir); err != nil {
			_ = say(dir, "failed: "+err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
}

// runStandInAgent is a program that holds a conversation as an agent does: it
// starts one, or goes on with the one named after --resume, runs its start hook
// then and after a clear, and does as it is asked until it is asked to exit.
func runStandInAgent(dir string) error {
	id := fmt.Sprintf("conv-%d", os.Getpid())
	if len(os.Args) == 3 && os.Args[1] == "--resume" {
		id = os.Args[2]
	}
	if err := runStartHook(dir, id, "startup"); err != nil {
		return err
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, standInDo))
		if errors.Is(err, os.ErrNotExist) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(dir, standInDo)); err != nil {
			return err
		}
		asked, with, _ := strings.Cut(string(data), " ")
		switch asked {
		case "exit":
			return say(dir, "exit "+id)
		case "clear":
			id += "-cleared"
			err = runStartHook(dir, id, "clear")
		case "move":
			if err = os.Chdir(with); err == nil {
				err = say(dir, "move "+with)
			}
		case "nest":
			err = nestStandInAgent(dir)
		case "report":
			if err = reportDoing(with); err == nil {
				err = say(dir, "report "+with)
			}
		case "flood":
			if err = flood(with); err == nil {
				err = say(dir, "flood")
			}
		case "support":
			var answered []byte
			if answered, err = askSupport(); err == nil {
				err = say(dir, fmt.Sprintf("support %q", answered))
			}
		case "crash":
			if err = say(dir, "crash"); err == nil {
				err = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		default:
			err = fmt.Errorf("asked to %q", data)
		}
		if err != nil {
			return err
		}
	}
}

// runStartHook runs the agent's start hook as one does, in a shell, handed its
// conversation as JSON, and says what the hook came to.
func runStartHook(dir, id, source string) error {
	line, err := os.ReadFile(filepath.Join(dir, standInHook))
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	input, err := json.Marshal(map[string]string{"session_id": id, "cwd": cwd, "source": source})
	if err != nil {
		return err
	}
	hook := exec.Command("/bin/sh", "-c", string(line))
	hook.Stdin = strings.NewReader(string(input))
	out, err := hook.CombinedOutput()
	if err != nil || len(out) != 0 {
		return fmt.Errorf("the start hook printed %q, %w", out, err)
	}
	return say(dir, fmt.Sprintf("%s %s %s", source, id, cwd))
}

// nestStandInAgent has another agent run from a shell of this one's, start a
// conversation and exit.
func nestStandInAgent(dir string) error {
	hook, err := os.ReadFile(filepath.Join(dir, standInHook))
	if err != nil {
		return err
	}
	nested, err := os.MkdirTemp(dir, "nested")
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{standInHook: hook, standInDo: []byte("exit")} {
		if err := os.WriteFile(filepath.Join(nested, name), data, 0o600); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	run := exec.Command("/bin/sh", "-c", standInLine(nested, exe)+"; :")
	if out, err := run.CombinedOutput(); err != nil {
		return fmt.Errorf("the nested agent printed %q, %w", out, err)
	}
	said, err := os.ReadFile(filepath.Join(nested, standInSaid))
	if err != nil {
		return err
	}
	return say(dir, "nest "+strings.Join(strings.Fields(string(said)), " "))
}

// reportDoing prints the report of what the agent is doing, body its words.
func reportDoing(body string) error {
	_, err := os.Stdout.WriteString("\x1b]7501;" + body + "\x1b\\")
	return err
}

// flood prints without pause for as long as took says, a report between each
// screenful, and last that the agent is done.
func flood(took string) error {
	lasts, err := time.ParseDuration(took)
	if err != nil {
		return err
	}
	screenful := strings.Repeat(strings.Repeat("flood ", 13)+"\r\n", 24)
	for i, end := 0, time.Now().Add(lasts); time.Now().Before(end); i++ {
		if err := reportDoing([]string{"state=working", "state=idle"}[i%2] + ":message=" + base64.StdEncoding.EncodeToString([]byte(screenful))); err != nil {
			return err
		}
		if _, err := os.Stdout.WriteString(screenful); err != nil {
			return err
		}
	}
	return reportDoing("state=done")
}

// The two questions askSupport asks. An answer to the second runs from \x1b[? to
// a c.
const (
	asksSupport  = "\x1b]7501;?\x1b\\"
	asksTerminal = "\x1b[c"
)

// askSupport asks whether what the agent reports is read, then the question
// every terminal answers, as an agent does as it starts, and returns all that
// answered.
func askSupport() ([]byte, error) {
	was, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		return nil, err
	}
	defer func() { _ = term.Restore(os.Stdin.Fd(), was) }()
	if _, err := os.Stdout.WriteString(asksSupport + asksTerminal); err != nil {
		return nil, err
	}
	var answered []byte
	for buf := make([]byte, 1); !bytes.Contains(answered, []byte("\x1b[?")) || !bytes.HasSuffix(answered, []byte("c")); {
		if _, err := os.Stdin.Read(buf); err != nil {
			return nil, err
		}
		answered = append(answered, buf...)
	}
	return answered, nil
}

func standInLine(dir, exe string) string {
	return standInVar + "=" + shellquote.Single(dir) + " " + shellquote.Single(exe)
}

func say(dir, line string) error {
	f, err := os.OpenFile(filepath.Join(dir, standInSaid), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	return errors.Join(err, f.Close())
}

// standIn is a stand-in agent a test drives, in a session of w's.
type standIn struct {
	w       *bootWorld
	dir     string
	session string
	// work is the directory its session was made in.
	work string
	// line is the command that starts it.
	line string
	// heard is how much of what it said the test has read.
	heard int
}

// agent makes a session with portal open -p -e, running a stand-in agent whose
// start hook is the one line Portal is set up with, and waits for its first
// conversation.
func (w *bootWorld) agent(t *testing.T) *standIn { return w.agentUnder(t, "") }

// agentUnder is agent with its command run by wrapper, a command that takes
// another to run.
func (w *bootWorld) agentUnder(t *testing.T, wrapper string) *standIn {
	t.Helper()
	a := w.standIn(t, wrapper)
	a.open(t, "-e", a.line)
	return a
}

// standIn readies a stand-in agent, its command run by wrapper when one is
// given, for a session of its own to start.
func (w *bootWorld) standIn(t *testing.T, wrapper string) *standIn {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := &standIn{w: w, dir: t.TempDir(), work: filepath.Join(realPath(t, t.TempDir()), "proj")}
	a.line = strings.TrimPrefix(wrapper+" /usr/bin/env ", " ") + standInLine(a.dir, exe)
	hook := shellquote.Join([]string{w.binary, "hook", "set", "--from-hook", "--on-resume", a.line + " --resume {session_id}"})
	if err := os.WriteFile(filepath.Join(a.dir, standInHook), []byte(hook), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(a.work, 0o700); err != nil {
		t.Fatal(err)
	}
	return a
}

// open makes the agent's session with portal open, args following its project.
func (a *standIn) open(t *testing.T, args ...string) {
	t.Helper()
	before := a.w.userSessions(t)
	if out, err := a.w.command(append([]string{"open", "-p", a.work}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("portal open: %v\n%s", err, out)
	}
	for _, name := range a.w.userSessions(t) {
		if !slices.Contains(before, name) {
			a.session = name
		}
	}
}

// ask has the agent do what, and returns what it said once it had.
func (a *standIn) ask(t *testing.T, what string) string {
	t.Helper()
	a.tell(t, what)
	return a.hear(t)
}

// tell has the agent do what, which hear waits for.
func (a *standIn) tell(t *testing.T, what string) {
	t.Helper()
	do := filepath.Join(a.dir, standInDo)
	if err := os.WriteFile(do+".new", []byte(what), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(do+".new", do); err != nil {
		t.Fatal(err)
	}
}

// hear waits for the next line the agent says.
func (a *standIn) hear(t *testing.T) string {
	t.Helper()
	var line string
	if !harnesstest.PollUntil(t, bootSettle, 20*time.Millisecond, func() bool {
		said, err := os.ReadFile(filepath.Join(a.dir, standInSaid))
		if err != nil {
			return false
		}
		lines := strings.SplitAfter(string(said), "\n")
		if a.heard >= len(lines)-1 {
			return false
		}
		line = strings.TrimSuffix(lines[a.heard], "\n")
		return true
	}) {
		t.Fatalf("the agent in %s said nothing more\n--- portal.log ---\n%s", a.session, a.w.log())
	}
	a.heard++
	if strings.HasPrefix(line, "failed: ") {
		t.Fatalf("the agent in %s %s\n--- portal.log ---\n%s", a.session, line, a.w.log())
	}
	return line
}

// conversation is the next line the agent says as it starts or clears: its
// conversation and the directory it runs in.
func (a *standIn) conversation(t *testing.T) (id, dir string) {
	t.Helper()
	words := strings.SplitN(a.hear(t), " ", 3)
	if len(words) != 3 {
		t.Fatalf("the agent in %s said %q, want its conversation", a.session, words)
	}
	return words[1], words[2]
}

// resumes is the resume command of the agent's conversation id.
func (a *standIn) resumes(id string) string { return a.line + " --resume " + shellquote.Single(id) }
