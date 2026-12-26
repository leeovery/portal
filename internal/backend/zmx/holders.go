package zmx

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/leeovery/portal/internal/proctable"
)

// startingVerbs are the spellings of zmx's commands that fork a session's
// daemon when its socket is missing or refuses: attach, run, write and create.
// create and new, its other spelling, share attach's parser on zmx's main, and
// are in no release yet.
var startingVerbs = map[string]bool{
	"attach": true, "a": true,
	"run": true, "r": true,
	"write": true, "wr": true,
	"create": true, "new": true,
}

// createVerbs are the spellings of zmx's create command.
var createVerbs = map[string]bool{"create": true, "new": true}

// holders is why each of entries, directory entries whose sockets have refused,
// may be held, one it gives nothing for proved held by no process. It scans the
// process table once for them all, and proves only what was so as the scan
// began, so every refusal must come before it. One that proves nothing of an
// entry gives unread, why, for it, and returns it beside them.
//
// A process may hold the session whose socket is an entry when it was exec'd as
// one of startingVerbs on the entry's name, after its environment's
// ZMX_SESSION_PREFIX, in the Backend's directory as its environment resolves
// it, whatever the kernel names its executable: a zmx renamed or wrapped is
// zmx still, and a process miscounted errs towards a holder, the safe side. A
// session's daemon keeps the argv and environment of the command it forked
// from, so it is one; a client of the session may be counted too, and a
// client whose daemon has died exits on the closed socket. A table that can't
// be read proves nothing, nor does a process it can't read once args gives up
// on it whose kernel name contains zmx. Any other process it can't read is
// skipped: under load a scan often catches one mid-exec, and some stay
// unreadable for seconds, so only a renamed zmx, unreadable that long while
// its daemon's backlog is full, is miscounted. A scan ctx ends before it is
// done proves nothing either: a probe's ceiling bounds a whole listing, and a
// table of many unreadable processes, each read again for a while, would
// outlast it.
func (b *Backend) holders(ctx context.Context, entries []string) (held map[string]error, unread error) {
	held = map[string]error{}
	left := slices.Clone(entries)
	for s, err := range b.starters(ctx) {
		if err != nil {
			for _, entry := range left {
				held[entry] = err
			}
			return held, err
		}
		left = slices.DeleteFunc(left, func(entry string) bool {
			if b.mayHold(s.args, s.session, entry) {
				held[entry] = s.holding(entry)
			}
			return held[entry] != nil
		})
		if len(left) == 0 {
			break
		}
	}
	return held, nil
}

// refusals shares each scan of the process table between the refusals waiting
// for one: many sockets refuse at once where a crash took many daemons.
type refusals struct {
	mu sync.Mutex
	// next is the scan yet to begin, nil with nothing for it to judge.
	next *refusalScan
	// scanning holds a value while a scan runs.
	scanning chan struct{}
}

// refusalScan is one scan, held complete once done is closed.
type refusalScan struct {
	entries []string
	held    map[string]error
	done    chan struct{}
}

// holding is why entry, whose socket has just refused, may be held, nil for one
// proved held by no process. A refusal that comes while a scan runs, which may
// prove nothing of it, waits for the next.
func (b *Backend) holding(ctx context.Context, entry string) error {
	b.refusals.mu.Lock()
	scan := b.refusals.next
	if scan == nil {
		scan = &refusalScan{done: make(chan struct{})}
		b.refusals.next = scan
		go b.scanRefusals(scan)
	}
	scan.entries = append(scan.entries, entry)
	b.refusals.mu.Unlock()
	select {
	case <-scan.done:
		return scan.held[entry]
	case <-ctx.Done():
		return cutShort(ctx)
	}
}

// scanRefusals runs scan once the one before it is done. It runs for whoever
// waits on it, so by a read's ceiling and none of their contexts.
func (b *Backend) scanRefusals(scan *refusalScan) {
	b.refusals.scanning <- struct{}{}
	defer func() { <-b.refusals.scanning }()
	b.refusals.mu.Lock()
	b.refusals.next = nil
	b.refusals.mu.Unlock()
	ctx, cancel := b.bound(context.Background(), b.limits.probe, "")
	defer cancel()
	scan.held, _ = b.holders(ctx, scan.entries)
	close(scan.done)
}

func cutShort(ctx context.Context) error {
	return fmt.Errorf("the scan for a process that may hold it was cut short: %w", context.Cause(ctx))
}

// starter is a process exec'd with args, a zmx command that starts a session's
// daemon when none answers, and the session, before any prefix, it names.
type starter struct {
	proctable.Process
	args    proctable.Args
	session string
}

// holding says that s may hold the session entry. It quotes none of s's
// arguments: a command given to zmx is the user's own and may hold a secret,
// and an error reaches the log.
func (s starter) holding(entry string) error {
	hidden := ""
	if len(s.args.Env) == 0 {
		hidden = " whose environment the kernel doesn't show"
	}
	return fmt.Errorf("process %d, a %q%s, may hold session %q", s.PID, s.Command, hidden, entry)
}

// starters is every starter one scan of the process table reads, ending with
// why the scan can't prove there are no more, unless it can.
func (b *Backend) starters(ctx context.Context) iter.Seq2[starter, error] {
	return func(yield func(starter, error) bool) {
		procs, err := b.processes.list()
		if err != nil {
			yield(starter{}, fmt.Errorf("list the processes that may hold it: %w", err))
			return
		}
		for _, p := range procs {
			args, read, err := b.candidateArgs(ctx, p)
			if err != nil {
				yield(starter{}, fmt.Errorf("read process %d, which may hold it: %w", p.PID, err))
				return
			}
			session, starts := startedName(args.Argv)
			if read && starts && !yield(starter{Process: p, args: args, session: session}, nil) {
				return
			}
			// After each read, the last among them: ctx's end cuts a read short,
			// and leaves the process unread.
			if ctx.Err() != nil {
				yield(starter{}, cutShort(ctx))
				return
			}
		}
	}
}

// candidateArgs reads the listed process p's arguments for a proof, through
// args: read, once they are; unread, with no error, for a process gone
// meanwhile, or for one still unreadable whose kernel name has no zmx in it,
// which is skipped; and the read's failure for one whose name has, as a zmx
// renamed or wrapped may be.
func (b *Backend) candidateArgs(ctx context.Context, p proctable.Process) (args proctable.Args, read bool, err error) {
	args, err = b.processes.args(ctx, p.PID)
	switch {
	case err == nil:
		return args, true, nil
	case errors.Is(err, proctable.ErrGone) || !strings.Contains(p.Command, program):
		return proctable.Args{}, false, nil
	}
	return proctable.Args{}, false, err
}

// mayHold reports whether a process exec'd with args, starting the session
// started after its prefix, may hold the entry: its environment's prefix and
// directory make the entry its session in the Backend's directory. One whose
// environment the kernel doesn't show, as macOS hides a restricted
// (CS_RESTRICT) process's, a platform binary's or tart's, though the hardened
// runtime alone hides nothing, may hold any entry that ends with started, its
// prefix and directory unknown, and no other: a restricted program of that
// argv shape on another name, such as tart run on a VM's, keeps no refusing
// socket from being proved stale. With started empty, naming the prefix
// alone, it holds none, since every entry ends with it: zmx as Portal runs it
// shows its environment, so such a process is no zmx.
func (b *Backend) mayHold(args proctable.Args, started, entry string) bool {
	if len(args.Env) == 0 {
		return started != "" && strings.HasSuffix(entry, started)
	}
	return lookup(args.Env, envPrefix)+started == entry && b.mayBeDir(DirFor(args.Env))
}

// startedName is the session, before any prefix, whose daemon the zmx
// command argv starts when none answers, read as zmx reads it: attach's and
// create's, which zmx parses alike, as attachTarget reads it, and the first
// word after run or write, none naming the prefix alone. An argv zmx answers
// with help starts nothing.
func startedName(argv []string) (string, bool) {
	if len(argv) < 2 || !startingVerbs[argv[1]] {
		return "", false
	}
	if attachVerbs[argv[1]] || createVerbs[argv[1]] {
		return attachTarget(argv[2:])
	}
	if len(argv) == 2 {
		return "", true
	}
	if name := argv[2]; name != "--help" && name != "-h" {
		return name, true
	}
	return "", false
}

// mayBeDir reports whether dir may be the Backend's directory: they resolve
// to one directory, as /tmp and /private/tmp do on macOS, or dir is relative,
// so resolved against a working directory not known here.
func (b *Backend) mayBeDir(dir string) bool {
	return !filepath.IsAbs(dir) || b.isDir(dir)
}

// isDir reports whether dir, absolute, resolves to the Backend's directory.
func (b *Backend) isDir(dir string) bool {
	return filepath.IsAbs(dir) && CanonicalDir(dir) == CanonicalDir(b.dir)
}

// CanonicalDir is dir with its symbolic links resolved, so spellings of one
// zmx directory that differ by links, as /tmp and /private/tmp do on macOS,
// compare equal, and two different directories never do. Spellings that
// differ only by case on a case-insensitive volume, or through a firmlink,
// still compare unequal: the safe side for the holder proof and the record.
// An absolute dir that doesn't resolve has its deepest prefix that does
// resolved as the OS resolves it, each .. taken after the links before it,
// and the rest appended: cleaned when it holds no .., and as written when it
// does, since a .. past a missing directory names no directory the OS can
// find, so it compares equal to nothing else. A path that doesn't exist so
// never compares equal to one that does, which keeps the holder proof as
// strict as resolving existing paths alone. A relative dir that doesn't
// resolve is as written, cleaned.
func CanonicalDir(dir string) string {
	if path, err := filepath.EvalSymlinks(dir); err == nil {
		return path
	}
	if !filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	const sep = string(filepath.Separator)
	elems := strings.Split(strings.TrimRight(dir, sep), sep)
	for i := len(elems) - 1; i > 0; i-- {
		prefix, err := filepath.EvalSymlinks(strings.Join(elems[:i], sep) + sep)
		if err != nil {
			continue
		}
		rest := elems[i:]
		if slices.Contains(rest, "..") {
			return strings.TrimSuffix(prefix, sep) + sep + strings.Join(rest, sep)
		}
		return filepath.Join(append([]string{prefix}, rest...)...)
	}
	return dir
}

// errUnproved is a session's daemon the process table doesn't prove.
var errUnproved = errors.New("no one process is proved the session's zmx daemon")

// OtherDirError is EndDaemon's refusal of a session's daemon proved but for
// one of the directories it was given: its environment sets that variable,
// every time, to one other absolute directory, so the daemon is another's.
type OtherDirError struct {
	PID int
	// Key is the variable, and Dir the directory it names in place of the
	// one EndDaemon was given.
	Key, Dir string
}

func (e *OtherDirError) Error() string {
	return fmt.Sprintf("%v: pid %d's environment sets %s=%s", errUnproved, e.PID, e.Key, e.Dir)
}

func (e *OtherDirError) Unwrap() error { return errUnproved }

// endPoll spaces the looks for a signalled daemon's end.
const endPoll = 20 * time.Millisecond

// EndDaemon ends the zmx daemon of the session name, whatever protocol it
// speaks: SIGTERM, sent through signal to the one process the process table
// proves that daemon, read again alone just before the signal, as a pid may
// be reused between a proof and the signal. A zmx daemon answers SIGTERM by
// unlinking its socket, then hanging up its program, SIGKILLing it half a
// second later and exiting once it has reaped it, so the end never waits on
// the program's own shutdown. EndDaemon waits, within the kill ceiling, for
// the socket and the daemon both to go: once it returns, nothing the session
// ran holds anything. A session whose socket has already gone is ended, and a
// daemon gone or exiting by the second read, as another's SIGTERM leaves one,
// is waited for as one signalled. It signals nothing without the proof: no
// such process or more than one, a table it can't read, as off darwin, or a
// daemon whose environment doesn't set each of dirs' variables, KEY=dir, to
// that directory every time, compared canonically, a relative value only
// ever itself: an *OtherDirError when it sets one, every time, to another
// absolute directory.
func (b *Backend) EndDaemon(ctx context.Context, name string, signal func(pid int, sig syscall.Signal) error, dirs ...string) error {
	if err := b.endDaemon(ctx, name, signal, dirs); err != nil {
		return fmt.Errorf("end the daemon of session %q: %w", name, err)
	}
	return nil
}

func (b *Backend) endDaemon(ctx context.Context, name string, signal func(pid int, sig syscall.Signal) error, dirs []string) error {
	if err := b.ValidateName(name); err != nil {
		return err
	}
	if _, held, err := b.held(name); err != nil || !held {
		return err
	}
	d, err := b.sessionDaemon(ctx, name)
	if err != nil {
		return err
	}
	if err := checkDirs(d.PID, d.args.Env, dirs); err != nil {
		return err
	}
	switch err := b.stillDaemon(ctx, d); {
	case errors.Is(err, proctable.ErrGone):
		return b.awaitEnded(ctx, name, d.PID)
	case err != nil:
		return err
	}
	if err := signal(d.PID, syscall.SIGTERM); err != nil {
		return fmt.Errorf("signal pid %d: %w", d.PID, err)
	}
	return b.awaitEnded(ctx, name, d.PID)
}

// daemon is a process proved a session's zmx daemon, as the proof read it.
type daemon struct {
	proctable.Process
	args proctable.Args
}

// sessionDaemon is the one process the process table proves the zmx daemon
// of the session name in the Backend's directory: detached, and running it as
// runsDaemonOf reads its arguments. A detached process it can't read is
// judged as candidateArgs judges it: one whose kernel name contains zmx
// proves nothing, and any other is skipped, so the proof signals only a
// process it read whole.
func (b *Backend) sessionDaemon(ctx context.Context, name string) (daemon, error) {
	procs, err := b.processes.list()
	if err != nil {
		return daemon{}, fmt.Errorf("list the processes: %w", err)
	}
	var daemons []daemon
	for _, p := range procs {
		if !detached(p) {
			continue
		}
		switch args, read, err := b.candidateArgs(ctx, p); {
		case err != nil:
			return daemon{}, fmt.Errorf("read process %d: %w", p.PID, err)
		case read && b.runsDaemonOf(args, name):
			daemons = append(daemons, daemon{Process: p, args: args})
		}
	}
	if len(daemons) != 1 {
		return daemon{}, fmt.Errorf("%w: %d processes are", errUnproved, len(daemons))
	}
	return daemons[0], nil
}

// stillDaemon reads the proved daemon d again, alone, and fails unless it
// reads as it did when proved: its parent, its terminal, its argv and its
// environment. A pid reused since reads otherwise. One gone or exiting fails
// with proctable.ErrGone.
func (b *Backend) stillDaemon(ctx context.Context, d daemon) error {
	p, err := b.processes.read(d.PID)
	if err != nil {
		return fmt.Errorf("read pid %d again: %w", d.PID, err)
	}
	args, err := b.processes.args(ctx, d.PID)
	if err != nil {
		return fmt.Errorf("read pid %d again: %w", d.PID, err)
	}
	if p.PPID != d.PPID || p.Terminal != d.Terminal || !slices.Equal(args.Argv, d.args.Argv) || !slices.Equal(args.Env, d.args.Env) {
		return fmt.Errorf("%w: pid %d reads otherwise than it did when proved", errUnproved, d.PID)
	}
	return nil
}

// detached reports whether p may be a zmx daemon: a child of launchd on no
// terminal, as zmx's daemon is once it has forked away from the command that
// started it, where a client of the session is neither.
func detached(p proctable.Process) bool { return p.PPID == 1 && !p.Terminal }

// runsDaemonOf reports whether a detached process exec'd with args is proved
// the zmx daemon of the session name in the Backend's directory: exec'd as
// one of startingVerbs on name, after its environment's ZMX_SESSION_PREFIX,
// with its directory the Backend's, compared canonically. One whose
// environment the kernel doesn't show names no directory, so is none.
func (b *Backend) runsDaemonOf(args proctable.Args, name string) bool {
	started, ok := startedName(args.Argv)
	return ok && len(args.Env) > 0 && lookup(args.Env, envPrefix)+started == name && b.isDir(DirFor(args.Env))
}

// checkDirs fails unless env, pid's, sets each of dirs' variables, KEY=dir,
// and to that directory every time it sets it: the same string, or, both
// absolute, one directory once canonical. One it sets, every time, to one
// other absolute directory is an *OtherDirError.
func checkDirs(pid int, env, dirs []string) error {
	for _, entry := range dirs {
		key, dir, _ := strings.Cut(entry, "=")
		values := envValues(env, key)
		switch {
		case len(values) > 0 && !slices.ContainsFunc(values, func(got string) bool { return !sameDir(got, dir) }):
			continue
		case len(values) > 0 && filepath.IsAbs(values[0]) && !slices.ContainsFunc(values, func(got string) bool { return got != values[0] }):
			return &OtherDirError{PID: pid, Key: key, Dir: values[0]}
		}
		return fmt.Errorf("%w: pid %d's environment doesn't name %q", errUnproved, pid, entry)
	}
	return nil
}

// envValues is every value env sets key to, in order.
func envValues(env []string, key string) []string {
	var values []string
	for _, kv := range env {
		if k, value, _ := strings.Cut(kv, "="); k == key {
			values = append(values, value)
		}
	}
	return values
}

// sameDir reports whether got names dir: the same string, or, both absolute,
// one directory once canonical. A relative got is only ever itself.
func sameDir(got, dir string) bool {
	return got == dir || filepath.IsAbs(got) && filepath.IsAbs(dir) && CanonicalDir(got) == CanonicalDir(dir)
}

// awaitEnded waits, within the kill ceiling, for the session name's socket to
// go and pid, its daemon, to exit.
func (b *Backend) awaitEnded(ctx context.Context, name string, pid int) error {
	ctx, cancel := b.bound(ctx, b.limits.kill, "")
	defer cancel()
	for {
		left, err := b.left(ctx, name, pid)
		switch {
		case err != nil:
			return fmt.Errorf("look for pid %d's end: %w", pid, err)
		case left == "":
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", left, context.Cause(ctx))
		case <-time.After(endPoll):
		}
	}
}

// left says what is left of the session name's daemon, pid: its socket while
// it is held, then pid while the table shows it the daemon still; nothing
// once the table shows no such process, or one no longer proved the daemon,
// as a pid reused is not. Unlike the proof's scan, it fails on pid unreadable,
// whatever the kernel names it: that one pid was the daemon.
func (b *Backend) left(ctx context.Context, name string, pid int) (string, error) {
	if _, held, err := b.held(name); err != nil || held {
		return "its socket is still there", err
	}
	procs, err := b.processes.list()
	if err != nil {
		return "", fmt.Errorf("list the processes: %w", err)
	}
	i := slices.IndexFunc(procs, func(p proctable.Process) bool { return p.PID == pid })
	if i < 0 || !detached(procs[i]) {
		return "", nil
	}
	switch args, err := b.processes.args(ctx, pid); {
	case errors.Is(err, proctable.ErrGone):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read process %d: %w", pid, err)
	case b.runsDaemonOf(args, name):
		return fmt.Sprintf("pid %d is still its daemon", pid), nil
	}
	return "", nil
}
