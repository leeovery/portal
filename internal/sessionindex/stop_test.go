package sessionindex_test

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

func restartedAt(at time.Time) sessionindex.Stop {
	return sessionindex.Stop{At: at, Restarted: true, To: at.Add(time.Minute)}
}

func TestStop_IsKeptUntilAnother(t *testing.T) {
	dir := t.TempDir()
	update := func(fn func(*sessionindex.Index)) {
		t.Helper()
		if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error { fn(idx); return nil }); err != nil {
			t.Fatalf("Update: %v", err)
		}
	}
	read := func() sessionindex.Stop {
		t.Helper()
		idx, err := sessionindex.Read(dir)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		return idx.Stop()
	}

	if got := read(); got != (sessionindex.Stop{}) {
		t.Errorf("with nothing saved the last stop is %+v, want none", got)
	}

	first := restartedAt(thisBoot)
	update(func(idx *sessionindex.Index) { idx.RecordStop(first) })
	if got := read(); got != first {
		t.Errorf("the last stop is %+v, want %+v as recorded", got, first)
	}

	for i, want := range []bool{true, false} {
		update(func(idx *sessionindex.Index) {
			if got := idx.TellStop(); got != want {
				t.Errorf("telling %d changed the index = %v, want %v", i+1, got, want)
			}
		})
	}
	first.Told = true
	if got := read(); got != first {
		t.Errorf("told of, the last stop is %+v, want %+v", got, first)
	}

	next := restartedAt(thisBoot.Add(24 * time.Hour))
	update(func(idx *sessionindex.Index) { idx.RecordStop(next) })
	if got := read(); got != next {
		t.Errorf("the last stop is %+v, want the later one, untold", got)
	}
}

func TestTellStop_WithNoneChangesNothing(t *testing.T) {
	if idx := sessionindex.IndexOf(nil); idx.TellStop() {
		t.Error("TellStop changed an index that records no stop")
	}
}
