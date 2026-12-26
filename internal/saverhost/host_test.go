package saverhost_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/state"
	"golang.org/x/sys/unix"
)

// tornDown is the Fake whose saver session goes as its kill fails, as zmx's
// does when it tears the session down under the kill's connection.
type tornDown struct{ *backendtest.Fake }

func (b *tornDown) Kill(ctx context.Context, name string) error {
	if err := b.Fake.Kill(ctx, name); err != nil {
		return err
	}
	return syscall.ECONNRESET
}

// changingSaver is a backend whose saver session changes just before a read of
// it, as that read's change says, the first read's under 1, and just before
// its kill, as killing says. Each read takes slow.
type changingSaver struct {
	backend.Backend
	changes map[int]func()
	killing func()
	slow    time.Duration
	reads   int
}

func (b *changingSaver) Kill(ctx context.Context, name string) error {
	if b.killing != nil {
		b.killing()
	}
	return b.Backend.Kill(ctx, name)
}

func (b *changingSaver) Session(ctx context.Context, name string) (backend.Session, error) {
	b.reads++
	if change := b.changes[b.reads]; change != nil {
		change()
	}
	time.Sleep(b.slow)
	return b.Backend.Session(ctx, name)
}

// The reads a stop makes of the saver session after its first: whether it
// still runs the process that found; once that has exited, whether there is a
// session left to kill; and the first of whether it has gone, its kill failed.
const (
	stillSaverRead = iota + 2
	beforeKillRead
	afterKillRead
)

// goingWithItsDaemon is the saver's daemon, which exits on its SIGTERM, zmx
// then tearing down the session fake holds, which turns every call away.
func goingWithItsDaemon(fake *backendtest.Fake) *proc {
	return daemon(func(p *proc, _ syscall.Signal) {
		p.exited = true
		fake.TurnAway(saver.SessionName)
	})
}

// stop stops h's saver, failing the test unless it reports one stopped.
func stop(t *testing.T, h *saverhost.Host) {
	t.Helper()
	if stopped, err := h.Stop(t.Context()); !stopped || err != nil {
		t.Fatalf("Stop = %v, %v; want true, nil", stopped, err)
	}
}

func TestStop(t *testing.T) {
	t.Run("no saver is nothing to stop, and nothing is read of a process or signalled", func(t *testing.T) {
		b := backendtest.New()
		p := newProcs(nil)

		stopped, err := newHost(t, b, p).Stop(t.Context())

		if stopped || err != nil {
			t.Errorf("Stop = %v, %v; want false, nil", stopped, err)
		}
		if len(p.events) != 0 || len(kills(b)) != 0 {
			t.Errorf("events = %q, kills = %q; want none", p.events, kills(b))
		}
	})

	t.Run("it proves the daemon, sends it SIGTERM, and kills the session once it has exited", func(t *testing.T) {
		sink := logtest.Install(t)
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stop(t, newHost(t, b, p))

		if want := []string{"identify 4242", "args 4242", "SIGTERM 4242"}; !slices.Equal(p.events, want) {
			t.Errorf("events = %q, want %q: the proof, then the signal", p.events, want)
		}
		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's", got)
		}
		started := sink.Records().Matching("saver", "stop started").Only(t, "the stop's start")
		if pid := started.IntAttr(t, "target_pid"); pid != daemonPID {
			t.Errorf("stop started target_pid = %d, want %d", pid, daemonPID)
		}
		sink.Records().Matching("saver", "daemon exited").Only(t, "the daemon's exit").RequireDuration(t, "took")
	})

	t.Run("it waits out TermWait, proves the daemon again and sends it SIGKILL", func(t *testing.T) {
		sink := logtest.Install(t)
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGKILL))})
		start := time.Now()

		stop(t, newHost(t, b, p))

		if took := time.Since(start); took < termWait {
			t.Errorf("Stop took %s, want SIGKILL only once TermWait (%s) passed", took, termWait)
		}
		want := []string{"identify 4242", "args 4242", "SIGTERM 4242", "identify 4242", "args 4242", "SIGKILL 4242"}
		if !slices.Equal(p.events, want) {
			t.Errorf("events = %q, want %q: a fresh proof right before the SIGKILL", p.events, want)
		}
		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's, once the daemon is gone", got)
		}
		escalated := sink.Records().Matching("saver", "stop escalated").Only(t, "the escalation")
		if reason := escalated.AttrString(t, "reason"); reason != "term-timeout" {
			t.Errorf("stop escalated reason = %q, want term-timeout", reason)
		}
	})

	for name, change := range map[string]func(p *proc){
		"can't be read":                      func(p *proc) { p.identifyErr = errors.New("ps: malformed output") },
		"is another program":                 func(p *proc) { p.verdict = state.IdentifyNotPortalDaemon },
		"runs another program's argv":        func(p *proc) { p.argv = []string{"/bin/sleep", "1000"} },
		"lacks the saver session's marks":    func(p *proc) { p.env = []string{"PATH=/usr/bin"} },
		"has its environment hidden from it": func(p *proc) { p.argsErr = proctable.ErrUnsupported },
	} {
		t.Run("a daemon that outlives TermWait and then "+name+" is sent no SIGKILL, and its session is left", func(t *testing.T) {
			b := withSaver(daemonPID)
			p := newProcs(map[int]*proc{daemonPID: daemon(func(p *proc, sig syscall.Signal) {
				if sig == syscall.SIGTERM {
					change(p)
				}
			})})

			_, err := newHost(t, b, p).Stop(t.Context())

			if err == nil || !strings.Contains(err.Error(), "sent SIGTERM") || !strings.Contains(err.Error(), "wasn't sent SIGKILL") {
				t.Errorf("Stop = %v, want a failure saying it was sent SIGTERM and not SIGKILL", err)
			}
			if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
				t.Errorf("signals = %q, want the SIGTERM alone", got)
			}
			if got := kills(b); len(got) != 0 {
				t.Errorf("kills = %q, want the session left while its daemon may run", got)
			}
		})
	}

	for name, gone := range map[string]func(p *proc){
		"has exited": func(p *proc) { p.exited = true },
		"is a zombie, which ps shows as no daemon": func(p *proc) { p.zombie = true },
	} {
		t.Run("a daemon that "+name+" by its re-proof is stopped, sent no SIGKILL", func(t *testing.T) {
			b := withSaver(daemonPID)
			p := newProcs(map[int]*proc{daemonPID: daemon(nil)})
			identified := 0
			cfg := config(b, p, t.TempDir())
			cfg.Identify = func(pid int) (state.IdentifyResult, error) {
				// Gone between the wait's last read and the re-proof's identity.
				if identified++; identified > 1 {
					gone(p.table[daemonPID])
				}
				return p.identify(pid)
			}

			stop(t, hostOf(t, cfg))

			if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
				t.Errorf("signals = %q, want the SIGTERM alone", got)
			}
			if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
				t.Errorf("kills = %q, want the saver session's", got)
			}
		})
	}

	for name, tc := range map[string]struct {
		change func(p *proc)
		want   error
	}{
		"is another program": {func(p *proc) { p.verdict = state.IdentifyNotPortalDaemon }, saverhost.ErrNotSaverDaemon},
		"was reused for another program since its identity's read": {func(p *proc) { p.argv = []string{"/bin/sleep", "1000"} }, saverhost.ErrNotSaverDaemon},
		"lacks the session's name":                                 {func(p *proc) { p.env = []string{marks[1]} }, saverhost.ErrNotSaverDaemon},
		"lacks the backend's directory":                            {func(p *proc) { p.env = []string{marks[0]} }, saverhost.ErrNotSaverDaemon},
		"runs in another zmx directory":                            {func(p *proc) { p.env = []string{marks[0], "ZMX_DIR=/tmp/zx-elsewhere"} }, saverhost.ErrNotSaverDaemon},
		"names the directory twice, differently":                   {func(p *proc) { p.env = append(slices.Clone(marks), "ZMX_DIR=/tmp/zx-elsewhere") }, saverhost.ErrNotSaverDaemon},
		"can't be identified":                                      {func(p *proc) { p.identifyErr = errors.New("ps: malformed output") }, saverhost.ErrUnreadable},
		"has an environment that can't be read":                    {func(p *proc) { p.argsErr = errors.New("sysctl: EPERM") }, saverhost.ErrUnreadable},
		"has its environment unread off darwin":                    {func(p *proc) { p.argsErr = proctable.ErrUnsupported }, saverhost.ErrUnreadable},
		"is a portal daemon with no marks at all":                  {func(p *proc) { p.env = nil }, saverhost.ErrNotSaverDaemon},
	} {
		t.Run("a saver session's process that "+name+" is sent nothing, and its session is left", func(t *testing.T) {
			sink := logtest.Install(t)
			b := withSaver(daemonPID)
			d := daemon(exitsOn(syscall.SIGTERM, syscall.SIGKILL))
			tc.change(d)
			p := newProcs(map[int]*proc{daemonPID: d})

			_, err := newHost(t, b, p).Stop(t.Context())

			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), "nothing was sent") {
				t.Errorf("Stop = %v, want %v, saying nothing was sent", err, tc.want)
			}
			if got := p.signals(); len(got) != 0 {
				t.Errorf("signals = %q, want none", got)
			}
			if got := kills(b); len(got) != 0 {
				t.Errorf("kills = %q, want the session left", got)
			}
			refused := sink.Records().Matching("saver", "stop refused").AtExactLevel(slog.LevelWarn).Only(t, "the refusal")
			if pid := refused.IntAttr(t, "target_pid"); pid != daemonPID {
				t.Errorf("stop refused target_pid = %d, want %d", pid, daemonPID)
			}
		})
	}

	for name, d := range map[string]*proc{
		"gone":                                  {exited: true},
		"a zombie, which ps shows as no daemon": {zombie: true},
	} {
		t.Run("a saver session's process "+name+" before its proof is sent nothing, and its session is killed", func(t *testing.T) {
			b := withSaver(daemonPID)
			p := newProcs(map[int]*proc{daemonPID: d})

			stop(t, newHost(t, b, p))

			if got := p.signals(); len(got) != 0 {
				t.Errorf("signals = %q, want none", got)
			}
			if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
				t.Errorf("kills = %q, want the saver session's", got)
			}
		})
	}

	t.Run("a daemon found gone while still exiting is waited for before its session is killed", func(t *testing.T) {
		b := withSaver(daemonPID)
		d := exiting(3)
		p := newProcs(map[int]*proc{daemonPID: d})

		stop(t, newHost(t, b, p))

		if d.lingers != 0 {
			t.Errorf("the daemon had %d reads of its exit left, want the stop to wait them out", d.lingers)
		}
		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's", got)
		}
	})

	t.Run("a daemon found gone that doesn't finish exiting fails the stop, and its session is left", func(t *testing.T) {
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: exiting(1 << 30)})

		if _, err := newHost(t, b, p).Stop(t.Context()); err == nil {
			t.Error("Stop = nil error, want a failure")
		}
		if got := kills(b); len(got) != 0 {
			t.Errorf("kills = %q, want the session left", got)
		}
	})

	t.Run("a daemon gone as its SIGTERM is sent is stopped", func(t *testing.T) {
		b := withSaver(daemonPID)
		d := daemon(nil)
		p := newProcs(map[int]*proc{daemonPID: d})
		cfg := config(b, p, t.TempDir())
		cfg.Signal = func(pid int, sig syscall.Signal) error {
			d.exited = true
			return p.signal(pid, sig)
		}

		stop(t, hostOf(t, cfg))

		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's", got)
		}
	})

	t.Run("a daemon that outlives its SIGKILL fails the stop, and its session is left", func(t *testing.T) {
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(nil)})

		if _, err := newHost(t, b, p).Stop(t.Context()); err == nil {
			t.Error("Stop = nil error, want a failure")
		}
		if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242", "SIGKILL 4242"}) {
			t.Errorf("signals = %q, want SIGTERM then SIGKILL", got)
		}
		if got := kills(b); len(got) != 0 {
			t.Errorf("kills = %q, want the session left", got)
		}
	})

	t.Run("a signal that fails fails the stop", func(t *testing.T) {
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(nil)})
		cfg := config(b, p, t.TempDir())
		cfg.Signal = func(int, syscall.Signal) error { return syscall.EPERM }

		if _, err := hostOf(t, cfg).Stop(t.Context()); !errors.Is(err, syscall.EPERM) {
			t.Errorf("Stop = %v, want EPERM", err)
		}
		if got := kills(b); len(got) != 0 {
			t.Errorf("kills = %q, want the session left", got)
		}
	})

	t.Run("a pid the saver session no longer runs is sent nothing, and its refusal logged", func(t *testing.T) {
		sink := logtest.Install(t)
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, changes: map[int]func(){stillSaverRead: func() {
			fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID + 1})
		}}}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM)), daemonPID + 1: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(t.Context()); !errors.Is(err, saverhost.ErrReplaced) {
			t.Errorf("Stop = %v, want ErrReplaced", err)
		}
		if len(p.events) != 0 || len(kills(fake)) != 0 {
			t.Errorf("events = %q, kills = %q; want none", p.events, kills(fake))
		}
		assertRefused(t, sink, daemonPID, saverhost.ErrReplaced.Error())
	})

	t.Run("this process is sent nothing, and its refusal logged", func(t *testing.T) {
		sink := logtest.Install(t)
		self := os.Getpid()
		b := withSaver(self)
		p := newProcs(map[int]*proc{self: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(t.Context()); err == nil {
			t.Error("Stop of this process = nil error, want a refusal")
		}
		if len(p.events) != 0 || len(kills(b)) != 0 {
			t.Errorf("events = %q, kills = %q; want none", p.events, kills(b))
		}
		assertRefused(t, sink, self, "is this process")
	})

	t.Run("a saver session gone since its pid was read leaves the pid to its proof", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, changes: map[int]func(){stillSaverRead: func() { fake.Remove(saver.SessionName) }}}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stop(t, newHost(t, b, p))

		if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
			t.Errorf("signals = %q, want the proved daemon's SIGTERM", got)
		}
		if got := kills(fake); len(got) != 0 {
			t.Errorf("kills = %q, want none: there is no session", got)
		}
	})

	t.Run("a saver session that doesn't answer is sent nothing", func(t *testing.T) {
		b := withSaver(daemonPID)
		b.StopAnswering(saver.SessionName)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(t.Context()); !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Stop = %v, want ErrTimeout", err)
		}
		if len(p.events) != 0 {
			t.Errorf("events = %q, want none", p.events)
		}
	})

	t.Run("a saver session naming no process is sent nothing", func(t *testing.T) {
		p := newProcs(nil)

		if _, err := newHost(t, withSaver(0), p).Stop(t.Context()); !errors.Is(err, saverhost.ErrNoProcess) {
			t.Errorf("Stop = %v, want ErrNoProcess", err)
		}
		if len(p.events) != 0 {
			t.Errorf("events = %q, want none", p.events)
		}
	})

	t.Run("a wait the context ends fails the stop, sending no SIGKILL", func(t *testing.T) {
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(nil)})
		ctx, cancel := context.WithCancel(t.Context())
		p.table[daemonPID].onSignal = func(*proc, syscall.Signal) { cancel() }

		if _, err := newHost(t, b, p).Stop(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Stop = %v, want the context's cause", err)
		}
		if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
			t.Errorf("signals = %q, want the SIGTERM alone", got)
		}
	})

	t.Run("a kill that fails as zmx tears the session down succeeds", func(t *testing.T) {
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stop(t, newHost(t, &tornDown{withSaver(daemonPID)}, p))
	})

	t.Run("a kill that fails with the session still answering, so alive, fails the stop at that answer", func(t *testing.T) {
		fake := withSaver(daemonPID)
		boom := errors.New("write: broken pipe")
		fake.Fail(backendtest.OpKill, boom)
		b := &changingSaver{Backend: fake}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(t.Context()); !errors.Is(err, boom) {
			t.Errorf("Stop = %v, want %v", err, boom)
		}
		if b.reads != afterKillRead {
			t.Errorf("Stop read the session %d times, want %d: one that answers isn't going, so isn't waited for", b.reads, afterKillRead)
		}
	})

	// zmx closes a session's socket, then unlinks it, a moment apart that a
	// loaded machine stretches: until it is unlinked, a process still holds
	// the socket nothing is listening on.
	t.Run("a session zmx is already tearing down is waited for, and sent no kill", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, changes: map[int]func(){
			beforeKillRead + 3: func() { fake.Remove(saver.SessionName) },
		}}
		p := newProcs(map[int]*proc{daemonPID: goingWithItsDaemon(fake)})

		stop(t, newHost(t, b, p))

		if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
			t.Errorf("signals = %q, want the SIGTERM alone", got)
		}
		if got := kills(fake); len(got) != 0 {
			t.Errorf("kills = %q, want none of a session no read named the daemon's", got)
		}
	})

	for name, going := range map[string]func(*backendtest.Fake){
		"turns the kill away":    func(f *backendtest.Fake) { f.TurnAway(saver.SessionName) },
		"never answers the kill": func(f *backendtest.Fake) { f.StopAnswering(saver.SessionName) },
		"resets the kill's connection": func(f *backendtest.Fake) {
			f.StopAnswering(saver.SessionName)
			f.Fail(backendtest.OpKill, syscall.ECONNRESET)
		},
	} {
		t.Run("a session zmx begins to tear down as its kill is sent, which "+name+", is waited for", func(t *testing.T) {
			fake := withSaver(daemonPID)
			b := &changingSaver{Backend: fake, killing: func() { going(fake) }, changes: map[int]func(){
				afterKillRead + 3: func() { fake.Remove(saver.SessionName) },
			}}
			p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

			stop(t, newHost(t, b, p))

			if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
				t.Errorf("signals = %q, want the SIGTERM alone", got)
			}
			if got := kills(fake); !slices.Equal(got, []string{saver.SessionName}) {
				t.Errorf("kills = %q, want the saver session's, once", got)
			}
		})
	}

	t.Run("a session that can't be read once its daemon has exited is killed when it answers as that daemon's", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, changes: map[int]func(){
			beforeKillRead + 2: func() { fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID}) },
		}}
		p := newProcs(map[int]*proc{daemonPID: goingWithItsDaemon(fake)})

		stop(t, newHost(t, b, p))

		if got := kills(fake); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's, once", got)
		}
	})

	// Another state directory's Portal on one zmx directory makes its saver
	// under the same name, and saver.lock is each state directory's own.
	for name, tc := range map[string]struct {
		onSignal func(*proc, syscall.Signal)
		// replaced is the read by which the daemon has exited and the other
		// saver has taken its session's place.
		replaced    int
		wantSignals []string
	}{
		"by itself as its stop begins": {nil, stillSaverRead, nil},
		"on its SIGTERM":               {exitsOn(syscall.SIGTERM), beforeKillRead, []string{"SIGTERM 4242"}},
	} {
		replace := func(d *proc, fake *backendtest.Fake) func() {
			return func() {
				d.exited = true
				fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID + 1})
				fake.StopAnswering(saver.SessionName)
			}
		}

		t.Run("a saver made once the daemon has exited "+name+", slow to answer, is left", func(t *testing.T) {
			d, fake := daemon(tc.onSignal), withSaver(daemonPID)
			b := &changingSaver{Backend: fake, changes: map[int]func(){
				tc.replaced:        replace(d, fake),
				beforeKillRead + 1: func() { fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID + 1}) },
			}}
			p := newProcs(map[int]*proc{daemonPID: d})

			stop(t, newHost(t, b, p))

			if got := kills(fake); len(got) != 0 {
				t.Errorf("kills = %q, want the new saver left", got)
			}
			if got := p.signals(); !slices.Equal(got, tc.wantSignals) {
				t.Errorf("signals = %q, want %q", got, tc.wantSignals)
			}
		})

		t.Run("a saver made once the daemon has exited "+name+", which never answers, is left, and fails the stop", func(t *testing.T) {
			d, fake := daemon(tc.onSignal), withSaver(daemonPID)
			b := &changingSaver{Backend: fake, changes: map[int]func(){tc.replaced: replace(d, fake)}}
			p := newProcs(map[int]*proc{daemonPID: d})
			cfg := config(b, p, t.TempDir())
			cfg.TeardownWait = 30 * time.Millisecond

			if _, err := hostOf(t, cfg).Stop(t.Context()); !errors.Is(err, backend.ErrTimeout) {
				t.Errorf("Stop = %v, want the read's ErrTimeout", err)
			}
			if got := kills(fake); len(got) != 0 {
				t.Errorf("kills = %q, want none of a session no read named the daemon's", got)
			}
		})
	}

	t.Run("a session still not gone TeardownWait after its kill failed fails the stop as the kill did", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, killing: func() { fake.TurnAway(saver.SessionName) }}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})
		cfg := config(b, p, t.TempDir())
		cfg.TeardownWait = 30 * time.Millisecond
		start := time.Now()

		if _, err := hostOf(t, cfg).Stop(t.Context()); !errors.Is(err, backend.ErrKillUnsent) {
			t.Errorf("Stop = %v, want the kill's ErrKillUnsent", err)
		}
		if took := time.Since(start); took < cfg.TeardownWait {
			t.Errorf("Stop gave up after %s, want TeardownWait (%s)", took, cfg.TeardownWait)
		}
	})

	t.Run("a saver made while the end of a session whose kill failed is waited for is left", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, killing: func() { fake.TurnAway(saver.SessionName) }, changes: map[int]func(){
			afterKillRead + 1: func() { fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID + 1}) },
		}}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stop(t, newHost(t, b, p))

		if held, ok := fake.Held(saver.SessionName); !ok || held.PID != daemonPID+1 {
			t.Errorf("the saver session = %+v, %v; want the new one left", held, ok)
		}
		if got := kills(fake); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the old session's alone", got)
		}
	})

	t.Run("a context that ends while the end of a session whose kill failed is waited for fails the stop", func(t *testing.T) {
		fake := withSaver(daemonPID)
		ctx, cancel := context.WithCancel(t.Context())
		b := &changingSaver{Backend: fake, killing: func() { fake.TurnAway(saver.SessionName) },
			changes: map[int]func(){afterKillRead: cancel}}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(ctx); !errors.Is(err, context.Canceled) || !errors.Is(err, backend.ErrKillUnsent) {
			t.Errorf("Stop = %v, want the kill's failure and the context's cause", err)
		}
	})

	t.Run("a daemon that exits by itself as its stop begins, zmx tearing its session down, is stopped", func(t *testing.T) {
		fake := withSaver(daemonPID)
		d := daemon(nil)
		b := &changingSaver{Backend: fake, changes: map[int]func(){
			stillSaverRead: func() {
				d.exited = true
				fake.TurnAway(saver.SessionName)
			},
			beforeKillRead + 1: func() { fake.Remove(saver.SessionName) },
		}}
		p := newProcs(map[int]*proc{daemonPID: d})

		stop(t, newHost(t, b, p))

		if got := p.signals(); len(got) != 0 {
			t.Errorf("signals = %q, want none", got)
		}
	})

	t.Run("a saver session that stops answering as its stop begins, its daemon still running, is sent nothing", func(t *testing.T) {
		fake := withSaver(daemonPID)
		b := &changingSaver{Backend: fake, changes: map[int]func(){
			stillSaverRead: func() { fake.StopAnswering(saver.SessionName) },
		}}
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		if _, err := newHost(t, b, p).Stop(t.Context()); !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Stop = %v, want ErrTimeout", err)
		}
		if len(p.events) != 0 || len(kills(fake)) != 0 {
			t.Errorf("events = %q, kills = %q; want none", p.events, kills(fake))
		}
	})

	t.Run("a saver made since its daemon exited is left", func(t *testing.T) {
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(func(p *proc, sig syscall.Signal) {
			p.exited = true
			b.Add(backend.Session{Name: saver.SessionName, PID: daemonPID + 1})
		})})

		stop(t, newHost(t, b, p))

		if got := kills(b); len(got) != 0 {
			t.Errorf("kills = %q, want the new saver left", got)
		}
	})
}

// Where a read takes longer than Poll, the wait's bound and its next read are
// both due as it ends, and a select on the two takes either.
func TestWaitsStartNoReadPastTheirBound(t *testing.T) {
	const (
		slow  = time.Second
		bound = 2500 * time.Millisecond
		// due is how many reads begin within bound, each as the last ends.
		due = 3
	)
	for name, tc := range map[string]struct {
		run func(t *testing.T, b *changingSaver, fake *backendtest.Fake) error
		// before is how many reads the run makes ahead of the wait.
		before  int
		wantErr error
	}{
		"a stop's for its session to go": {func(t *testing.T, b *changingSaver, fake *backendtest.Fake) error {
			fake.Add(backend.Session{Name: saver.SessionName, PID: daemonPID})
			cfg := config(b, newProcs(map[int]*proc{daemonPID: goingWithItsDaemon(fake)}), t.TempDir())
			cfg.TeardownWait = bound
			_, err := hostOf(t, cfg).Stop(t.Context())
			return err
		}, stillSaverRead, backend.ErrTimeout},
		"an ensure's for its daemon to come up": {func(t *testing.T, b *changingSaver, _ *backendtest.Fake) error {
			cfg := config(b, newProcs(nil), t.TempDir())
			cfg.ReadyWait = bound
			return ensurerOf(t, hostOf(t, cfg), release).EnsureSaver(t.Context(), nil)
		}, 1, saverhost.ErrNotReady},
	} {
		t.Run(name, func(t *testing.T) {
			// A select picks at random, so one run may pass by luck.
			for range 50 {
				synctest.Test(t, func(t *testing.T) {
					fake := backendtest.New()
					b := &changingSaver{Backend: fake, slow: slow}

					err := tc.run(t, b, fake)

					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("the run = %v, want %v", err, tc.wantErr)
					}
					if got := b.reads - tc.before; got != due {
						t.Fatalf("the wait made %d reads of %s each in %s, want %d", got, slow, bound, due)
					}
				})
			}
		})
	}
}

func TestStopHoldsSaverLock(t *testing.T) {
	t.Run("it waits for saver.lock before it reads the saver", func(t *testing.T) {
		dir := t.TempDir()
		release := holdLock(t, dir)
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})
		h := hostOf(t, config(b, p, dir))
		done := make(chan error, 1)

		go func() {
			_, err := h.Stop(context.Background())
			done <- err
		}()

		stillWaiting(t, done, "Stop")
		if calls := b.Calls(); len(calls) != 0 {
			t.Errorf("backend calls = %+v while saver.lock was held, want none", calls)
		}
		release()
		if err := <-done; err != nil {
			t.Errorf("Stop: %v", err)
		}
		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's", got)
		}
	})

	t.Run("a saver.lock held past LockWait is an error, and nothing is read or sent", func(t *testing.T) {
		dir := t.TempDir()
		holdLock(t, dir)
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})
		cfg := config(b, p, dir)
		cfg.LockWait = 30 * time.Millisecond
		h := hostOf(t, cfg)
		before := openFDs(t)
		start := time.Now()

		if stopped, err := h.Stop(t.Context()); stopped || !errors.Is(err, saverhost.ErrLockHeld) {
			t.Errorf("Stop = %v, %v; want false and ErrLockHeld", stopped, err)
		}
		if took := time.Since(start); took < cfg.LockWait {
			t.Errorf("Stop gave up after %s, want LockWait (%s)", took, cfg.LockWait)
		}
		if after := openFDs(t); after != before {
			t.Errorf("open descriptors = %d after the stop, want %d: saver.lock's left open", after, before)
		}
		if len(b.Calls()) != 0 || len(p.events) != 0 {
			t.Errorf("backend calls = %+v, events = %q; want none", b.Calls(), p.events)
		}
	})

	t.Run("two stops send the daemon one SIGTERM", func(t *testing.T) {
		dir := t.TempDir()
		b := withSaver(daemonPID)
		signalled, gate := make(chan struct{}), make(chan struct{})
		first := newProcs(map[int]*proc{daemonPID: daemon(func(p *proc, sig syscall.Signal) {
			close(signalled)
			<-gate
			p.exited = true
		})})
		second := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})
		firstHost, secondHost := hostOf(t, config(b, first, dir)), hostOf(t, config(b, second, dir))
		firstDone, secondDone := make(chan error, 1), make(chan error, 1)

		go func() {
			_, err := firstHost.Stop(context.Background())
			firstDone <- err
		}()
		<-signalled
		go func() {
			stopped, err := secondHost.Stop(context.Background())
			if stopped {
				err = errors.Join(err, errors.New("the second stop found a saver to stop"))
			}
			secondDone <- err
		}()
		stillWaiting(t, secondDone, "the second Stop")
		close(gate)

		if err := <-firstDone; err != nil {
			t.Errorf("the first Stop: %v", err)
		}
		if err := <-secondDone; err != nil {
			t.Errorf("the second Stop: %v", err)
		}
		if got := append(first.signals(), second.signals()...); !slices.Equal(got, []string{"SIGTERM 4242"}) {
			t.Errorf("signals = %q, want one SIGTERM", got)
		}
	})

	t.Run("with no state directory and no saver it stops nothing, and creates nothing", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "state")
		p := newProcs(nil)

		stopped, err := hostOf(t, config(backendtest.New(), p, dir)).Stop(t.Context())

		if stopped || err != nil {
			t.Errorf("Stop = %v, %v; want false, nil", stopped, err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat %s = %v, want it still absent", dir, err)
		}
	})

	t.Run("with no state directory but a saver, it creates the directory for its lock and stops the saver", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "state")
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stop(t, hostOf(t, config(b, p, dir)))

		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("stat %s = %v, %v; want a directory, mode 0700", dir, info, err)
		}
		if _, err := os.Stat(saverhost.LockPath(dir)); err != nil {
			t.Errorf("stat saver.lock: %v, want it made", err)
		}
		if got := p.signals(); !slices.Equal(got, []string{"SIGTERM 4242"}) {
			t.Errorf("signals = %q, want the daemon's SIGTERM", got)
		}
		if got := kills(b); !slices.Equal(got, []string{saver.SessionName}) {
			t.Errorf("kills = %q, want the saver session's", got)
		}
	})

	t.Run("a context that ends while saver.lock is held fails the stop, leaving no descriptor open", func(t *testing.T) {
		dir := t.TempDir()
		holdLock(t, dir)
		b := withSaver(daemonPID)
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})
		h := hostOf(t, config(b, p, dir))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		before := openFDs(t)

		if _, err := h.Stop(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Stop = %v, want the context's cause", err)
		}
		if after := openFDs(t); after != before {
			t.Errorf("open descriptors = %d after the stop, want %d: saver.lock's left open", after, before)
		}
		if len(b.Calls()) != 0 || len(p.events) != 0 {
			t.Errorf("backend calls = %+v, events = %q; want none", b.Calls(), p.events)
		}
	})
}

func TestStopOr(t *testing.T) {
	t.Run("a stop that fails hands its failure to orElse, still holding saver.lock, and is what orElse says", func(t *testing.T) {
		dir := t.TempDir()
		b := withSaver(daemonPID)
		b.StopAnswering(saver.SessionName)
		var handed error
		var locked bool

		stopped, err := hostOf(t, config(b, newProcs(nil), dir)).StopOr(t.Context(), func(_ context.Context, err error) (bool, error) {
			handed, locked = err, lockHeld(t, dir)
			return true, nil
		})

		if !stopped || err != nil {
			t.Errorf("StopOr = %v, %v; want orElse's true, nil", stopped, err)
		}
		if !errors.Is(handed, backend.ErrTimeout) {
			t.Errorf("orElse was handed %v, want the stop's ErrTimeout", handed)
		}
		if !locked {
			t.Error("orElse ran with saver.lock free, want it held throughout")
		}
	})

	t.Run("a stop that works asks nothing of orElse", func(t *testing.T) {
		p := newProcs(map[int]*proc{daemonPID: daemon(exitsOn(syscall.SIGTERM))})

		stopped, err := newHost(t, withSaver(daemonPID), p).StopOr(t.Context(), func(context.Context, error) (bool, error) {
			t.Error("orElse asked after a stop that worked")
			return false, nil
		})

		if !stopped || err != nil {
			t.Errorf("StopOr = %v, %v; want true, nil", stopped, err)
		}
	})

	t.Run("a saver.lock it can't take asks nothing of orElse", func(t *testing.T) {
		dir := t.TempDir()
		holdLock(t, dir)
		cfg := config(withSaver(daemonPID), newProcs(nil), dir)
		cfg.LockWait = 30 * time.Millisecond

		_, err := hostOf(t, cfg).StopOr(t.Context(), func(context.Context, error) (bool, error) {
			t.Error("orElse asked without saver.lock")
			return true, nil
		})

		if !errors.Is(err, saverhost.ErrLockHeld) {
			t.Errorf("StopOr = %v, want ErrLockHeld", err)
		}
	})
}

// lockHeld reports whether another descriptor holds saver.lock in dir.
func lockHeld(t *testing.T, dir string) bool {
	t.Helper()
	f, err := os.Open(saverhost.LockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	return errors.Is(unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB), unix.EWOULDBLOCK)
}

// assertRefused asserts the one WARN stop refused, for pid, its error saying
// why.
func assertRefused(t *testing.T, sink *logtest.Sink, pid int, why string) {
	t.Helper()
	refused := sink.Records().Matching("saver", "stop refused").AtExactLevel(slog.LevelWarn).Only(t, "the refusal")
	if got := refused.IntAttr(t, "target_pid"); got != int64(pid) {
		t.Errorf("stop refused target_pid = %d, want %d", got, pid)
	}
	if err := refused.ErrorAttr(t, "error"); !strings.Contains(err.Error(), why) {
		t.Errorf("stop refused error = %v, want it saying %q", err, why)
	}
}

// The kernel's own reads, as a Host makes them by default, of the test's own
// child: a zombie has finished exiting, and is gone.
func TestTheDefaultReadsCountAZombieExited(t *testing.T) {
	child := exec.Command("/usr/bin/true")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Wait() })
	h := hostOf(t, saverhost.Config{
		Backend:  backendtest.New(),
		StateDir: t.TempDir(),
		Marks:    marks,
		Signal: func(pid int, sig syscall.Signal) error {
			t.Errorf("signal %v to %d, want none", sig, pid)
			return nil
		},
		KillWait: 2 * time.Second,
		Poll:     5 * time.Millisecond,
	})

	if err := h.AwaitExit(t.Context(), child.Process.Pid); err != nil {
		t.Errorf("AwaitExit(an unreaped child) = %v, want it exited once a zombie", err)
	}
	if err := h.Prove(child.Process.Pid); !errors.Is(err, saverhost.ErrGone) {
		t.Errorf("Prove(a zombie) = %v, want ErrGone", err)
	}
	quick := hostOf(t, saverhost.Config{Backend: backendtest.New(), StateDir: t.TempDir(), Marks: marks,
		Signal: func(int, syscall.Signal) error { return nil }, KillWait: 30 * time.Millisecond})
	if err := quick.AwaitExit(t.Context(), os.Getpid()); err == nil {
		t.Error("AwaitExit(this process) = nil, want it still running")
	}
}

func TestProve(t *testing.T) {
	t.Run("it proves a portal state daemon carrying every mark", func(t *testing.T) {
		p := newProcs(map[int]*proc{daemonPID: daemon(nil)})
		if err := newHost(t, backendtest.New(), p).Prove(daemonPID); err != nil {
			t.Errorf("Prove = %v, want proved", err)
		}
	})

	t.Run("it reads the identity first, and the argv and environment only of a portal state daemon", func(t *testing.T) {
		other := daemon(nil)
		other.verdict = state.IdentifyNotPortalDaemon
		p := newProcs(map[int]*proc{daemonPID: other})

		_ = newHost(t, backendtest.New(), p).Prove(daemonPID)

		if want := []string{"identify 4242"}; !slices.Equal(p.events, want) {
			t.Errorf("events = %q, want %q", p.events, want)
		}
	})

	t.Run("a zombie is gone before it is identified", func(t *testing.T) {
		p := newProcs(map[int]*proc{daemonPID: {zombie: true}})

		if err := newHost(t, backendtest.New(), p).Prove(daemonPID); !errors.Is(err, saverhost.ErrGone) {
			t.Errorf("Prove = %v, want ErrGone", err)
		}
		if len(p.events) != 0 {
			t.Errorf("events = %q, want nothing read of it", p.events)
		}
	})

	t.Run("a process that becomes a zombie as ps reads it is gone, not another program", func(t *testing.T) {
		d := daemon(nil)
		p := newProcs(map[int]*proc{daemonPID: d})
		cfg := config(backendtest.New(), p, t.TempDir())
		cfg.Identify = func(pid int) (state.IdentifyResult, error) {
			d.zombie = true
			return p.identify(pid)
		}

		if err := hostOf(t, cfg).Prove(daemonPID); !errors.Is(err, saverhost.ErrGone) {
			t.Errorf("Prove = %v, want ErrGone", err)
		}
	})

	t.Run("the environment's argv must name a daemon too, since the pid may be reused between the reads", func(t *testing.T) {
		for _, argv := range [][]string{
			{"/bin/sleep", "1000"},
			{"/bin/sh", "-c", "/opt/homebrew/bin/portal state daemon"},
			{"/opt/homebrew/bin/portal", "state", "hydrate"},
			{"/opt/homebrew/bin/portal", "state daemon"},
			nil,
		} {
			d := daemon(nil)
			d.argv = argv
			p := newProcs(map[int]*proc{daemonPID: d})

			if err := newHost(t, backendtest.New(), p).Prove(daemonPID); !errors.Is(err, saverhost.ErrNotSaverDaemon) {
				t.Errorf("Prove of argv %q = %v, want ErrNotSaverDaemon", argv, err)
			}
		}
	})

	// Its arguments are somebody's own command, which may hold a secret, and the
	// error reaches the log.
	t.Run("a process whose argv names no daemon is named, and nothing of its arguments", func(t *testing.T) {
		const secret = "TOKEN=hunter2"
		self, err := proctable.Read(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		d := daemon(nil)
		d.argv = []string{"/opt/bin/deploy", "--now", secret}
		p := newProcs(map[int]*proc{self.PID: d})

		err = newHost(t, backendtest.New(), p).Prove(self.PID)

		if want := fmt.Sprintf("no portal state daemon but process %d, a %q", self.PID, self.Command); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Prove = %v, want it to say %s", err, want)
		}
		for _, word := range []string{secret, "deploy", "--now"} {
			if err != nil && strings.Contains(err.Error(), word) {
				t.Errorf("Prove = %v, which quotes %q of its command line", err, word)
			}
		}
	})

	t.Run("a process gone at either read is ErrGone", func(t *testing.T) {
		if err := newHost(t, backendtest.New(), newProcs(nil)).Prove(daemonPID); !errors.Is(err, saverhost.ErrGone) {
			t.Errorf("Prove of no process = %v, want ErrGone", err)
		}
		p := newProcs(map[int]*proc{daemonPID: daemon(nil)})
		cfg := config(backendtest.New(), p, t.TempDir())
		cfg.Args = func(pid int) (proctable.Args, error) {
			p.table[pid].exited = true
			return p.args(pid)
		}
		if err := hostOf(t, cfg).Prove(daemonPID); !errors.Is(err, saverhost.ErrGone) {
			t.Errorf("Prove of a process gone before its arguments' read = %v, want ErrGone", err)
		}
	})

	t.Run("a mark is matched whole, never as a prefix", func(t *testing.T) {
		d := daemon(nil)
		d.env = []string{marks[0], marks[1] + "0"}
		p := newProcs(map[int]*proc{daemonPID: d})

		if err := newHost(t, backendtest.New(), p).Prove(daemonPID); !errors.Is(err, saverhost.ErrNotSaverDaemon) {
			t.Errorf("Prove = %v, want ErrNotSaverDaemon for %s", err, d.env[1])
		}
	})
}

func TestSaverPID(t *testing.T) {
	for name, tc := range map[string]struct {
		b           *backendtest.Fake
		wantPID     int
		wantPresent bool
		wantErr     error
	}{
		"the saver session's process": {withSaver(daemonPID), daemonPID, true, nil},
		"no saver session":            {backendtest.New(), 0, false, nil},
		"a session naming no process": {withSaver(0), 0, false, saverhost.ErrNoProcess},
	} {
		t.Run(name, func(t *testing.T) {
			pid, present, err := newHost(t, tc.b, newProcs(nil)).SaverPID(t.Context())
			if pid != tc.wantPID || present != tc.wantPresent || !errors.Is(err, tc.wantErr) {
				t.Errorf("SaverPID = %d, %v, %v; want %d, %v, %v", pid, present, err, tc.wantPID, tc.wantPresent, tc.wantErr)
			}
		})
	}
}

func TestPresent(t *testing.T) {
	for name, tc := range map[string]struct {
		b    *backendtest.Fake
		want bool
	}{
		"a saver session, whatever it runs": {withSaver(0), true},
		"no saver session":                  {backendtest.New(), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := newHost(t, tc.b, newProcs(nil)).Present(t.Context()); got != tc.want || err != nil {
				t.Errorf("Present = %v, %v; want %v, nil", got, err, tc.want)
			}
		})
	}
}

func TestNewHost(t *testing.T) {
	signal := func(int, syscall.Signal) error { return nil }
	b, dir := backendtest.New(), "/tmp/state"
	for name, cfg := range map[string]saverhost.Config{
		"no backend":                    {StateDir: dir, Marks: marks, Signal: signal},
		"no state directory":            {Backend: b, Marks: marks, Signal: signal},
		"no signal":                     {Backend: b, StateDir: dir, Marks: marks},
		"no marks":                      {Backend: b, StateDir: dir, Signal: signal},
		"marks naming no saver session": {Backend: b, StateDir: dir, Marks: []string{marks[1]}, Signal: signal},
		"marks naming the saver session alone, which every zmx directory's carries": {Backend: b, StateDir: dir, Marks: []string{marks[0]}, Signal: signal},
		"an empty directory":        {Backend: b, StateDir: dir, Marks: []string{marks[0], "ZMX_DIR="}, Signal: signal},
		"a mark naming no variable": {Backend: b, StateDir: dir, Marks: []string{marks[0], "=x"}, Signal: signal},
		"a mark that is no entry":   {Backend: b, StateDir: dir, Marks: []string{marks[0], "ZMX_DIR"}, Signal: signal},
	} {
		t.Run("it refuses "+name, func(t *testing.T) {
			if h, err := saverhost.NewHost(cfg); err == nil {
				t.Errorf("NewHost = %v, want a refusal", h)
			}
		})
	}
}
