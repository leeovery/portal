// Package hearing listens, in the daemon, to what the program in each session
// reports it is doing, and keeps what it hears in the states file every reader
// judges by (agents). It holds a connection to each session of the user's, an
// ear, for as long as the session is there.
//
// An ear only reads: zmx keeps for it, without limit, whatever it is yet to
// take, so nothing it does waits on the disk, the processes or another session.
// It leaves what it heard in memory, and one loop, whose work can wait, traces
// each report to the process that made it and writes the file. The daemon's own
// work shares none of this, and never waits on it.
//
// Nothing here keeps or logs a word of a report: anyone who can print in a
// session can send one.
package hearing

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/state"
)

const (
	// lookEvery is how often the sessions there are to hear are looked for. What
	// a program reports before its session is heard is lost until it reports
	// again, so this is less than one takes to start and ask whether its reports
	// are read. A look is one read of a directory.
	lookEvery = 250 * time.Millisecond
	// writeEvery is the least time between two writes of the states file.
	writeEvery = time.Second
	// restFor is the least time between two takings-up of what was heard, so a
	// session reporting without end costs a read of the processes no oftener.
	restFor = 200 * time.Millisecond
	// pruneEvery is how often a session whose entry has gone is forgotten.
	pruneEvery = 5 * time.Second
)

// Backend is what hearing asks of the session backend, as backend.Backend
// describes it.
type Backend interface {
	Names() ([]string, error)
	Session(ctx context.Context, name string) (backend.Session, error)
	Listen(ctx context.Context, name string) (backend.Listening, error)
	Foreground(sessions []backend.Session) (map[string]backend.Process, error)
}

// Config is what a Run hears and keeps by.
type Config struct {
	Backend Backend
	// StateDir is where the states file is. Only one Run at a time may write it,
	// which the daemon's lock holds to.
	StateDir string
	// Entries is the name of each session Portal has saved, running or not: a
	// session's record goes with its entry.
	Entries func() ([]string, error)
	// Process reads one process, as proctable's Read does.
	Process func(pid int) (proctable.Process, error)
	Logger  *slog.Logger
}

// Run hears every session until ctx ends, then writes what it last heard and
// returns.
func Run(ctx context.Context, cfg Config) {
	cfg.Logger = log.OrDiscard(cfg.Logger)
	k := &keeper{cfg: cfg, ears: map[string]context.CancelFunc{}, heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	k.recall()
	k.keep(ctx)
	k.trace()
	k.write(time.Now())
	k.listening.Wait()
}

// keeper is a Run.
type keeper struct {
	cfg Config
	// ears is what stops each session's, by name, and listening is them all.
	ears      map[string]context.CancelFunc
	listening sync.WaitGroup
	// heard holds one wake while there is a report the loop is yet to take up.
	heard chan struct{}
	// written is what the states file holds, as far as it is known, and
	// unwritten that the last write failed.
	written   []byte
	unwritten bool
	wroteAt   time.Time
	prunedAt  time.Time

	mu sync.Mutex
	// sessions is what is known of each session, by name, guarded by mu, which
	// is held for no longer than it takes to read or change it.
	sessions map[string]*session
}

// recall takes up what the last daemon heard, whose file outlived it.
func (k *keeper) recall() {
	records, err := agents.Load(k.cfg.StateDir)
	if err != nil {
		k.cfg.Logger.Warn("what the agents were doing is lost", "error", err)
		return
	}
	for name, r := range records {
		k.sessions[name] = recalled(r)
	}
	k.written, _ = agents.Encode(k.records())
}

// keep is the loop, until ctx ends.
func (k *keeper) keep(ctx context.Context) {
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	k.listen(ctx)
	heard, rested := k.heard, (<-chan time.Time)(nil)
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case now := <-look.C:
			k.listen(ctx)
			k.prune(now)
		case <-heard:
			heard, rested = nil, time.After(restFor)
		case <-rested:
			heard, rested = k.heard, nil
			continue
		}
		k.trace()
		if now := time.Now(); now.Sub(k.wroteAt) >= writeEvery {
			k.write(now)
		}
	}
}

// listen gives each of the user's sessions an ear, and ends that of a session
// no longer there. Sessions that can't be read keep the ears they have.
func (k *keeper) listen(ctx context.Context) {
	names, err := k.cfg.Backend.Names()
	if err != nil {
		k.cfg.Logger.Debug("the sessions to hear can't be read", "error", err)
		return
	}
	names = slices.DeleteFunc(names, backend.IsPortalOwned)
	for name, stop := range k.ears {
		if !slices.Contains(names, name) {
			stop()
			delete(k.ears, name)
		}
	}
	for _, name := range names {
		if k.ears[name] != nil {
			continue
		}
		ctx, stop := context.WithCancel(ctx)
		k.ears[name] = stop
		k.listening.Go(func() { k.hear(ctx, name) })
	}
}

// prune forgets, every pruneEvery, each session that neither runs nor has an
// entry. With the entries unread it forgets none.
func (k *keeper) prune(now time.Time) {
	if now.Sub(k.prunedAt) < pruneEvery {
		return
	}
	k.prunedAt = now
	entries, err := k.cfg.Entries()
	if err != nil {
		return
	}
	kept := func(name string) bool { return k.ears[name] != nil || slices.Contains(entries, name) }
	k.forget(func(name string) bool { return !kept(name) })
	if err := state.ForgetLooks(k.cfg.StateDir, kept); err != nil {
		k.cfg.Logger.Debug("a look at a session gone is kept", "error", err)
	}
}

// trace finds the process behind each report not yet traced to one: the program
// in the foreground of its session's terminal, if it was there when the report
// was heard. A report heard while no program was there, as one whose program has
// gone since, is the earlier program's while that runs, and otherwise nobody's.
func (k *keeper) trace() {
	untraced := k.untraced()
	if len(untraced) == 0 {
		return
	}
	asked := make([]backend.Session, 0, len(untraced))
	for _, u := range untraced {
		asked = append(asked, backend.Session{Name: u.name, PID: u.pid})
	}
	found, err := k.cfg.Backend.Foreground(asked)
	if err != nil {
		k.cfg.Logger.Debug("the programs reporting can't be told", "error", err)
		return
	}
	for _, u := range untraced {
		program, ok := found[u.name]
		if !ok || program.Started.After(u.heard) {
			program = backend.Process{}
			if agents.Runs(k.cfg.Process, u.program) {
				program = u.program
			}
		}
		k.traced(u, program)
	}
}

// write writes the states file, when what it holds has changed.
func (k *keeper) write(now time.Time) {
	data, err := agents.Encode(k.records())
	if err == nil {
		if bytes.Equal(data, k.written) {
			return
		}
		err = agents.Write(k.cfg.StateDir, data)
	}
	k.wroteAt = now
	if err != nil {
		if !k.unwritten {
			k.cfg.Logger.Warn("what the agents are doing can't be written", "error", err)
		}
		k.unwritten = true
		return
	}
	k.written, k.unwritten = data, false
}
