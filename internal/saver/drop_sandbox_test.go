//go:build integration

package saver_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/saver"
)

func TestDropSandbox(t *testing.T) {
	t.Run("an entry is dropped after the wait a test names", func(t *testing.T) {
		t.Setenv(saver.DropAfterEnv, "10s")
		w := newWorld(t)
		stageGone(w)

		w.poll()
		w.after(9 * time.Second)
		if _, ok := w.entry("gone"); !ok {
			t.Fatal("gone was dropped missing 9 s, want it kept")
		}
		w.after(time.Second)

		if _, ok := w.entry("gone"); ok {
			t.Error("gone is kept missing the 10 s named, want it dropped")
		}
	})

	t.Run("a wait it can't parse panics, never judged by the saver's own", func(t *testing.T) {
		t.Setenv(saver.DropAfterEnv, "soon")
		defer func() {
			if recover() == nil {
				t.Error("New took a wait it can't parse, want a panic")
			}
		}()

		saver.New(saver.Config{StateDir: t.TempDir()})
	})
}
