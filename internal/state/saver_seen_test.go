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
	if at := state.SaverSawAt(dir); !at.IsZero() {
		t.Errorf("before any saver, SaverSawAt = %v, want zero", at)
	}
	at := time.Date(2026, 11, 4, 8, 12, 0, 0, time.UTC)
	for range 2 {
		if err := state.SaverSaw(dir, at); err != nil {
			t.Fatalf("SaverSaw: %v", err)
		}
		if got := state.SaverSawAt(dir); !got.Equal(at) {
			t.Errorf("SaverSawAt = %v, want %v", got, at)
		}
		at = at.Add(5 * time.Second)
	}
	if err := state.SaverSaw(filepath.Join(dir, "saver-seen"), at); err == nil {
		t.Error("SaverSaw where there can be no file = nil, want its failure")
	}
}

func TestSaverSawAt_BelievesOnlyAFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "saver-seen"), 0o700); err != nil {
		t.Fatal(err)
	}
	if at := state.SaverSawAt(dir); !at.IsZero() {
		t.Errorf("SaverSawAt = %v, want zero: that is no record of a saver's", at)
	}
}
