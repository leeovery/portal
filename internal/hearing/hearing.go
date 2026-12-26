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
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/state"
)

const (
	// lookEvery is how often the sessions there are to hear are looked for. What
	// a program reports before its session is heard is lost until it reports
	// again, so this is less than one takes to start and ask whether its reports
	// are read. A look reads one directory and stats each entry in it, which is
	// what tells a socket file from the one before it.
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
	Sockets() (map[string]backend.SocketFile, error)
	Session(ctx context.Context, name string) (backend.Session, error)
	Listen(ctx context.Context, name string) (backend.Listening, error)
	Foreground(sessions []backend.Session) (map[string][]backend.Process, error)
}

// Config is what a Run hears and keeps by.
type Config struct {
	Backend Backend
	// StateDir is where the states file is. Only one Run at a time may write it,
	// which the daemon's lock holds to.
	StateDir string
	// Entries is the name of each session Portal has saved, running or not: a
	// session's record goes with its entry.
	Entries   func() ([]string, error)
	Processes agents.Processes
	Logger    *slog.Logger
}

// Run hears every session until ctx ends, then writes what it last heard and
// returns.
func Run(ctx context.Context, cfg Config) {
	cfg.Logger = log.OrDiscard(cfg.Logger)
	k := &keeper{cfg: cfg, ears: map[string]*ear{}, heard: make(chan struct{}, 1), sessions: map[string]*session{}}
	k.recall()
	k.keep(ctx)
	k.trace()
	k.write(time.Now())
	k.listening.Wait()
}

// keeper is a Run.
type keeper struct {
	cfg Config
	// ears is each socket file's, by its session's name, and listening is them
	// all.
	ears      map[string]*ear
	listening sync.WaitGroup
	// heard holds one wake while there is a report the loop is yet to take up.
	heard chan struct{}
	// unwritten is set once a write of the states file has failed, until one is
	// made.
	unwritten bool
	wroteAt   time.Time
	prunedAt  time.Time
	// waiting is set while a write that is due waits for a report to be traced.
	waiting bool

	// mu guards the rest, and is held for no longer than it takes to read or
	// change it.
	mu sync.Mutex
	// sessions is what is known of each session, by name.
	sessions map[string]*session
	// changed is set while that differs from what records last gave by more than
	// when a state was last reported, or that a report is yet to be traced.
	changed bool
}

// recall takes up what the last daemon heard, whose file outlived it.
func (k *keeper) recall() {
	records, err := agents.Load(k.cfg.StateDir)
	if err != nil {
		k.cfg.Logger.Warn("what the agents were doing is lost", "error", err)
		// Until the file reads again nothing can tell whether an agent is at work,
		// and one may be long in reporting.
		k.changed = true
		return
	}
	for name, r := range records {
		k.sessions[name] = recalled(r)
	}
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
			// A report yet to be traced would show as nothing until the next write,
			// so it is given one more trace.
			_, tracing := k.isChanged()
			if k.waiting = tracing && !k.waiting; !k.waiting {
				k.write(now)
			}
		}
	}
}

// listen gives each of the user's sessions an ear at its socket file, and ends
// that of a file no longer there, or no longer its session's. Files that can't
// be read keep the ears they have.
func (k *keeper) listen(ctx context.Context) {
	files, err := k.cfg.Backend.Sockets()
	if err != nil {
		k.cfg.Logger.Debug("the sessions to hear can't be read", "error", err)
		return
	}
	for name, e := range k.ears {
		if files[name] != e.file {
			e.stop()
			delete(k.ears, name)
		}
	}
	for name, file := range files {
		if k.ears[name] != nil || backend.IsPortalOwned(name) {
			continue
		}
		ctx, stop := context.WithCancel(ctx)
		e := &ear{file: file, stop: stop}
		k.ears[name] = e
		k.listening.Go(func() {
			k.hear(ctx, name)
			e.ended.Store(true)
		})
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
	kept := func(name string) bool { return k.ears[name].listens() || slices.Contains(entries, name) }
	k.forget(func(name string) bool { return !kept(name) })
	if err := state.ForgetLooks(k.cfg.StateDir, kept); err != nil {
		k.cfg.Logger.Debug("a look at a session gone is kept", "error", err)
	}
}

// trace finds the program that made each report not yet traced to one: the one in
// the foreground of its session's terminal, or any of several there, that ran
// when the report was heard. A report with none there, as one whose program has
// gone since, is that of the last to report, while that may run, and otherwise
// nobody's: never that of one behind it, which said nothing suspended.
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
		who, err := k.whoReported(u, found[u.name])
		if err != nil {
			k.cfg.Logger.Debug("the programs reporting can't be told", "session", u.name, "error", err)
			continue
		}
		running := slices.DeleteFunc(u.voices, func(r agents.Record) bool { return !k.cfg.Processes.MayRun(r) })
		k.traced(u, who, running)
	}
}

// whoReported is who may have reported as u says, there being the programs in the
// foreground of its session's terminal.
func (k *keeper) whoReported(u untraced, there []backend.Process) (reporters, error) {
	who := reporters{programs: slices.DeleteFunc(there, func(p backend.Process) bool { return p.Started.After(u.heard) })}
	if len(who.programs) == 0 {
		if last := u.voices[0]; k.cfg.Processes.MayRun(last) {
			who = reporters{programs: last.Programs(), group: last.Crowd}
		}
		return who, nil
	}
	if len(who.programs) <= agents.MaxTogether && !slices.ContainsFunc(u.voices, func(r agents.Record) bool { return r.Crowd != 0 }) {
		return who, nil
	}
	shell, err := k.cfg.Processes.Read(u.pid)
	who.group = shell.ForegroundGroup
	return who, err
}

// write writes the states file, when what it holds has changed.
func (k *keeper) write(now time.Time) {
	if changed, _ := k.isChanged(); !changed && !k.unwritten {
		return
	}
	k.wroteAt = now
	err := agents.Write(k.cfg.StateDir, k.records())
	if err != nil && !k.unwritten {
		k.cfg.Logger.Warn("what the agents are doing can't be written", "error", err)
	}
	k.unwritten = err != nil
}
