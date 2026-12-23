//go:build !integration

package saver_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/saver"
)

func TestDropSandbox_ProductionBuildIgnoresIt(t *testing.T) {
	t.Setenv(saver.DropAfterEnv, "1s")
	w := newWorld(t)
	stageGone(w)

	w.poll()
	w.after(time.Second)

	if _, ok := w.entry("gone"); !ok {
		t.Error("gone was dropped after the wait a test named: a production build read it")
	}
}
