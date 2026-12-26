package proctable_test

import (
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
)

func TestReadTellsAProcessStopped(t *testing.T) {
	held := proctest.Start(t, exec.Command("/bin/sleep", "30"), "")
	for _, step := range []struct {
		sig  syscall.Signal
		want bool
	}{{syscall.SIGSTOP, true}, {syscall.SIGCONT, false}} {
		if err := held.Signal(held.PID(), step.sig); err != nil {
			t.Fatal(err)
		}
		if !harnesstest.PollUntil(t, 10*time.Second, 5*time.Millisecond, func() bool {
			p, err := proctable.Read(held.PID())
			return err == nil && p.Stopped == step.want && !p.Gone
		}) {
			t.Errorf("after %v it never read as stopped = %v", step.sig, step.want)
		}
	}
}
