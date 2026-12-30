package saver

import (
	"testing"
	"time"
)

// FlushAsks is how many sessions a flush asks at once.
const FlushAsks = flushAsks

// OnEndedForPrograms has run called each time s reads the index to tell which
// programs a snooze or a kill ended.
func OnEndedForPrograms(s *Saver, run func()) {
	ended := s.leavers.ended
	s.leavers.ended = func() func(string) bool {
		run()
		return ended()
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
