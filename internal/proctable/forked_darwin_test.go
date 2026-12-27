package proctable_test

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/proctest"
)

func TestReadTellsASubshellFromAShellRun(t *testing.T) {
	input, held, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = input.Close(), held.Close() })
	for name, tt := range map[string]struct {
		line string
		want bool
	}{"a subshell": {"(read x; :); :", true}, "a shell run": {"/bin/bash -c 'read x; :'; :", false}} {
		cmd := exec.Command("/bin/bash", "-c", tt.line)
		cmd.Stdin = input
		shell := proctest.Start(t, cmd, "").PID()
		if !harnesstest.PollUntil(t, 10*time.Second, 5*time.Millisecond, func() bool {
			own, err := proctable.Read(shell)
			if err != nil || own.Forked {
				return false
			}
			procs, err := proctable.List()
			if err != nil {
				return false
			}
			for _, p := range procs {
				if p.PPID == shell && p.Forked == tt.want && p.Command == "bash" {
					return true
				}
			}
			return false
		}) {
			t.Errorf("%s never read as forked = %v", name, tt.want)
		}
	}
}
