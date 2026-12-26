package proctable_test

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/proctable"
)

// socketAt listens at name in a directory short enough for a socket's path,
// and hands on each connection it accepts.
func socketAt(t *testing.T, name string) (path string, accepted <-chan net.Conn) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path = filepath.Join(dir, name)
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	conns := make(chan net.Conn, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	return path, conns
}

func connectionsTo(t *testing.T, path string) int {
	t.Helper()
	paths, err := proctable.Connections(os.Getpid())
	if err != nil {
		t.Fatalf("Connections = %v", err)
	}
	n := 0
	for _, p := range paths {
		if p == path {
			n++
		}
	}
	return n
}

func TestConnections(t *testing.T) {
	t.Run("each connection a process made is there until its other end closes, its socket's file gone or not", func(t *testing.T) {
		path, accepted := socketAt(t, "a session·x")
		if n := connectionsTo(t, path); n != 0 {
			t.Errorf("%d connections before any was made, want none: listening is no connection", n)
		}
		var theirs []net.Conn
		for range 2 {
			ours, err := net.Dial("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ours.Close() }()
			theirs = append(theirs, <-accepted)
		}
		if n := connectionsTo(t, path); n != 2 {
			t.Errorf("%d connections with two made, want 2, the ends accepted here not counted", n)
		}

		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if n := connectionsTo(t, path); n != 2 {
			t.Errorf("%d connections with the socket's file gone, want 2", n)
		}

		_ = theirs[0].Close()
		if n := connectionsTo(t, path); n != 1 {
			t.Errorf("%d connections with one closed at its other end, want 1", n)
		}
		_ = theirs[1].Close()
	})

	t.Run("every one is read however many files are open", func(t *testing.T) {
		path, accepted := socketAt(t, "many")
		for range 200 {
			ours, err := net.Dial("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ours.Close() }()
			defer func(c net.Conn) { _ = c.Close() }(<-accepted)
		}
		if n := connectionsTo(t, path); n != 200 {
			t.Errorf("%d connections with 200 made, want 200", n)
		}
	})

	t.Run("a process reaped is gone", func(t *testing.T) {
		child := exec.Command("/usr/bin/true")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		if got, err := proctable.Connections(child.Process.Pid); !errors.Is(err, proctable.ErrGone) {
			t.Errorf("Connections(reaped) = %q, %v; want ErrGone", got, err)
		}
	})

	t.Run("another user's running process is unreadable, and not gone", func(t *testing.T) {
		if got, err := proctable.Connections(1); err == nil || errors.Is(err, proctable.ErrGone) {
			t.Errorf("Connections(launchd) = %q, %v; want an error other than ErrGone", got, err)
		}
	})
}
