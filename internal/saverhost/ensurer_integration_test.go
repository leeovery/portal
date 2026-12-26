//go:build integration

package saverhost_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/portaltest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/zmxtest"
)

// realHost is dir's saver's Host, proving its daemon by the marks a zmx
// session's process carries. zmxtest proves each pid a process of the test's
// own zmx directory again as it signals it.
func realHost(t *testing.T, dir portaltest.SaverDir) *saverhost.Host {
	t.Helper()
	return realHostOver(t, dir, dir.Backend)
}

// realHostOver is realHost asking b, over dir's Backend, of the sessions.
func realHostOver(t *testing.T, dir portaltest.SaverDir, b backend.Backend) *saverhost.Host {
	t.Helper()
	marks, err := zmx.SessionMarks(saver.SessionName, dir.Backend.ReachEnv())
	if err != nil {
		t.Fatal(err)
	}
	h, err := saverhost.NewHost(saverhost.Config{
		Backend:  b,
		StateDir: dir.StateDir,
		Marks:    marks,
		Signal:   func(pid int, sig syscall.Signal) error { return zmxtest.Signal(dir.Backend, pid, sig) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// realEnsurer brings up binary in dir's saver session at version.
func realEnsurer(t *testing.T, dir portaltest.SaverDir, binary, version string) *saverhost.Ensurer {
	t.Helper()
	e, err := realHost(t, dir).Ensurer(saverhost.Daemon{Exe: binary, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// binaryVersion is the version binary records, as it reports it run in
// dir's isolation.
func binaryVersion(t *testing.T, dir portaltest.SaverDir, binary string) string {
	t.Helper()
	cmd := exec.Command(binary, "version")
	cmd.Env = dir.Env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s version: %v", binary, err)
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "portal version ")
	if !ok {
		t.Fatalf("%s version = %q, want portal version <version>", binary, out)
	}
	return version
}

// saverRunning is the saver session's process, holding the daemon's lock.
func saverRunning(t *testing.T, dir portaltest.SaverDir) int {
	t.Helper()
	s, err := dir.Backend.Session(t.Context(), saver.SessionName)
	if err != nil {
		t.Fatalf("read the saver session: %v", err)
	}
	if holder, err := state.ReadPIDFile(dir.StateDir); err != nil || holder != s.PID {
		t.Fatalf("daemon.pid = %d, %v; want the saver session's process %d holding the lock", holder, err, s.PID)
	}
	return s.PID
}

func ensure(t *testing.T, e *saverhost.Ensurer, dir portaltest.SaverDir) int {
	t.Helper()
	if err := e.EnsureSaver(t.Context(), nil); err != nil {
		t.Fatalf("EnsureSaver: %v\n--- portal.log ---\n%s", err, portaltest.ReadPortalLogSafe(dir.StateDir))
	}
	return saverRunning(t, dir)
}

func TestEnsureSaverAgainstZmx(t *testing.T) {
	binary := portalbintest.Build(t)

	t.Run("from cold it runs the daemon at the absolute exe, which the identity check, the sandboxed pgrep and the proof all find", func(t *testing.T) {
		dir := portaltest.NewSaverDir(t)
		version := binaryVersion(t, dir, binary)

		pid := ensure(t, realEnsurer(t, dir, binary, version), dir)

		if args, err := proctable.ReadArgs(pid); err != nil || !slices.Equal(args.Argv, []string{binary, "state", "daemon"}) {
			t.Errorf("the daemon's argv = %q, %v; want %s state daemon", args.Argv, err, binary)
		}
		if got, err := state.IdentifyDaemon(pid); err != nil || got != state.IdentifyIsPortalDaemon {
			t.Errorf("IdentifyDaemon(%d) = %v, %v; want the daemon identified", pid, got, err)
		}
		if pids, err := portaltest.PgrepPortalDaemons(); err != nil || !slices.Equal(pids, []int{pid}) {
			t.Errorf("PgrepPortalDaemons = %v, %v; want the daemon %d alone", pids, err, pid)
		}
		if err := realHost(t, dir).Prove(pid); err != nil {
			t.Errorf("Prove(%d) = %v, want the saver's daemon proved", pid, err)
		}
		if got, err := state.ReadVersionFile(dir.StateDir); err != nil || got != version {
			t.Errorf("daemon.version = %q, %v at EnsureSaver's return; want %s", got, err, version)
		}
	})

	t.Run("a saver at this very build is kept, a dev build's included", func(t *testing.T) {
		sink := logtest.Install(t)
		dir := portaltest.NewSaverDir(t)
		e := realEnsurer(t, dir, binary, binaryVersion(t, dir, binary))
		first := ensure(t, e, dir)

		if again := ensure(t, e, dir); again != first {
			t.Errorf("the saver runs %d, want %d kept", again, first)
		}
		sink.Records().Matching("saver", "daemon kept").Only(t, "the kept saver")
	})

	t.Run("a saver of another version is replaced, the old daemon stopped through its SIGTERM, its flush done before its session goes", func(t *testing.T) {
		sink := logtest.Install(t)
		dir := portaltest.NewSaverDir(t)
		e := realEnsurer(t, dir, binary, binaryVersion(t, dir, binary))
		first := ensure(t, e, dir)
		// The daemon records its version once, as it starts.
		if err := state.WriteVersionFile(dir.StateDir, "9.9.9", nil); err != nil {
			t.Fatal(err)
		}

		second := ensure(t, e, dir)

		if second == first {
			t.Fatalf("the saver still runs %d, want it replaced", first)
		}
		recycled := sink.Records().Matching("saver", "recycle").Only(t, "the recycle")
		if reason := recycled.AttrString(t, "reason"); reason != "version" {
			t.Errorf("recycle reason = %q, want version", reason)
		}
		if err := zmxtest.Signal(dir.Backend, first, 0); err == nil {
			t.Errorf("the old daemon %d still runs in the test's zmx directory", first)
		}
		logged := portaltest.ReadPortalLogSafe(dir.StateDir)
		if !shutDown(logged, first, "daemon: shutdown reason=signal flush_completed=true") {
			t.Errorf("portal.log:\n%s\nwant daemon %d's shutdown through its SIGTERM with its flush completed", logged, first)
		}
	})

	// zmx closes the session's socket, unlinks it, then waits half a second for
	// its program before it exits. In a directory that refuses the unlink, the
	// moment between the first two lasts until zmx exits.
	t.Run("Stop waits for a session whose socket zmx has closed and not yet unlinked", func(t *testing.T) {
		dir := portaltest.NewSaverDir(t)
		pid := ensure(t, realEnsurer(t, dir, binary, binaryVersion(t, dir, binary)), dir)
		keepUnlinksOut(t, dir.Backend.Dir())
		b := &refusalSeen{Backend: dir.Backend}

		if stopped, err := realHostOver(t, dir, b).Stop(t.Context()); !stopped || err != nil {
			t.Fatalf("Stop = %v, %v; want true, nil", stopped, err)
		}

		if err := zmxtest.Signal(dir.Backend, pid, 0); err == nil {
			t.Errorf("the daemon %d still runs in the test's zmx directory", pid)
		}
		if _, err := os.Stat(filepath.Join(dir.Backend.Dir(), saver.SessionName)); err != nil {
			t.Errorf("stat the session's socket: %v, want zmx refused its unlink", err)
		}
		if !b.refused && !t.Failed() {
			t.Skip("no read or kill was refused: zmx had exited before the stop asked, as on a machine that stalls for its half second, so this run shows nothing of the wait")
		}
	})

	t.Run("Stop stops the saver and ends its session, and finds none to stop after", func(t *testing.T) {
		dir := portaltest.NewSaverDir(t)
		h := realHost(t, dir)
		pid := ensure(t, realEnsurer(t, dir, binary, binaryVersion(t, dir, binary)), dir)

		if stopped, err := h.Stop(t.Context()); !stopped || err != nil {
			t.Fatalf("Stop = %v, %v; want true, nil", stopped, err)
		}

		if err := zmxtest.Signal(dir.Backend, pid, 0); err == nil {
			t.Errorf("the daemon %d still runs in the test's zmx directory", pid)
		}
		if present, err := h.Present(t.Context()); present || err != nil {
			t.Errorf("Present = %v, %v; want the saver session gone", present, err)
		}
		if stopped, err := h.Stop(t.Context()); stopped || err != nil {
			t.Errorf("Stop again = %v, %v; want false, nil", stopped, err)
		}
	})
}

// refusalSeen is a backend that notes whether zmx refused a read or a kill of a
// session, its socket closed and not yet unlinked.
type refusalSeen struct {
	backend.Backend
	refused bool
}

func (b *refusalSeen) Session(ctx context.Context, name string) (backend.Session, error) {
	s, err := b.Backend.Session(ctx, name)
	b.note(err)
	return s, err
}

func (b *refusalSeen) Kill(ctx context.Context, name string) error {
	err := b.Backend.Kill(ctx, name)
	b.note(err)
	return err
}

func (b *refusalSeen) note(err error) { b.refused = b.refused || errors.Is(err, zmx.ErrRefusing) }

// keepUnlinksOut makes dir refuse the unlink of what it holds until the test's
// end.
func keepUnlinksOut(t *testing.T, dir string) {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, info.Mode().Perm()); err != nil {
			t.Errorf("let %s be written again: %v", dir, err)
		}
	})
}

// shutDown reports whether logged holds want as pid's line.
func shutDown(logged string, pid int, want string) bool {
	return slices.ContainsFunc(strings.Split(logged, "\n"), func(line string) bool {
		return strings.Contains(line, want) && strings.Contains(line, fmt.Sprintf(" pid=%d ", pid))
	})
}
