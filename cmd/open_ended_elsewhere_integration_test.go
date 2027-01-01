//go:build integration

package cmd_test

import (
	"strings"
	"testing"
	"time"
)

const (
	snoozedTitle = "⏾ Snoozed"
	killedTitle  = "✕ Killed"
)

func TestPortalOpenOfASessionEndedElsewhereAgainstZmx(t *testing.T) {
	binary := buildPortalBinary(t)

	for _, tt := range []struct{ command, title, ago string }{
		{"snooze", snoozedTitle, "Snoozed just now."},
		{"kill", killedTitle, "Killed just now."},
	} {
		t.Run("the terminal attached to it lands on the screen of the "+tt.command+", and Enter brings it back there", func(t *testing.T) {
			w := newPortalWorld(t, binary)
			p, name := w.openProject(t)
			p.echoes(t, 3, 4)
			mark := p.mark()

			if code := w.portal(t, tt.command, name).exitCode(t); code != 0 {
				t.Fatalf("%s exited %d, want 0", tt.command, code)
			}

			p.awaitAfter(t, mark, tt.title)
			p.awaitAfter(t, mark, tt.ago)
			if !w.ends(t, name) {
				t.Fatal("the session runs on")
			}
			time.Sleep(takenDeaf)
			p.typeIn(t, "\r")
			p.awaitLeading(t, name)
			w.awaitClients(t, name, 1)
			p.echoes(t, 6, 7)
		})
	}

	t.Run("the terminal that snoozes it by the key to the shell lands on no screen", func(t *testing.T) {
		w := newPortalWorld(t, binary)
		p, name := w.openProject(t)
		mark := p.mark()

		p.typeIn(t, "\x1bZ")

		if code := p.exitCode(t); code != 0 {
			t.Errorf("portal exited %d, want 0", code)
		}
		if shown := p.shownSince(mark); strings.Contains(shown, snoozedTitle) || strings.Contains(shown, pickerMark) || strings.Contains(shown, "Couldn't") {
			t.Errorf("it shows, on its way to the shell:\n%s", shown)
		}
		if !w.ends(t, name) {
			t.Error("the session runs on")
		}
	})
}

// portal start puts a terminal of Portal's own on a session it brings back, for as long
// as its program may ask for one. Nobody is there.
func TestASnoozedSessionStartedElsewhereIsInTheBackgroundAgainstZmx(t *testing.T) {
	w, name, _, _ := workingWorld(t)
	w.hook(t, name, "exec sleep 600", "lazy") // It never asks, so that terminal stays.
	p := w.terminal(t, "open", name)
	p.awaitClients(t, name, 1)
	p.awaitAfter(t, 0, keptLine)
	mark := p.mark()
	w.portal(t, "snooze", name)
	p.awaitAfter(t, mark, snoozedTitle)

	run := w.start(t, "start", name)
	w.awaitHeld(t, name)
	p.awaitAfter(t, mark, "Running in the background")
	w.awaitHeld(t, name)
	if _, stderr, err := run.wait(t); err != nil {
		t.Errorf("portal start: %v\n%s", err, stderr)
	}

	if shown := p.shownSince(mark); strings.Contains(shown, takenTitle) {
		t.Errorf("the screen took Portal's own terminal for a person's:\n%s", shown)
	}
}
