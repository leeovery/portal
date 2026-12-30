//go:build integration

package cmd

import (
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/tui"
)

// OpenFromKilled brings back the killed session name as the picker does when it is
// opened there: the row it lists, through its own restorer, over b's sessions and
// the state in stateDir, its helper run by the portal at exe.
func OpenFromKilled(t *testing.T, b backend.Backend, stateDir, exe, name string) {
	t.Helper()
	withBackendDeps(t, BackendDeps{Backend: b})
	withFuncSeam(t, &bootstrapExe, func() (string, error) { return exe, nil })
	t.Setenv("PORTAL_STATE_DIR", stateDir)
	rows, err := pickerLister{ctx: t.Context(), b: b}.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(rows, func(s tui.Session) bool { return s.Name == name && !s.Killed.IsZero() })
	if i < 0 {
		t.Fatalf("the picker lists %+v, want %s among the killed", rows, name)
	}
	if err := (pickerRestorer{ctx: t.Context()}).BringBack(rows[i]); err != nil {
		t.Fatalf("open %s from the killed: %v", name, err)
	}
}
