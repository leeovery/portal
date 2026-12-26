package state_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/state"
)

func TestSaverSaw(t *testing.T) {
	dir := t.TempDir()
	saw := state.Sighting{At: time.Date(2026, 11, 4, 8, 12, 0, 0, time.UTC), Boot: "one"}
	if got := state.SaverLastSaw(dir, saw.At); got != (state.Sighting{}) {
		t.Errorf("before any saver, SaverLastSaw = %+v, want none", got)
	}
	for _, boot := range []string{"one", "one", "two", ""} {
		saw = state.Sighting{At: saw.At.Add(5 * time.Second), Boot: boot}
		if err := state.SaverSaw(dir, saw); err != nil {
			t.Fatalf("SaverSaw: %v", err)
		}
		if got := state.SaverLastSaw(dir, saw.At.Add(time.Hour)); !got.At.Equal(saw.At) || got.Boot != boot {
			t.Errorf("SaverLastSaw = %+v, want %+v", got, saw)
		}
	}
	if err := state.SaverSaw(filepath.Join(dir, "saver-seen"), saw); err == nil {
		t.Error("SaverSaw where there can be no file = nil, want its failure")
	}
}

// A clock set back leaves the file written in what is now the future.
func TestSaverLastSaw_IsNeverLaterThanNow(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 4, 8, 12, 0, 0, time.UTC)
	if err := state.SaverSaw(dir, state.Sighting{At: now.Add(time.Hour), Boot: "one"}); err != nil {
		t.Fatal(err)
	}
	if got := state.SaverLastSaw(dir, now); !got.At.Equal(now) || got.Boot != "one" {
		t.Errorf("SaverLastSaw = %+v, want it now, %v", got, now)
	}
}

func TestSaverLastSaw_BelievesOnlyAFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "saver-seen"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := state.SaverLastSaw(dir, time.Now()); got != (state.Sighting{}) {
		t.Errorf("SaverLastSaw = %+v, want none: that is no record of a saver's", got)
	}
}
