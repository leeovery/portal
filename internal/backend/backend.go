// Package backend defines the terminal-session backend Portal drives, in
// Portal's own terms: a session is a persistent terminal with a name, a
// directory and a command. Windows, panes, servers and options exist only
// inside a driver. internal/backend/zmx is the driver.
package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/programstatus"
)

var (
	// ErrNoSuchSession is returned, possibly wrapped, by an operation naming a
	// session the backend does not hold.
	ErrNoSuchSession = errors.New("no such session")

	// ErrSessionExists is matched by Create's refusal of a name the backend
	// already holds, a *SessionExistsError.
	ErrSessionExists = errors.New("session already exists")

	// ErrInvalidName is returned, wrapped with the reason, for a name the
	// backend cannot hold.
	ErrInvalidName = errors.New("invalid session name")

	// ErrNameTooLong is the ErrInvalidName of a name longer than the backend
	// can hold, which a shorter one need not be.
	ErrNameTooLong = fmt.Errorf("%w: too long", ErrInvalidName)

	// ErrTimeout is returned, wrapped, by an operation the backend did not
	// answer in time, such as a kill of a wedged session, and by any call on a
	// session that is held but not answering at all.
	ErrTimeout = errors.New("backend did not answer in time")

	// ErrKillUnsent is returned, wrapped, by a Kill that failed before it sent
	// the session anything, so it can't land later. A Kill that failed any
	// other way, but for ErrNoSuchSession, may have sent it.
	ErrKillUnsent = errors.New("the kill was never sent")

	// ErrHistoryUnavailable is returned, wrapped, by History when the backend
	// answered without the session's screen. It is never a blank transcript.
	ErrHistoryUnavailable = errors.New("session history unavailable")

	// ErrHistoryTooLarge is returned, wrapped, by History when the session
	// answered with a history larger than the backend reads. It says so, with
	// the size, and is no timeout: the session answered, and will answer as
	// large again.
	ErrHistoryTooLarge = errors.New("session history too large to read")

	// ErrUnreadableClient is returned, wrapped, by a search for a session's
	// client processes that met a process it could not read, which might have
	// been one of them.
	ErrUnreadableClient = errors.New("a process that may be a client can't be read")

	// ErrUnsupportedProtocol is returned, wrapped, by a Create whose session
	// came up speaking a protocol Portal doesn't support, as every session
	// the backend makes would. The backend has tried to end that session
	// first, and the error says whether it went.
	ErrUnsupportedProtocol = errors.New("the session speaks a protocol Portal doesn't support")
)

// SessionExistsError is Create's refusal of a name the backend already holds.
// It matches ErrSessionExists.
type SessionExistsError struct {
	// Name is the name Create was given.
	Name string
	// Held is the name as the backend holds it, which differs from Name when
	// the backend folds case or Unicode normalisation; empty when unknown.
	Held string
}

func (e *SessionExistsError) Error() string {
	if e.Held == "" || e.Held == e.Name {
		return fmt.Sprintf("create session %q: %v", e.Name, ErrSessionExists)
	}
	return fmt.Sprintf("create session %q: %v as %q", e.Name, ErrSessionExists, e.Held)
}

func (e *SessionExistsError) Unwrap() error { return ErrSessionExists }

// HeldAsError is a per-session call's refusal of a name the backend holds
// only under another spelling, as a filesystem that folds case or Unicode
// normalisation holds it. It matches ErrNoSuchSession.
type HeldAsError struct {
	// Held is the name as the backend holds it.
	Held string
}

func (e *HeldAsError) Error() string {
	return fmt.Sprintf("held as %q: %v", e.Held, ErrNoSuchSession)
}

func (e *HeldAsError) Unwrap() error { return ErrNoSuchSession }

// portalPrefix marks Portal's own sessions, such as _portal-saver.
const portalPrefix = "_"

// Session is one live session as the backend reports it.
type Session struct {
	Name string
	// Answered reports whether the session answered the listing. When it is
	// false the session exists but only Name is known, and every other field
	// is its zero value, not a reading. Such a session, silent, turning
	// connections away, or hanging up without a well-formed answer, fails
	// every call naming it with ErrTimeout until it answers again, and Create
	// refuses its name. Only Detach cannot tell a hangup from its own success.
	Answered bool
	// Dir is the session's working directory, empty when the backend reports
	// none it can name on this machine.
	Dir string
	// PID is the process the session runs: its command or shell, not the
	// backend's own process hosting it.
	PID int
	// Created is zero when the backend reports no creation time.
	Created time.Time
	// Command is the command the session was created with, for display; empty
	// for the user's shell.
	Command string
}

// PortalOwned reports whether the session is one of Portal's own. Listings
// shown to the user hide these.
func (s Session) PortalOwned() bool { return IsPortalOwned(s.Name) }

// IsPortalOwned reports whether name is one of Portal's own sessions' names,
// for a caller holding a name and no Session, such as an index entry's.
func IsPortalOwned(name string) bool { return strings.HasPrefix(name, portalPrefix) }

// RecheckAfter is how long a session a Create may have made is given to
// answer before it is asked for again: a probe's ceiling, the second zmx
// gives one.
const RecheckAfter = time.Second

// AskAgain asks b once more, RecheckAfter on, for the session a Create
// returned with only its name: under load the session may not have answered
// in time, and it may never have been made. The wait goes through wait, and
// neither it nor the ask ends with ctx, since what they settle Create may
// already have made.
func AskAgain(ctx context.Context, b Backend, name string, wait func(context.Context, time.Duration) error) (Session, error) {
	ctx = context.WithoutCancel(ctx)
	_ = wait(ctx, RecheckAfter)
	return b.Session(ctx, name)
}

// AskTwice is the session named name as ask gives it, asked for again RecheckAfter
// on where it didn't answer: a loaded machine can keep a healthy one past a
// probe's ceiling once.
func AskTwice(ctx context.Context, ask func(ctx context.Context, name string) (Session, error), name string) (Session, error) {
	s, err := ask(ctx, name)
	if !errors.Is(err, ErrTimeout) || Pause(ctx, RecheckAfter) != nil {
		return s, err
	}
	return ask(ctx, name)
}

// Held reports whether a terminal holds name: b answers the environment of a
// client leading it, or Attached counts a terminal on it. Only an attach sends
// the backend its environment: a reader (the saver's capture, a preview's read,
// a listing's probe, the daemon's listener, a command run in the session) sends
// none, so even one the backend makes the leader answers none, and none of them
// is an attach, so none holds a session. A Portal runner's client always tracks
// a variable of its own and a raw attach tracks the backend's default list, so
// each answers one; a raw one started with no variables to track answers none,
// and holds the session only as Attached counts it. Either way of holding it is
// enough; what neither read can tell is an error, and no terminal.
func Held(ctx context.Context, b Backend, name string) (bool, error) {
	leader, leaderErr := b.LeaderEnv(ctx, name)
	if len(leader) > 0 {
		return true, nil
	}
	attached, err := b.Attached()
	if attached[name] != (Terminals{}) {
		return true, nil
	}
	return false, errors.Join(leaderErr, err)
}

// Terminals is how many terminals are attached to a session: Seen those somebody may be
// looking at, and Unseen Portal's own that nobody can (UnseenAttach). Either kind holds the
// session, but nobody is in one that only the second does.
type Terminals struct{ Seen, Unseen int }

// Pause waits d, or until ctx ends, returning its cause then.
func Pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}

// Command is a process to run: its argv, with Argv[0] the program's path, its
// complete environment, and its working directory, empty to inherit the
// caller's.
type Command struct {
	Argv []string
	Env  []string
	Dir  string
	// Switches reports that the command, run inside a session, switches that
	// session's clients to another and exits at once, rather than attaching
	// the caller's terminal until it detaches.
	Switches bool
}

// ClientEnv is the environment a backend tracks for one client attached to a
// session: each variable it tracks for that client, in the backend's order,
// set or unset.
type ClientEnv []EnvVar

// EnvVar is one tracked variable.
type EnvVar struct {
	Name, Value string
	// Unset reports that the client's environment lacked the variable.
	Unset bool
}

// Lookup is name's value, and whether it is tracked and set.
func (e ClientEnv) Lookup(name string) (string, bool) {
	for _, v := range e {
		if v.Name == name && !v.Unset {
			return v.Value, true
		}
	}
	return "", false
}

// Matches reports whether a process exec'd with environ carries e: each
// variable e has set, set to the same value in environ, and each e has unset,
// absent from it. The last of a variable's entries in environ is its value.
func (e ClientEnv) Matches(environ []string) bool {
	for _, v := range e {
		value, set := lookupLast(environ, v.Name)
		if set == v.Unset || value != v.Value {
			return false
		}
	}
	return true
}

func lookupLast(environ []string, name string) (value string, set bool) {
	for _, kv := range environ {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			value, set = v, true
		}
	}
	return value, set
}

// ClientProcess is a process attached to a session as one of its clients, as
// the process table shows it: its pid, and the environment it was exec'd with.
type ClientProcess struct {
	PID int
	Env []string
}

// Process names one process: its pid, and when it started, which tells it from a
// later one given the same pid. The zero Process names none.
type Process struct {
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
}

// Same reports whether p and q name one process.
func (p Process) Same(q Process) bool { return p.PID == q.PID && p.Started.Equal(q.Started) }

// Work is a session, as List answered it, whose work's directory is asked for.
type Work struct {
	Session Session
	// Program is the process known to do the work, which nothing in the
	// foreground of the session's terminal need be; 0 when none is known.
	Program int
}

// Found is what FindWork finds, by session name.
type Found struct {
	Dirs        map[string]string
	Foregrounds map[string]foreground.State
}

// SocketFile is one socket file, == to itself alone: a session made again under
// a name has another.
type SocketFile struct {
	Device, Inode uint64
	// Made is when it was made, in nanoseconds since the epoch: a filesystem may
	// give an inode again.
	Made int64
}

// Listening is a connection to a session that reads what the session prints.
type Listening interface {
	// Hear hands report each program's report of what it is doing that the
	// session prints from here on, in order, until the connection ends, and
	// returns why it did, never nil: the context's cause, ErrNoSuchSession once
	// the session has ended, or anything else for a connection dropped, which
	// Listen can make again. It reads without a pause but for report, which must
	// not wait on anything: the backend keeps for the listener, without limit,
	// whatever the session prints that it is yet to read.
	Hear(report func(programstatus.Report)) error
	// Close ends the connection.
	Close() error
}

// Backend is the session backend. Every call that reaches the backend takes a
// context and fails with its cause once it ends; each also has a ceiling of
// its own, past which it fails with ErrTimeout. List differs on both counts.
type Backend interface {
	// List returns every session, Portal's own included, in name order. A
	// failed read is an error, never an empty list. Its ceiling bounds the
	// whole listing, and a session that has not answered by then is listed
	// with Answered false. It fails with the context's cause only when the
	// context ends before every session has answered or failed to.
	List(ctx context.Context) ([]Session, error)
	// Session reads the one live session of exactly this name, as List would
	// report it, without asking any other. A name held only under another
	// spelling is a *HeldAsError; a session that does not answer is
	// ErrTimeout, never a Session with only its name.
	Session(ctx context.Context, name string) (Session, error)
	// Sockets is the socket file of every session the backend may hold, Portal's
	// own included, by name, asking none of them: so a session that doesn't
	// answer is among them, and one whose daemon died, leaving its socket.
	Sockets() (map[string]SocketFile, error)
	// Exists reports whether the backend holds a live session of exactly this
	// name. A session it can tell neither live nor gone is ErrTimeout.
	Exists(ctx context.Context, name string) (bool, error)
	// Create starts a detached session running command in dir, with no
	// terminal attached, and env's entries, NAME=value, set in its
	// environment over those the backend sets. An empty command runs the
	// user's shell. It succeeds only once the backend reports it made the
	// session, whatever the command does next: a command that exits at once
	// still made a session.
	// It returns the session as the new session answers, as List would
	// report it; one that has already ended, or does not answer in time, is
	// returned with only its name, unless it speaks a protocol Portal doesn't
	// support: that one is refused with ErrUnsupportedProtocol, so no caller
	// keeps a session it can't talk to, once the backend has tried to end it;
	// one it couldn't end is left running, and the error says so. A held
	// name, including one held under another case or normalisation, is
	// refused with a *SessionExistsError.
	// The check and the creation are not atomic: a concurrent creator of the
	// same name can win, and this call then briefly attaches to its session
	// and returns the same refusal.
	Create(ctx context.Context, name, dir string, command []string, env ...string) (Session, error)
	// KeepingEnv is this backend, but that each session its Create makes
	// inherits, of this process's environment, only the variables keep reports
	// by name. What Create is handed, and what the session is reached by, are
	// set in it all the same.
	KeepingEnv(keep func(name string) bool) Backend
	// AwayFromTerminal is this backend, but that each session its Create makes is
	// made with nothing of the caller's terminal: neither its size, nor its closing,
	// which can hold up for good a session being made at that moment.
	AwayFromTerminal() Backend
	// AttachCommand is the process that attaches the caller's terminal to the
	// live session of exactly this name, or, run inside a session, switches
	// that session's clients to it, as its Switches says.
	AttachCommand(ctx context.Context, name string) (Command, error)
	// UnseenAttach is the process that attaches a terminal of Portal's own,
	// which nobody sees, to the live session of exactly this name. Unlike
	// AttachCommand's it attaches that terminal wherever this runs, so inside a
	// session it never moves that session's terminals. It refuses the session it
	// runs in, whose own output it would feed back into it. LeaderEnv and Attached
	// each tell the terminal from one somebody sees.
	UnseenAttach(ctx context.Context, name string) (Command, error)
	// Track is command, an attach command, with name set to value in its
	// environment and tracked: LeaderEnv reports it while the client the
	// command attaches leads the session. The given command is unchanged.
	Track(command Command, name, value string) Command
	// LeaderEnv is the tracked environment of the client leading the
	// session: the one that last sent it keyboard input, or one that attached
	// while no client led it. It is empty when no client leads.
	LeaderEnv(ctx context.Context, name string) (ClientEnv, error)
	// AttachClients is the processes attached to the session as its clients,
	// as the process table shows them, with the environment each was exec'd
	// with. A process that might be one and can't be read fails the search
	// with ErrUnreadableClient.
	AttachClients(name string) ([]ClientProcess, error)
	// Attached is the terminals attached to each session, those with none left
	// out, as the processes and the connections each holds show it. It
	// counts attaches alone, whoever asks, and none that reads no terminal: no
	// reader's connection, nor the daemon's listener's, whether or not that daemon
	// still runs, nor what Create attaches to make its session, whatever it is run
	// from. A terminal a Detach has just dropped may be counted for a moment. Where
	// one that may be attached can't be read, it fails, with ErrUnreadableClient,
	// beside what it could tell.
	Attached() (map[string]Terminals, error)
	// Listen connects to the live session of exactly this name to hear what it
	// prints from then on, until ctx ends or the session drops the connection,
	// as it does every client's at a Detach. The session takes it for no
	// terminal: the listener never leads it, sizes it or types into it, and what
	// the backend answers a program for want of a terminal it still answers.
	// The caller closes the Listening. It fails as Session does, but that a
	// session which doesn't answer is still listened to.
	Listen(ctx context.Context, name string) (Listening, error)
	// Foreground is the programs each of sessions runs in the foreground of its
	// terminal, by name, in one read of the processes and asking no session: the
	// first on the way down from its shells that is no shell, whose own children
	// aren't told. It is one alone, or several that nothing tells apart, as the
	// programs of a pipeline are, or a script's and a helper it started beside it.
	// A session with nothing there but its shell is left out. It fails when no
	// process can be read.
	Foreground(sessions []Session) (map[string][]Process, error)
	// ReachEnv is what another process needs in its environment, as NAME=value
	// entries, to reach the sessions this backend reaches.
	ReachEnv() []string
	// WorkDir is the directory the session's work runs in. For a session made in
	// the last few seconds, whose login shell may still be starting, that is its
	// Dir, with no process read. Otherwise, or when such a session records none,
	// it is that of the process the session runs, or, while that process is a
	// shell with one live child on the way to the foreground of the session's
	// terminal (in its foreground group, or an ancestor of a process there, as a
	// shell nested in another's job is), of the process reached by following each
	// such child down, as a command under Portal's wrappers or a shell's
	// foreground job runs. When that is the session's Dir under another spelling,
	// it is Dir's spelling. Where no process can be read it is the session's Dir,
	// "" with no error when the session records none. It fails as Session does.
	WorkDir(ctx context.Context, name string) (string, error)
	// FindWork is where each of works runs and what has its terminal, in one read
	// of the processes for them all, and asking no session.
	//
	// The directory is its Program's own, or else as WorkDir finds the session's,
	// and is spelled as WorkDir spells one. A session made in the last few seconds
	// is where its Dir says, whatever its Program, and one that records none is
	// left out, where WorkDir looks it up: a caller of FindWork keeps the
	// directory it has for one left out. A directory that can't be read is left
	// out too, rather than given as the session's Dir.
	//
	// What has the terminal is the outermost program there, whatever the work's
	// Program, the first started of several beside each other. A shell running a
	// script is one, by its file's name; one given a command is what that runs, and
	// itself where that is nothing. With no program it is a shell at its prompt. It
	// is not known where the program names nothing, or isn't this user's to read. A
	// session made in the last few seconds is left out, whose login shell may still
	// be starting, and so is one whose processes are ending or can't be read.
	//
	// It fails when no process can be read.
	FindWork(ctx context.Context, works []Work) (Found, error)
	// Jobs is what each of sessions, as last read, runs now that ending it would end,
	// in turn, in one read of the processes for them all and asking no session. Unlike
	// FindWork it leaves out no session for being new. None of it is what a shell
	// starts as it starts itself, what Portal has a session wait under, or the Portal
	// that asks, typed at the session's prompt. Portal's picker is a program like any
	// other. A session whose own process has gone is Untold, as is whatever can't be
	// read. It fails when no process can be read.
	Jobs(ctx context.Context, sessions ...Session) ([]foreground.Jobs, error)
	// ReportDir tells the session that it works in dir, as a shell's prompt
	// does, so every client attached to it, and every one that attaches
	// later, is told too, and Session reports dir as its Dir when it fits
	// the backend's record. It tells the session every time, whatever its
	// Dir: a Dir set as the session was made is no proof that an attach is
	// told it. It refuses a dir that is not absolute, and otherwise fails as
	// Session does; on ErrTimeout the report may still land later.
	ReportDir(ctx context.Context, name, dir string) error
	// Kill ends the session. On ErrTimeout the kill may still land later, but
	// for an error that is ErrKillUnsent too.
	Kill(ctx context.Context, name string) error
	// Detach detaches every client of the session. On ErrTimeout the detach
	// may still land later.
	Detach(ctx context.Context, name string) error
	// History returns the session's screen with up to rows lines of the
	// scrollback above it, all of it when rows is 0, with colours, as
	// terminal escape sequences, verbatim. A live session always has a
	// screen, so the result is never empty: an answer without one is
	// ErrHistoryUnavailable.
	History(ctx context.Context, name string, rows int) ([]byte, error)
	// Current returns the session this process runs inside, "" outside one.
	Current() string
	// ValidateName refuses a name Create refuses, wrapping ErrInvalidName.
	// The backend can hold sessions made elsewhere under names Create
	// refuses, and every call on a session List reports accepts its name,
	// but AttachCommand refuses one the backend's own attach would misread.
	ValidateName(name string) error
	// CommandBegins reports whether shown, a command as Session.Command
	// reports it, can be that of a session Create made running start followed
	// by further arguments or none, so a caller can tell a session running a
	// command it began from one running anything else.
	CommandBegins(shown string, start []string) bool
}
