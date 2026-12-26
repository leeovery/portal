package zmx_test

import (
	"errors"
	"maps"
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
		want  int
	}{
		{"a program under Portal's shells, its own children not followed", []zmx.Process{
			leading(pid, pid, "sh", ""), child(inner, pid, pid, "sh", ""), at(child(agent, inner, pid, "agent", "")), child(agent+1, agent, pid, "bun", ""),
		}, agent},
		{"a shell's foreground job", []zmx.Process{leading(pid, agent, "zsh", ""), at(child(agent, pid, agent, "agent", ""))}, agent},
		{"the session's own program, with no shell", []zmx.Process{at(leading(pid, pid, "agent", ""))}, pid},
		{"no shell at its prompt", []zmx.Process{leading(pid, pid, "zsh", "")}, 0},
		{"no job suspended or in the background", []zmx.Process{leading(pid, pid, "zsh", ""), child(agent, pid, agent, "agent", "")}, 0},
		{"none of a pipeline", []zmx.Process{leading(pid, agent, "zsh", ""), child(agent, pid, agent, "agent", ""), child(agent+1, pid, agent, "tee", "")}, 0},
		{"no program exiting", []zmx.Process{exiting(leading(pid, pid, "agent", ""))}, 0},
		{"no process gone", nil, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBackend(t, "/tmp/zx-foreground")
			zmx.FakeProcesses(b, tt.procs, nil)

			want := map[string]backend.Process{}
			if tt.want != 0 {
				want["work"] = backend.Process{PID: tt.want, Started: started}
			}
			if got, err := b.Foreground([]backend.Session{{Name: "work", PID: pid}, {Name: "silent"}}); err != nil || !maps.Equal(got, want) {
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
