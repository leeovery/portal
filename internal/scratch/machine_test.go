package scratch

import (
	"os"
	"slices"
	"testing"
)

func TestThisMachine_AsksTheSystemForHome(t *testing.T) {
	elsewhere := t.TempDir()
	t.Setenv("HOME", elsewhere)

	m, err := thisMachine()
	if err != nil {
		t.Fatal(err)
	}

	if m.Home == elsewhere || m.Home == "" {
		t.Errorf("Home = %q with $HOME %q, want the account's own", m.Home, elsewhere)
	}
	if want := []string{os.TempDir(), "/tmp"}; !slices.Equal(m.Temp, want) {
		t.Errorf("Temp = %q, want %q", m.Temp, want)
	}
}
