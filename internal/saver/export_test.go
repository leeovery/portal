package saver

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

// FlushAsks is how many sessions a flush asks at once.
const FlushAsks = flushAsks

// OnEntriesForPrograms has run called each time s reads the index to tell which
// programs a snooze ended.
func OnEntriesForPrograms(s *Saver, run func()) {
	entries := s.leavers.entries
	s.leavers.entries = func() map[string]sessionindex.Entry {
		run()
		return entries()
	}
}

// SetConfirmBudget bounds a poll's confirmations together at d for the rest
// of t, so a test of one running past the budget need not wait out the real
// one.
func SetConfirmBudget(t testing.TB, d time.Duration) {
	t.Helper()
	old := confirmBudget
	confirmBudget = d
	t.Cleanup(func() { confirmBudget = old })
}
