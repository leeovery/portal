package zmx_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
)

func TestForeground(t *testing.T) {
	started := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	at := func(p zmx.Process) zmx.Process {
		p.Started = started
		return p
	}
	const pid, inner, agent = 100, 101, 102
	for _, tt := range []struct {
		name  string
		procs []zmx.Process
		want  []int
	}{
		{"a program under Portal's shells, its own children not followed", []zmx.Process{
			leading(pid, pid, "sh", ""), child(inner, pid, pid, "sh", ""), at(child(agent, inner, pid, "agent", "")), child(agent+1, agent, pid, "bun", ""),
		}, []int{agent}},
		{"a shell's foreground job", []zmx.Process{leading(pid, agent, "zsh", ""), at(child(agent, pid, agent, "agent", ""))}, []int{agent}},
		{"the session's own program, with no shell", []zmx.Process{at(leading(pid, pid, "agent", ""))}, []int{pid}},
		{"a program that waits on a shell of its own, whose job has the terminal", []zmx.Process{
			leading(pid, agent+1, "zsh", ""), at(child(agent, pid, agent, "vault", "")), child(inner, agent, inner, "zsh", ""), child(agent+1, inner, agent+1, "vim", ""),
		}, []int{agent}},
		{"no shell at its prompt", []zmx.Process{leading(pid, pid, "zsh", "")}, nil},
		{"no job suspended or in the background", []zmx.Process{leading(pid, pid, "zsh", ""), child(agent, pid, agent, "agent", "")}, nil},
		{"each of a pipeline", []zmx.Process{leading(pid, agent, "zsh", ""), at(child(agent+1, pid, agent, "tee", "")), at(child(agent, pid, agent, "agent", ""))}, []int{agent, agent + 1}},
		{"what is left of a pipeline whose first program has gone", []zmx.Process{
			leading(pid, agent, "zsh", ""), exiting(child(agent, pid, agent, "cat", "")), at(child(agent+1, pid, agent, "agent", "")),
		}, []int{agent + 1}},
		{"a program under a pipeline's own shell, beside the rest of it", []zmx.Process{
			leading(pid, inner, "zsh", ""), child(inner, pid, inner, "zsh", ""), at(child(agent, inner, inner, "agent", "")),
			child(agent+2, agent, inner, "bun", ""), at(child(agent+1, pid, inner, "tee", "")),
		}, []int{agent, agent + 1}},
		{"a script's agent and the helper it began beside it, the script itself being a shell", []zmx.Process{
			leading(pid, inner, "zsh", ""), child(inner, pid, inner, "sh", ""), at(child(agent, inner, inner, "node", "")), at(child(agent+1, inner, inner, "agent", "")),
		}, []int{agent, agent + 1}},
		{"none of one suspended whole", []zmx.Process{leading(pid, pid, "zsh", ""), child(agent, pid, agent, "agent", ""), child(agent+1, pid, agent, "tee", "")}, nil},
		{"no other shell in the foreground, as a prompt's own helper is", []zmx.Process{leading(pid, pid, "zsh", ""), child(inner, pid, pid, "zsh", ""), child(agent, pid, pid, "zsh", "")}, nil},
		{"no program exiting", []zmx.Process{exiting(leading(pid, pid, "agent", ""))}, nil},
		{"no process gone", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBackend(t, "/tmp/zx-foreground")
			zmx.FakeProcesses(b, tt.procs, nil)

			want := map[string][]backend.Process{}
			for _, pid := range tt.want {
				want["work"] = append(want["work"], backend.Process{PID: pid, Started: started})
			}
			if got, err := b.Foreground([]backend.Session{{Name: "work", PID: pid}, {Name: "silent"}}); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Foreground = %+v, %v; want %+v", got, err, want)
			}
		})
	}

	t.Run("it fails with the processes' listing", func(t *testing.T) {
		b, listing := newBackend(t, "/tmp/zx-foreground"), errors.New("sysctl failed")
		zmx.FakeProcesses(b, nil, listing)
		if got, err := b.Foreground([]backend.Session{{Name: "work", PID: pid}}); !errors.Is(err, listing) || got != nil {
			t.Errorf("Foreground = %v, %v; want the listing's failure", got, err)
		}
	})
}
