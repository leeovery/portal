//go:build integration

package cmd_test

import (
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/zmxtest"
)

// awaitForeground waits for the saver to record want as what has name's terminal.
func (w *bootWorld) awaitForeground(t *testing.T, name string, want foreground.State) {
	t.Helper()
	var got sessionindex.Entry
	if !harnesstest.PollUntil(t, dropSettle, 50*time.Millisecond, func() bool {
		got, _ = w.entry(name)
		return got.Foreground == want
	}) {
		t.Fatalf("%s's foreground = %+v, want %+v\n--- portal.log ---\n%s", name, got.Foreground, want, w.log())
	}
}

// A program that reports nothing is named, by its name alone, while it runs, and
// its session is a shell once it has ended.
func TestTheProgramASessionRunsIsNamedAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	name := w.open(t)
	client := zmxtest.Attach(t, w.dir.Backend, name)
	columns := func() []string {
		t.Helper()
		return strings.Split(strings.TrimSpace(w.portal(t, "list", "--long")), "    ")
	}

	w.awaitForeground(t, name, foreground.AtPrompt())
	client.Type(t, "/bin/sleep 1000\r")
	w.awaitForeground(t, name, foreground.State{Program: "sleep"})
	if got := columns(); len(got) != 8 || got[4] != "running" || got[7] != "sleep" {
		t.Errorf("portal list --long = %q, want it running sleep", got)
	}

	client.Type(t, "\x03")
	w.awaitForeground(t, name, foreground.AtPrompt())
	if got := columns(); len(got) != 8 || got[4] != "shell" || got[7] != "-" {
		t.Errorf("portal list --long = %q, want it a shell", got)
	}
}
