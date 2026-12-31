package zmx_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/runnertoken"
)

func TestAttached(t *testing.T) {
	dir, other := socketDir(t), socketDir(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	zmxRun := client(20, []string{"zmx", "run", "dev", "true"})
	zmxRun.Connected = []string{at("dev")}
	zmxCreate := client(26, []string{"zmx", "create", "dev"})
	zmxCreate.Connected = []string{at("dev")}
	daemon := attachedTo(21, "", "dev")
	daemon.Terminal = false
	portal := otherProgram(22, []string{"portal", "state", "daemon"})
	portal.Connected = []string{at("dev"), at("api")}
	named := otherProgram(25, []string{"zmx", "attach", "dev"})
	named.Connected = []string{at("dev")}
	exited := attachedTo(23, at("dev"), "dev")
	exited.ConnectedErr = fmt.Errorf("read the connections of process 23: %w", proctable.ErrGone)
	exitedSince := attachedTo(24, at("dev"), "dev")
	exitedSince.Err = fmt.Errorf("read arguments of process 24: %w", proctable.ErrGone)
	detached := attachedTo(12, at("api"), "api")
	detached.Terminal = false
	creating := attachedTo(16, at("made"), "made")
	creating.ReadsTerminal = false
	exitedMeanwhile := attachedTo(17, at("dev"), "dev")
	exitedMeanwhile.InputErr = fmt.Errorf("read the input of process 17: %w", proctable.ErrGone)

	unseen := attachedTo(18, at("dev"), "dev")
	unseen.Args.Env = []string{runnertoken.Var + "=" + runnertoken.Unseen}
	runners := attachedTo(19, at("moved-to"), "moved-to")
	runners.Args.Env = []string{runnertoken.Var + "=tok123"}

	b := newBackend(t, dir)
	zmx.FakeProcesses(b, []zmx.Process{
		attachedTo(10, at("dev"), "dev"), unseen, runners,
		attachedTo(11, filepath.Join(link, "dev"), "dev"),
		detached, creating, exitedMeanwhile,
		attachedTo(13, at("moved-to"), "left"),
		attachedTo(14, "", "dropped"),
		attachedTo(15, filepath.Join(other, "dev"), "dev"),
		zmxRun, zmxCreate, daemon, portal, named, exited, exitedSince,
	}, nil)

	// 10 and 11 are on dev, its directory spelt either way, and 13 where zmx
	// moved it. 12 has no terminal, as Create's own has none in the daemon, 16
	// reads none, as Create's never does, 14's session dropped it, and 15 is in
	// another directory. 18 is Portal's own that nobody sees, and 19 a runner's. No run, create, daemon, process of another program,
	// whatever it calls itself, or one that exited as it was read is a terminal.
	want := map[string]backend.Terminals{"dev": {Seen: 2, Unseen: 1}, "moved-to": {Seen: 2}}
	if got, err := b.Attached(); err != nil || !maps.Equal(got, want) {
		t.Errorf("Attached = %v, %v; want %v", got, err, want)
	}
}

func TestAttachedSaysWhatItCouldNotRead(t *testing.T) {
	const dir = "/tmp/zx-attached"
	refused := errors.New("operation not permitted")
	known := attachedTo(10, dir+"/dev", "dev")
	unreadArgs := attachedTo(11, dir+"/api", "api")
	unreadArgs.Err = refused
	unreadConnections := attachedTo(12, dir+"/web", "web")
	unreadConnections.ConnectedErr = refused
	unreadInput := attachedTo(13, dir+"/web", "web")
	unreadInput.InputErr = refused

	for name, unread := range map[string]zmx.Process{"its arguments": unreadArgs, "its connections": unreadConnections, "its input": unreadInput} {
		t.Run(name, func(t *testing.T) {
			b := newBackend(t, dir)
			zmx.FakeProcesses(b, []zmx.Process{unread, known}, nil)

			got, err := b.Attached()
			if !errors.Is(err, backend.ErrUnreadableClient) || !errors.Is(err, refused) || !maps.Equal(got, map[string]backend.Terminals{"dev": {Seen: 1}}) {
				t.Errorf("Attached = %v, %v; want dev's terminal, and ErrUnreadableClient for the other", got, err)
			}
		})
	}

	t.Run("the listing", func(t *testing.T) {
		b := newBackend(t, dir)
		zmx.FakeProcesses(b, nil, refused)
		if got, err := b.Attached(); !errors.Is(err, refused) || got != nil {
			t.Errorf("Attached = %v, %v; want the listing's failure", got, err)
		}
	})
}

// A client caught as it forks or execs fails a read it answers a moment later.
func TestAttachedReadsAgainATerminalWhoseReadsFailAWhile(t *testing.T) {
	const dir = "/tmp/zx-attached"
	b := newBackend(t, dir)
	zmx.FakeProcesses(b, []zmx.Process{settling(attachedTo(10, dir+"/dev", "dev"))}, nil)

	if got, err := b.Attached(); err != nil || got["dev"] != (backend.Terminals{Seen: 1}) {
		t.Errorf("Attached = %v, %v; want dev's terminal", got, err)
	}
}
