//go:build integration

package cmd_test

import (
	"strings"
	"testing"
	"time"
)

const (
	snoozedTitle = "z Snoozed"
	snoozedAgo   = "Snoozed just now."
)

func TestPortalOpenOfASessionSnoozedElsewhereAgainstZmx(t *testing.T) {
	binary := buildPortalBinary(t)

	t.Run("the terminal attached to it lands on the screen saying so, and Enter brings it back there", func(t *testing.T) {
		w := newPortalWorld(t, binary)
		p, name := w.openProject(t)
		p.echoes(t, 3, 4)
		mark := p.mark()

		if code := w.portal(t, "snooze", name).exitCode(t); code != 0 {
			t.Fatalf("snooze exited %d, want 0", code)
		}

		p.awaitAfter(t, mark, snoozedTitle)
		p.awaitAfter(t, mark, snoozedAgo)
		if !w.ends(t, name) {
			t.Fatal("the session runs on")
		}
		time.Sleep(takenDeaf)
		p.typeIn(t, "\r")
		p.awaitLeading(t, name)
		w.awaitClients(t, name, 1)
		p.echoes(t, 6, 7)
	})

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
