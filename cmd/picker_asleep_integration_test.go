//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
)

// The picker shows an asleep session as a row like any other: it previews
// what was saved, takes a label, comes back as it is opened, and goes for
// good when it is killed, and nothing but opening it makes anything run.
func TestPickerActsOnAnAsleepSessionAgainstZmx(t *testing.T) {
	w, name, mark := asleepWorld(t)
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "asleep")

	at := p.mark()
	p.typeIn(t, " ")
	p.awaitAfter(t, at, keptLine)
	at = p.mark()
	p.typeIn(t, " ")
	// The list never left the screen, so what closing it draws whole is the
	// footer, whose keys move up as its word for ␣ shortens.
	p.awaitAfter(t, at, "z snooze")

	p.typeIn(t, "r")
	p.typeIn(t, "night shift\r")
	if !harnesstest.PollUntil(t, attachSettle, 20*time.Millisecond, func() bool {
		e, held := w.entry(name)
		return held && strings.Contains(e.Label, "night shift")
	}) {
		t.Fatalf("%s's label never changed; the picker shows:\n%s", name, p.shownSince(at))
	}
	w.assertRunning(t)

	t.Run("one that can't be brought back leaves the list up, saying so", func(t *testing.T) {
		// zmx refuses to make a session whose socket path holds anything but a
		// socket.
		blocker := filepath.Join(w.dir.Backend.Dir(), name)
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := p.mark()

		p.typeIn(t, "\r")

		p.awaitAfter(t, at, "Couldn't bring back ")
		if shown := p.shownSince(at); !strings.Contains(shown, "It's still asleep.") {
			t.Errorf("the picker shows %q, want it to say the session is still asleep", shown)
		}
		if err := os.Remove(blocker); err != nil {
			t.Fatal(err)
		}
		if e, held := w.entry(name); !held || !e.Owed {
			t.Errorf("entry for %s = %+v, %v; want it kept, owed", name, e, held)
		}
	})

	t.Run("enter brings it back, its resume command running", func(t *testing.T) {
		if _, err := os.Stat(mark); err == nil {
			t.Fatal("the resume command ran before its session was opened")
		}

		at := p.mark()

		p.typeIn(t, "\r")

		w.awaitFile(t, mark, name+"'s resume command")
		w.awaitReplayed(t, name)
		p.awaitAfter(t, at, keptLine)
		w.awaitNoFlags(t)
	})
}

func TestPickerDiscardsAnAsleepSessionAgainstZmx(t *testing.T) {
	w, name, mark := asleepWorld(t)
	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "asleep")

	at := p.mark()
	p.typeIn(t, "k")
	p.awaitAfter(t, at, "Deletes the session. Can't be undone.")
	p.typeIn(t, "y")

	if !harnesstest.PollUntil(t, attachSettle, 20*time.Millisecond, func() bool {
		_, held := w.entry(name)
		return !held
	}) {
		t.Fatalf("%s's entry outlived its kill; the picker shows:\n%s", name, p.shownSince(at))
	}
	w.assertRunning(t)
	if got := w.portal(t, "list", "--short"); got != "" {
		t.Errorf("portal list = %q, want nothing left", got)
	}
	// The hook goes just after the entry.
	if !harnesstest.PollUntil(t, attachSettle, 20*time.Millisecond, func() bool { return !strings.Contains(hooksBody(t, w), name) }) {
		t.Errorf("hooks.json = %s, want %s's hook gone with it", hooksBody(t, w), name)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the resume command of a discarded session ran")
	}
}

// Two sessions opened at once, both asleep, each come back in a window of
// their own.
func TestBurstBringsBackAsleepSessionsAgainstZmx(t *testing.T) {
	w, ended := loggedOut(t, 2)
	marks := make([]string, len(ended))
	for i, name := range ended {
		marks[i] = filepath.Join(t.TempDir(), "hook-ran")
		w.hook(t, name, "touch "+marks[i], "lazy")
	}
	w.portal(t, "list")
	w.assertRunning(t)
	world := &portalWorld{binary: w.binary, env: append(w.env, "TERM=xterm-256color"), b: w.dir.Backend, stateDir: w.dir.StateDir}
	requests := world.withRecipeTerminal(t)

	here := world.portal(t, "open", ended[0], ended[1])
	window := world.start(t, "/bin/sh", "-c", awaitWindow(t, requests))

	for i, name := range ended {
		w.awaitFile(t, marks[i], name+"'s resume command")
	}
	w.assertRunning(t, ended...)
	for _, p := range []*portalTerm{here, window} {
		if shown := p.shownSince(0); strings.Contains(shown, "Couldn't") {
			t.Errorf("a window shows %q, want no failure", shown)
		}
	}
	w.awaitNoFlags(t)
}

// A glob takes in running and asleep sessions alike.
func TestGlobOpensRunningAndAsleepSessionsAgainstZmx(t *testing.T) {
	w, ended := loggedOut(t, 2)
	running, asleep := ended[0], ended[1]
	mark := filepath.Join(t.TempDir(), "hook-ran")
	w.hook(t, asleep, "touch "+mark, "lazy")
	w.portal(t, "list")
	w.assertRunning(t, running)
	world := &portalWorld{binary: w.binary, env: append(w.env, "TERM=xterm-256color"), b: w.dir.Backend, stateDir: w.dir.StateDir}
	requests := world.withRecipeTerminal(t)

	here := world.portal(t, "open", "myproj-*")
	window := world.start(t, "/bin/sh", "-c", awaitWindow(t, requests))

	w.awaitFile(t, mark, asleep+"'s resume command")
	w.assertRunning(t, running, asleep)
	for _, p := range []*portalTerm{here, window} {
		if shown := p.shownSince(0); strings.Contains(shown, "Couldn't") {
			t.Errorf("a window shows %q, want no failure", shown)
		}
	}
	w.awaitNoFlags(t)

	t.Run("the one match, asleep, is brought back in this window", func(t *testing.T) {
		w.endSaver(t)
		w.end(t, running)
		w.end(t, asleep)
		w.hook(t, running, "true", "lazy")
		if err := os.Remove(mark); err != nil {
			t.Fatal(err)
		}
		w.portal(t, "list")
		w.assertRunning(t)

		w.terminal(t, "open", "-s", asleep[:len(asleep)-1]+"?")

		w.awaitFile(t, mark, asleep+"'s resume command")
		w.assertRunning(t, asleep)
	})
}

// A search made as Portal starts answers behind the loading page, in a picker:
// a match that can't be brought back is said there, over the list it is in.
func TestColdSearchKeepsThePickerWhenItsMatchCannotComeBackAgainstZmx(t *testing.T) {
	w, name, mark := asleepWorld(t)
	w.oweBootstrap(t)
	blocker := filepath.Join(w.dir.Backend.Dir(), name)
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	p := w.terminal(t, "open", "/"+name)

	p.awaitAfter(t, 0, "It's still asleep.")
	if shown := p.shownSince(0); !strings.Contains(shown, "Couldn't bring back "+name) {
		t.Errorf("the picker shows %q, want it to name what couldn't be brought back", shown)
	}
	select {
	case <-p.exited:
		t.Fatalf("portal exited (%v), want the list left up", p.waitErr)
	case <-time.After(500 * time.Millisecond):
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	p.typeIn(t, "\r")
	w.awaitFile(t, mark, name+"'s resume command, once it can be brought back")
}
