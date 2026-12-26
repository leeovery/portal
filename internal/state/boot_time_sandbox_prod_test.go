//go:build !integration

package state

import (
	"testing"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

func TestBootTimeSandbox_ProductionBuildIgnoresIt(t *testing.T) {
	saved := sessionindex.Entry{Name: "work", CreatedAt: time.Now()}
	id := BootID()
	t.Setenv(BootTimeEnv, time.Now().Add(time.Hour).Format(time.RFC3339Nano))
	if ClaimRule(t.TempDir(), nil).MayPredateBoot(saved) {
		t.Error("an entry created now is judged from before the boot a test named: a production build read it")
	}
	if got := BootID(); got != id {
		t.Errorf("the boot's id is %q, want %q still: a production build read the variable", got, id)
	}
}
