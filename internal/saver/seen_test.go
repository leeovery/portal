package saver_test

import (
	"errors"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/state"
)

// When the sessions stopped is, once the saver has ended with them, when it
// last saw them: each time it could, and as it was told to end.
func TestTheSaverRecordsWhenItLastSawTheSessions(t *testing.T) {
	w := newWorld(t)
	w.live("work", 1)
	seen := func() time.Time { return state.SaverLastSaw(w.dir, w.clock.now()).At }

	w.poll()
	if got := seen(); !got.Equal(w.clock.now()) {
		t.Errorf("after a poll, last seen %v, want %v", got, w.clock.now())
	}

	last := w.clock.now()
	w.clock.at = last.Add(5 * time.Second)
	w.fake.Fail(backendtest.OpList, errors.New("read zmx dir: permission denied"))
	if _, err := w.saver.Poll(t.Context()); err == nil {
		t.Fatal("Poll = nil, want the listing's failure")
	}
	if got := seen(); !got.Equal(last) {
		t.Errorf("after a poll that saw nothing, last seen %v, want %v still", got, last)
	}

	w.clock.at = last.Add(10 * time.Second)
	w.flush(t.Context())
	if got := seen(); !got.Equal(w.clock.now()) {
		t.Errorf("as it was told to end, last seen %v, want %v", got, w.clock.now())
	}
	if got := state.SaverLastSaw(w.dir, w.clock.now()).Boot; got != state.BootID() {
		t.Errorf("they were seen in boot %q, want this one, %q", got, state.BootID())
	}
}
