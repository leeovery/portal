// Package zmx implements backend.Backend on zmx: over zmx's socket protocol
// for listing, kill, detach, history and telling a session its directory,
// and by running the zmx binary to create a session and to attach to one,
// since creation is no protocol message. It targets the zmx build pinned in
// scripts/zmx-commit.
package zmx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/bootid"
	"github.com/leeovery/portal/internal/runnertoken"
)

const (
	envDir     = "ZMX_DIR"
	envSession = "ZMX_SESSION"
	// envPrefix is prepended by zmx to every session name it is given.
	envPrefix   = "ZMX_SESSION_PREFIX"
	envTmux     = "TMUX"
	envTmuxPane = "TMUX_PANE"
	// envTerm, envTermProgram and envTermProgramVersion name the terminal a
	// process runs in; inside tmux they name tmux.
	envTerm               = "TERM"
	envTermProgram        = "TERM_PROGRAM"
	envTermProgramVersion = "TERM_PROGRAM_VERSION"
	// envNoDetachKey turns off zmx's ctrl+\ detach.
	envNoDetachKey = "ZMX_NO_DETACH_KEY"
)

// ceilings bound each operation beneath its caller's context. A probe gets
// the second zmx gives one.
type ceilings struct {
	probe, create, kill, detach, history time.Duration
}

var defaultCeilings = ceilings{
	probe:   time.Second,
	create:  10 * time.Second,
	kill:    5 * time.Second,
	detach:  5 * time.Second,
	history: 10 * time.Second,
}

var errHungUp = fmt.Errorf("zmx daemon hung up without ending its session: %w", backend.ErrTimeout)

// Config binds a Backend.
type Config struct {
	// Binary is the zmx executable Create runs and AttachCommand names.
	Binary string
	// Dir is the zmx directory, absolute.
	Dir string
	// Environ supplies the environment every zmx run starts from, and the
	// process's own ZMX_SESSION; nil is os.Environ.
	Environ func() []string
	// Hostname names this machine, to tell a session's local cwd from one on
	// another host; nil is os.Hostname.
	Hostname func() (string, error)
	// BootTime is when this machine booted, to tell a stale socket from a
	// session not answering; nil reads it from the kernel.
	BootTime func() (time.Time, error)
}

// Backend drives the zmx sessions in one zmx directory.
type Backend struct {
	binary   string
	dir      string
	environ  func() []string
	hostname func() (string, error)
	booted   func() (time.Time, error)
	// now is the clock a session's age is told by.
	now    func() time.Time
	limits ceilings
	// keeps, when set, judges by name each variable of environ that a session
	// Create makes inherits.
	keeps func(name string) bool
	// away has a session Create makes kept from the caller's terminal.
	away bool
	// processes is the process table everything that isn't asked of a session
	// is read from.
	processes processTable
	// refusals is what the process table is to judge, but for a List's.
	refusals *refusals
	// stat reads a directory WorkDir compares.
	stat func(string) (fs.FileInfo, error)
	// comparisons holds a value for each comparison of two directories under
	// way.
	comparisons chan struct{}
}

var _ backend.Backend = (*Backend)(nil)

// New binds a Backend to cfg.Dir, which must be absolute.
func New(cfg Config) (*Backend, error) {
	if !filepath.IsAbs(cfg.Dir) {
		return nil, fmt.Errorf("bind zmx backend: directory %q is not absolute", cfg.Dir)
	}
	b := &Backend{
		binary:      cfg.Binary,
		dir:         filepath.Clean(cfg.Dir),
		environ:     cfg.Environ,
		hostname:    cfg.Hostname,
		booted:      cfg.BootTime,
		now:         time.Now,
		limits:      defaultCeilings,
		processes:   systemProcesses,
		refusals:    &refusals{scanning: make(chan struct{}, 1)},
		stat:        os.Stat,
		comparisons: make(chan struct{}, comparisonsAtOnce),
	}
	if b.environ == nil {
		b.environ = os.Environ
	}
	if b.hostname == nil {
		b.hostname = os.Hostname
	}
	if b.booted == nil {
		b.booted = bootid.BootTime
	}
	return b, nil
}

func (b *Backend) KeepingEnv(keep func(name string) bool) backend.Backend {
	c := *b
	c.keeps = keep
	return &c
}

func (b *Backend) AwayFromTerminal() backend.Backend {
	c := *b
	c.away = true
	return &c
}

// Dir is the zmx directory the Backend is bound to.
func (b *Backend) Dir() string { return b.dir }

// CommandBegins reports whether shown is how zmx reports a command that
// begins with start, as the package's CommandBegins judges it.
func (b *Backend) CommandBegins(shown string, start []string) bool {
	return CommandBegins(shown, start)
}

// ReachEnv is the environment another process needs to reach the sessions b
// does: b's directory. Every zmx Portal runs has ZMX_SESSION_PREFIX removed,
// so no prefix is needed.
func (b *Backend) ReachEnv() []string {
	return []string{envDir + "=" + b.dir}
}

// Session asks the session held under exactly name for its Info record, within
// the probe ceiling, on a connection of its own.
func (b *Backend) Session(ctx context.Context, name string) (backend.Session, error) {
	i, err := b.askWithin(ctx, name)
	if err != nil {
		return backend.Session{}, fmt.Errorf("read session %q: %w", name, err)
	}
	// Without a hostname only a cwd with no host, or localhost, reads as
	// local, as in List.
	hostname, _ := b.hostname()
	return sessionOf(name, i, hostname), nil
}

// Exists reports whether a session that answers is held under exactly name.
// A stale socket, a name held only under another spelling, or one no session
// can have, does not count. A session that gives no well-formed answer is
// neither live nor gone, and is ErrTimeout.
func (b *Backend) Exists(ctx context.Context, name string) (bool, error) {
	_, err := b.askWithin(ctx, name)
	if errors.Is(err, backend.ErrNoSuchSession) || errors.Is(err, backend.ErrInvalidName) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check session %q: %w", name, err)
	}
	return true, nil
}

// AttachCommand runs zmx attach on name, which must answer: zmx attach on a
// socket that refuses would replace it with a new session, orphaning any
// daemon behind it, and on a daemon that does not answer would hang the
// terminal. Inside a session that answers in the Backend's directory, the
// command keeps the caller's ZMX_SESSION, so zmx switches that session's
// clients to name and exits at once instead of nesting. Inside one definitely
// not there, held by no socket or under no name one can have, it drops
// ZMX_SESSION, with which zmx attach would switch a session it cannot reach,
// and outside the Backend's directory too, where it would switch another
// directory's session of the same name. Inside one that doesn't answer in
// time it fails, since either guess may be wrong: a zmx attach nested in the
// session it attaches feeds the session's output back into itself until the
// session is killed. The caller's session is asked at most once: when it is
// name, name's answer stands for it. It drops tmux's variables, as Create
// does (see env): a session that ends between the probe and the attach is
// made afresh by zmx attach. It drops ZMX_NO_DETACH_KEY: Portal's attach
// runner ends an attach with zmx's ctrl+\, which that turns into input for
// the session. Each session is asked within a probe ceiling of its own, so a
// slow one cannot starve the other.
func (b *Backend) AttachCommand(ctx context.Context, name string) (backend.Command, error) {
	if err := CheckAttach(name); err != nil {
		return backend.Command{}, fmt.Errorf("attach session %q: %w", name, err)
	}
	if _, err := b.askWithin(ctx, name); err != nil {
		return backend.Command{}, fmt.Errorf("attach session %q: %w", name, err)
	}
	switches, err := b.switches(ctx, name)
	if ctx.Err() != nil {
		return backend.Command{}, fmt.Errorf("attach session %q: %w", name, context.Cause(ctx))
	}
	if err != nil {
		return backend.Command{}, fmt.Errorf("attach session %q: %w", name, err)
	}
	cmd := backend.Command{Argv: []string{b.binary, "attach", name}, Switches: switches}
	if switches {
		cmd.Env = b.env(envPrefix, envNoDetachKey)
	} else {
		cmd.Env = b.env(envPrefix, envSession, envNoDetachKey)
	}
	return cmd, nil
}

// UnseenAttach is AttachCommand's zmx attach without the caller's ZMX_SESSION,
// with which zmx would switch the caller's session, so it asks nothing of that
// session. Its environment says that nobody sees its terminal.
func (b *Backend) UnseenAttach(ctx context.Context, name string) (backend.Command, error) {
	if err := CheckAttach(name); err != nil {
		return backend.Command{}, fmt.Errorf("attach session %q unseen: %w", name, err)
	}
	if name == b.Current() {
		return backend.Command{}, fmt.Errorf("attach session %q unseen: this runs in it", name)
	}
	if _, err := b.askWithin(ctx, name); err != nil {
		return backend.Command{}, fmt.Errorf("attach session %q unseen: %w", name, err)
	}
	attach := backend.Command{
		Argv: []string{b.binary, "attach", name},
		Env:  b.env(envPrefix, envSession, envNoDetachKey),
	}
	return b.Track(attach, runnertoken.Var, runnertoken.Unseen), nil
}

// switches reports whether zmx attach on target, which has just answered, run
// in this process's environment, would switch the caller's session: one that
// answers in the zmx directory that environment names, when that is the
// Backend's own. A caller's session that neither answers nor is definitely
// gone is an error naming it, wrapping none of the backend's errors, which a
// caller would read as target's own fault.
func (b *Backend) switches(ctx context.Context, target string) (bool, error) {
	current := b.Current()
	switch current {
	case "":
		return false, nil
	case target:
		return true, nil
	}
	_, err := b.askWithin(ctx, current)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, backend.ErrNoSuchSession) || errors.Is(err, backend.ErrInvalidName):
		return false, nil
	}
	return false, fmt.Errorf("session %s, which this runs in, is not answering, so whether zmx would switch it or nest in it can't be told; nothing was opened: %v", current, err)
}

// askWithin asks the session held under exactly name for its Info record,
// within the probe ceiling.
func (b *Backend) askWithin(ctx context.Context, name string) (info, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	c, s, err := b.open(ctx, name)
	if err != nil {
		return info{}, err
	}
	defer func() { _ = c.Close() }()
	i, err := c.askInfo()
	if err != nil {
		return info{}, b.noAnswer(ctx, s, err)
	}
	return i, nil
}

// Kill waits for the daemon to hang up. zmx unlinks a session's socket before
// it closes the session's clients, so a hangup with the socket gone means the
// name is free, and one with the socket still there is a daemon not
// answering. A message to a stopped daemon waits in its socket and lands once
// it runs again.
func (b *Backend) Kill(ctx context.Context, name string) error {
	ctx, cancel := b.bound(ctx, b.limits.kill, "; the kill may still land")
	defer cancel()
	c, s, err := b.open(ctx, name)
	if err != nil {
		return fmt.Errorf("kill session %q: %w", name, unsent(err))
	}
	defer func() { _ = c.Close() }()
	if err := c.hangupAfter(tagKill); err != nil {
		return fmt.Errorf("kill session %q: %w", name, failure(ctx, err))
	}
	if b.stillHeld(s) {
		return fmt.Errorf("kill session %q: %w", name, errHungUp)
	}
	return nil
}

// unsent marks err, why a kill's connection couldn't be opened, as a kill never
// sent, but for a session found gone.
func unsent(err error) error {
	if errors.Is(err, backend.ErrNoSuchSession) {
		return err
	}
	return fmt.Errorf("%w: %w", backend.ErrKillUnsent, err)
}

// Detach waits for the daemon to hang up: DetachAll answers nothing, but
// closes every connection to the session, this one included. So a daemon
// that hangs up on every request looks like one that detached.
func (b *Backend) Detach(ctx context.Context, name string) error {
	ctx, cancel := b.bound(ctx, b.limits.detach, "; the detach may still land")
	defer cancel()
	c, _, err := b.open(ctx, name)
	if err != nil {
		return fmt.Errorf("detach session %q: %w", name, err)
	}
	defer func() { _ = c.Close() }()
	if err := c.hangupAfter(tagDetachAll); err != nil {
		return fmt.Errorf("detach session %q: %w", name, failure(ctx, err))
	}
	return nil
}

// History asks for the whole history with a History request, and a bounded
// one with a Capture request: zmx's Capture of 0 rows is the screen alone. An
// answer over the payload zmx's frames hold is ErrHistoryTooLarge, never the
// timeout of a corrupt frame: zmx caps the scrollback in lines, not bytes, so
// a wide, heavily styled one, or a cap the user's config raised, answers so.
func (b *Backend) History(ctx context.Context, name string, rows int) ([]byte, error) {
	if rows < 0 {
		return nil, fmt.Errorf("read history of session %q: negative row count %d", name, rows)
	}
	ctx, cancel := b.bound(ctx, b.limits.history, "")
	defer cancel()
	c, s, err := b.open(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("read history of session %q: %w", name, err)
	}
	defer func() { _ = c.Close() }()
	request, payload := tagHistory, []byte{historyVT}
	if rows > 0 {
		request, payload = tagCapture, encodeCapture(historyVT, uint32(min(rows, math.MaxUint32)))
	}
	if err := c.send(request, payload); err != nil {
		return nil, fmt.Errorf("read history of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	vt, err := c.await(request)
	if errors.Is(err, errUnsupported) {
		return nil, fmt.Errorf("read history of session %q: %w: %w", name, err, backend.ErrHistoryUnavailable)
	}
	if f, ok := errors.AsType[*oversizedFrame](err); ok && f.tag == request {
		return nil, fmt.Errorf("read history of session %q: a %d-byte history, over the %d bytes a zmx frame holds: %w", name, f.len, maxPayload, backend.ErrHistoryTooLarge)
	}
	if err != nil {
		return nil, fmt.Errorf("read history of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	if len(vt) == 0 {
		return nil, fmt.Errorf("read history of session %q: %w", name, backend.ErrHistoryUnavailable)
	}
	return vt, nil
}

// Current reads ZMX_SESSION, which zmx sets in every session's processes,
// when the environment's zmx directory is the Backend's: a session in another
// directory is none of the Backend's.
func (b *Backend) Current() string {
	env := b.environ()
	if filepath.Clean(DirFor(env)) != b.dir {
		return ""
	}
	return CurrentFor(env)
}

// CurrentFor is the session the environment environ runs in, empty outside
// one: what Current reads, with no Backend to bind.
func CurrentFor(environ []string) string {
	return lookup(environ, envSession)
}

// SessionEntry is the entry, ZMX_SESSION=name, that zmx sets in the
// environment of the process the session name runs. That process carries
// ReachEnv's entries as well, but only because every zmx run the Backend
// makes sets them: zmx sets no ZMX_DIR of its own.
func SessionEntry(name string) string {
	return envSession + "=" + name
}

// SessionMarks are the entries the environment of the process session name
// runs carries, given reach, the ReachEnv of the Backend that made it:
// SessionEntry, and reach. It refuses a reach naming no directory, since
// SessionEntry alone marks the session of that name in every directory, a
// developer's own included.
func SessionMarks(name string, reach []string) ([]string, error) {
	if dir, _ := lookupSet(reach, envDir); dir == "" {
		return nil, fmt.Errorf("mark session %s: %q names no %s", name, reach, envDir)
	}
	return append([]string{SessionEntry(name)}, reach...), nil
}

// ProtocolVersion is the socket protocol version that the daemon of the live
// session name speaks, read from the header of its answer to Info alone. Any
// version but ProtocolVersion is unsupported. A daemon of a framing with no
// version byte may give no answer, so ErrTimeout: it can read the request as
// a frame still awaiting payload, and any output it broadcasts meanwhile is
// no answer. A socket that refuses connections is ErrRefusing.
func (b *Backend) ProtocolVersion(ctx context.Context, name string) (int, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	c, s, err := b.open(ctx, name)
	if err != nil {
		return 0, fmt.Errorf("read protocol version of session %q: %w", name, err)
	}
	defer func() { _ = c.Close() }()
	if err := c.send(tagInfo, nil); err != nil {
		return 0, fmt.Errorf("read protocol version of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	version, err := c.answerVersion()
	if err != nil {
		return 0, fmt.Errorf("read protocol version of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	return int(version), nil
}

// open connects to the live session held under exactly name. A name held only
// under another spelling, or behind a stale socket, is ErrNoSuchSession: on a
// folding filesystem zmx's socket for foo answers for FOO. A socket that does
// not accept, though a daemon may be behind it, is ErrTimeout.
func (b *Backend) open(ctx context.Context, name string) (*conn, socket, error) {
	if err := b.checkLookup(name); err != nil {
		return nil, socket{}, err
	}
	s, ok, err := b.held(name)
	if err != nil {
		return nil, socket{}, err
	}
	if !ok {
		return nil, socket{}, backend.ErrNoSuchSession
	}
	if s.name != name {
		return nil, socket{}, &backend.HeldAsError{Held: s.name}
	}
	c, err := b.connect(ctx, name)
	if gone(err) {
		return nil, socket{}, fmt.Errorf("%w: %w", err, backend.ErrNoSuchSession)
	}
	if err != nil {
		return nil, socket{}, failure(ctx, err)
	}
	return c, s, nil
}

// stillHeld reports whether the directory still holds the very socket file s.
func (b *Backend) stillHeld(s socket) bool {
	info, err := os.Stat(b.path(s.name))
	return err == nil && os.SameFile(s.info, info)
}

// bound puts the operation's ceiling beneath ctx. Past it, the operation
// fails with ErrTimeout, and note says what that leaves undecided.
func (b *Backend) bound(ctx context.Context, limit time.Duration, note string) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("no answer in %s%s: %w", limit, note, backend.ErrTimeout))
}

// env is the environment every zmx the Backend runs gets: without the drop
// keys or tmux's variables, with ZMX_DIR set to the Backend's directory. A
// session zmx makes inherits the run's environment, and must not take itself
// to be inside the caller's tmux: so TMUX and TMUX_PANE go, and, when TMUX is
// set, the terminal identity tmux gives its panes, TERM_PROGRAM,
// TERM_PROGRAM_VERSION and a TERM naming tmux or screen. zmx keeps the
// creator's TERM unless it is unset, dumb or, from 1.0.2, empty, when it sets
// its own.
func (b *Backend) env(drop ...string) []string {
	environ := b.environ()
	_, inTmux := lookupSet(environ, envTmux)
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		key, value, _ := strings.Cut(kv, "=")
		return key == envDir || key == envTmux || key == envTmuxPane || slices.Contains(drop, key) || inTmux && tmuxIdentity(key, value)
	})
	return append(env, envDir+"="+b.dir)
}

// tmuxIdentity reports whether the variable key=value is part of the terminal
// identity tmux gives the processes in its panes.
func tmuxIdentity(key, value string) bool {
	switch key {
	case envTermProgram, envTermProgramVersion:
		return true
	case envTerm:
		return slices.ContainsFunc([]string{"tmux", "screen"}, func(term string) bool {
			return value == term || strings.HasPrefix(value, term+"-")
		})
	}
	return false
}

// lookup is key's value in env, the first entry winning, as zmx's getenv
// reads its own environment.
func lookup(env []string, key string) string {
	value, _ := lookupSet(env, key)
	return value
}

// lookupSet is lookup that also reports whether key is set at all.
func lookupSet(env []string, key string) (value string, set bool) {
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			return v, true
		}
	}
	return "", false
}

// DirFor is the directory zmx uses in the environment environ, resolved as
// zmx's cfg.zig does, each variable's first entry winning: ZMX_DIR when set,
// otherwise zmx in XDG_RUNTIME_DIR, otherwise zmx-<uid> in TMPDIR, or in /tmp
// when TMPDIR is unset. zmx sets no ZMX_DIR of its own in a session, so a
// session started without one is in this default directory.
func DirFor(environ []string) string {
	if dir, ok := lookupSet(environ, envDir); ok {
		return dir
	}
	if runtimeDir, ok := lookupSet(environ, "XDG_RUNTIME_DIR"); ok {
		return runtimeDir + "/zmx"
	}
	tmp, ok := lookupSet(environ, "TMPDIR")
	if !ok {
		tmp = "/tmp"
	}
	return strings.TrimRight(tmp, "/") + "/zmx-" + strconv.Itoa(os.Getuid())
}
