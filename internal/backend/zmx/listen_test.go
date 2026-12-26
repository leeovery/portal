package zmx_test

import (
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/programstatus"
)

// heardUntilEnd is what a listener of the session served by handle hears, and
// why it ended.
func heardUntilEnd(t *testing.T, handle func(*daemon, net.Conn)) ([]programstatus.State, error) {
	t.Helper()
	dir := socketDir(t)
	serve(t, dir, "work", handle)
	l, err := newBackend(t, dir).Listen(t.Context(), "work")
	if err != nil {
		t.Fatalf("Listen = %v", err)
	}
	defer func() { _ = l.Close() }()
	var states []programstatus.State
	err = l.Hear(func(r programstatus.Report) { states = append(states, r.State) })
	return states, err
}

func TestListen(t *testing.T) {
	const working, idle = "\x1b]7501;state=working\x1b\\", "\x1b]7501;state=idle\a"

	t.Run("it reads a report split between frames, and passes over every frame that isn't output", func(t *testing.T) {
		states, _ := heardUntilEnd(t, hangingUp(
			frame(255, 1, nil), frame(1, 1, []byte("$ "+working[:9])), frame(24, 1, []byte{0, 0, 0, 0}), frame(1, 1, []byte(working[9:]+idle)),
			frame(6, 1, []byte(working)),
		))

		if want := []programstatus.State{programstatus.Working, programstatus.Idle}; !slices.Equal(states, want) {
			t.Errorf("heard %v, want %v", states, want)
		}
	})

	t.Run("it reads a frame far larger than it holds at once", func(t *testing.T) {
		states, _ := heardUntilEnd(t, hangingUp(frame(1, 1, []byte(working+strings.Repeat("x", 3<<20)+idle)), frame(1, 1, []byte(idle))))

		if want := []programstatus.State{programstatus.Working, programstatus.Idle, programstatus.Idle}; !slices.Equal(states, want) {
			t.Errorf("heard %v, want %v", states, want)
		}
	})

	t.Run("a daemon speaking another protocol ends it, what follows unread", func(t *testing.T) {
		states, err := heardUntilEnd(t, hangingUp(frame(1, 2, []byte(working))))

		if err == nil || len(states) != 0 {
			t.Errorf("heard %v, ending with %v; want nothing and an error", states, err)
		}
	})

	t.Run("a session that hangs up has dropped it, and one that has gone is ErrNoSuchSession", func(t *testing.T) {
		if _, err := heardUntilEnd(t, hangingUp()); err == nil || errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Hear of a session that hung up = %v, want an error that isn't ErrNoSuchSession", err)
		}
		if _, err := heardUntilEnd(t, ending); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Hear of a session that ended = %v, want ErrNoSuchSession", err)
		}
	})
}

// A listener outlives every ceiling the Backend puts on a call: it ends as its
// session or its context does. All that while it sends one Tail and nothing
// else, never the Init that would make it a terminal.
func TestListenOutlivesTheCeilings(t *testing.T) {
	dir := socketDir(t)
	d := serve(t, dir, "work", silent)
	l, err := newBackend(t, dir).Listen(t.Context(), "work")
	if err != nil {
		t.Fatalf("Listen = %v", err)
	}
	ended := make(chan error, 1)
	go func() { ended <- l.Hear(func(programstatus.Report) {}) }()
	select {
	case err := <-ended:
		t.Errorf("Hear = %v after a ceiling's length, want it to go on", err)
	case <-time.After(2 * ceiling):
	}
	if reqs := d.received(); len(reqs) != 1 || reqs[0].tag != 23 || reqs[0].version != 1 || len(reqs[0].payload) != 0 {
		t.Errorf("the daemon received %+v, want one empty Tail", reqs)
	}
	_ = l.Close()
	if err := <-ended; err == nil {
		t.Error("Hear = nil once closed, want why it ended")
	}
}
