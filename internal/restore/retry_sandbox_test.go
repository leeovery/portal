//go:build integration

package restore_test

import (
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/restore"
)

func TestRetrySandbox_RetriesKeepWithinTheBudgetATestNames(t *testing.T) {
	t.Setenv(restore.RetryBudgetEnv, "2s")
	w := newWorld(t)
	w.save(t, entry(t, "work"))
	start := w.clock
	var tried []time.Time
	w.stickCreates(&tried, 0)

	w.r.Restore(t.Context())

	if got, want := offsets(tried, start), []time.Duration{0, time.Second}; !slices.Equal(got, want) {
		t.Errorf("tries at %v, want %v: none past the 2s named", got, want)
	}
}
