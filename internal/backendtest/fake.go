// Package backendtest provides an in-memory backend.Backend for unit tests of
// Portal's commands and TUI. Test-only: production code must not import it.
package backendtest

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/foreground"
)

// Op names a Backend method, for error injection and the call log.
type Op string

const (
	OpList          Op = "List"
	OpSession       Op = "Session"
	OpExists        Op = "Exists"
	OpCreate        Op = "Create"
	OpAttachCommand Op = "AttachCommand"
	OpUnseenAttach  Op = "UnseenAttach"
	OpKill          Op = "Kill"
	OpDetach        Op = "Detach"
	OpHistory       Op = "History"
	OpLeaderEnv     Op = "LeaderEnv"
	OpAttachClients Op = "AttachClients"
	OpAttached      Op = "Attached"
	OpSockets       Op = "Sockets"
	OpListen        Op = "Listen"
	OpForeground    Op = "Foreground"
	OpWorkDir       Op = "WorkDir"
	OpFindWork      Op = "FindWork"
	OpJobs          Op = "Jobs"
	OpReportDir     Op = "ReportDir"
)

// AttachProgram is Argv[0] of every command AttachCommand and UnseenAttach
// return.
const AttachProgram = "backendtest-attach"

// Call is one recorded Backend call. Dir is set for Create and ReportDir
// only, Command and Env for Create only, Rows for History only.
type Call struct {
	Op      Op
	Name    string
	Dir     string
	Command []string
	Env     []string
	Rows    int
	// Keeps is what a Create through KeepingEnv was given, nil for any other.
	Keeps func(name string) bool
}

// Fake is an in-memory Backend that keeps the driver's contract, as Contract
// checks: names match exactly, except that Create refuses a name held under
// another case, as zmx on a case-insensitive filesystem does. Every session
// answers until StopAnswering. Create, Kill, Detach and ReportDir change the
// sessions it holds; Fail makes a method return an error before it changes
// anything, and a call with an ended context fails with its cause.
type Fake struct {
	// Now stamps Created on the sessions Create makes, to the whole second as
	// zmx records it, and tells how long ago a session was made; nil is
	// time.Now.
	Now func() time.Time
	// Validate replaces Create's name rule, zmx's own without the length
	// limit, which depends on a directory the Fake has none of. Per-session
	// calls keep zmx's lookup rules: they reach sessions made outside Portal,
	// under names Create's rule never saw.
	Validate func(name string) error

	mu       sync.Mutex
	sessions map[string]backend.Session
	// files is each session's socket file, and that of one whose daemon died,
	// and made how many there have been.
	files   map[string]backend.SocketFile
	made    uint64
	history map[string][]byte
	leaders map[string]backend.ClientEnv
	clients map[string][]backend.ClientProcess
	// attached is how many terminals are attached to each session.
	attached map[string]int
	programs map[string][]backend.Process
	// listening is each session's listeners, still connected.
	listening map[string][]*listening
	workDirs  map[string]string
	// foregrounds is what has each session's terminal, for one told.
	foregrounds map[string]foreground.State
	// jobs is what each session told of runs.
	jobs map[string]foreground.Jobs
	// nested are the sessions whose prompt is that of a shell started in one.
	nested map[string]bool
	// programDirs is the directory of each process FindWork may be asked of,
	// by pid.
	programDirs map[int]string
	reported    map[string][]string
	reach       []string
	current     string
	refusing    map[string]bool
	failures    map[Op]error
	calls       []Call
	lastPID     int
	// unsupported has every Create make a session speaking a protocol
	// Portal doesn't.
	unsupported bool
}

var _ backend.Backend = (*Fake)(nil)

// New returns a Fake holding sessions.
func New(sessions ...backend.Session) *Fake {
	f := &Fake{
		sessions:    map[string]backend.Session{},
		files:       map[string]backend.SocketFile{},
		history:     map[string][]byte{},
		leaders:     map[string]backend.ClientEnv{},
		clients:     map[string][]backend.ClientProcess{},
		attached:    map[string]int{},
		programs:    map[string][]backend.Process{},
		listening:   map[string][]*listening{},
		workDirs:    map[string]string{},
		foregrounds: map[string]foreground.State{},
		jobs:        map[string]foreground.Jobs{},
		nested:      map[string]bool{},
		programDirs: map[int]string{},
		reported:    map[string][]string{},
		refusing:    map[string]bool{},
		failures:    map[Op]error{},
		lastPID:     1000,
	}
	for _, s := range sessions {
		f.Add(s)
	}
	return f
}

// Add puts s in the Fake as a session that answers, whatever its Answered
// says, replacing any session of the same name: one of another creation as zmx
// does when a socket is taken from a daemon that lives on, whose listeners stay
// connected to it and hear nothing more. It panics on a name no zmx session can
// have, which the driver could never report.
func (f *Fake) Add(s backend.Session) {
	if err := zmx.CheckLookup(s.Name); err != nil {
		panic(fmt.Sprintf("backendtest: Add(%q): %v", s.Name, err))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s.Answered = true
	if held, ok := f.sessions[s.Name]; !ok || held.PID != s.PID || !held.Created.Equal(s.Created) {
		f.bind(s.Name)
		delete(f.listening, s.Name)
	}
	f.sessions[s.Name] = s
	delete(f.refusing, s.Name)
}

// bind gives name a socket file of its own. The caller holds mu.
func (f *Fake) bind(name string) {
	f.made++
	f.files[name] = backend.SocketFile{Device: 1, Inode: f.made}
}

// StopAnswering makes a held session stop answering, as a stopped, wedged,
// busy or hanging-up daemon does: List reports only its name, every call
// naming it fails with ErrTimeout, and Create refuses its name. It panics on
// a name the Fake does not hold.
func (f *Fake) StopAnswering(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[name]
	if !ok {
		panic(fmt.Sprintf("backendtest: StopAnswering(%q): no such session", name))
	}
	s.Answered = false
	f.sessions[name] = s
}

// TurnAway makes a held session stop answering, as StopAnswering does, by
// turning every connection away, as a daemon with a full listen backlog does:
// a Kill of it is never sent.
func (f *Fake) TurnAway(name string) {
	f.StopAnswering(name)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusing[name] = true
}

// SpeakOtherProtocol makes every later Create make its session speaking a
// protocol Portal doesn't, as a zmx of another protocol first on PATH does:
// Create ends that session and refuses it with ErrUnsupportedProtocol,
// holding nothing.
func (f *Fake) SpeakOtherProtocol() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unsupported = true
}

// Crash drops a held session as its daemon's death does, leaving its socket
// file, which no session is behind. It panics on a name the Fake does not hold.
func (f *Fake) Crash(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.sessions[name]; !ok {
		panic(fmt.Sprintf("backendtest: Crash(%q): no such session", name))
	}
	left := f.files[name]
	f.hangUp(name, errDropped)
	f.forget(name)
	f.files[name] = left
}

// Remove drops a session as if it ended outside Portal.
func (f *Fake) Remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forget(name)
}

// Held returns the named session as the Fake holds it, without recording a
// call.
func (f *Fake) Held(name string) (backend.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[name]
	return s, ok
}

// Fail makes every later call of op return err; a nil err clears it.
func (f *Fake) Fail(op Op, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.failures, op)
		return
	}
	f.failures[op] = err
}

// SetCurrent sets the session Current reports.
func (f *Fake) SetCurrent(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = name
}

// SetHistory sets what History returns for a session.
func (f *Fake) SetHistory(name string, vt []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history[name] = slices.Clone(vt)
}

// SetLeaderEnv sets what LeaderEnv returns for a session: the tracked
// environment of the client leading it, none for no client leading.
func (f *Fake) SetLeaderEnv(name string, env backend.ClientEnv) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.leaders[name] = slices.Clone(env)
}

// SetAttached sets how many terminals are attached to a session, as Attached
// counts them. A session SetLeaderEnv gave a leader has one at least.
func (f *Fake) SetAttached(name string, terminals int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attached[name] = terminals
}

// SetForeground sets the programs a session runs in the foreground of its
// terminal, none for its shell alone.
func (f *Fake) SetForeground(name string, programs ...backend.Process) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programs[name] = programs
}

// SetAttachClients sets what AttachClients returns for a session: the
// processes started as its clients, whether still attached or not.
func (f *Fake) SetAttachClients(name string, clients []backend.ClientProcess) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clients[name] = slices.Clone(clients)
}

// SetWorkDir sets the directory WorkDir finds the session's work running
// in, as the driver finds it from the session's processes.
func (f *Fake) SetWorkDir(name, dir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.workDirs[name] = dir
}

// SetProgramDir sets the directory the process pid runs in, which FindWork
// reads for a session whose work it does.
func (f *Fake) SetProgramDir(pid int, dir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programDirs[pid] = dir
}

// SetHasTerminal sets what FindWork finds with the session's terminal, a prompt
// being its own shell's.
func (f *Fake) SetHasTerminal(name string, has foreground.State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.foregrounds[name] = has
	delete(f.nested, name)
}

// SetNestedPrompt has FindWork find the session's terminal at the prompt of a
// shell started in it.
func (f *Fake) SetNestedPrompt(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.foregrounds[name], f.nested[name] = foreground.AtPrompt(), true
}

// SetJobs sets what a session runs that ending it would end, nothing until then.
func (f *Fake) SetJobs(name string, jobs foreground.Jobs) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs[name] = jobs
}

// Reported returns each directory ReportDir told the session, in order.
func (f *Fake) Reported(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reported[name])
}

// SetReachEnv sets what ReachEnv returns.
func (f *Fake) SetReachEnv(env []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reach = slices.Clone(env)
}

// Calls returns every recorded call in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// CallsTo returns the recorded calls of one op in order.
func (f *Fake) CallsTo(op Op) []Call {
	var out []Call
	for _, c := range f.Calls() {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

// List, as the driver's, has nothing to cut short when it holds no session,
// so it lists none even once its context has ended.
func (f *Fake) List(ctx context.Context) ([]backend.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpList}); err != nil {
		return nil, err
	}
	if len(f.sessions) > 0 && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	sessions := make([]backend.Session, 0, len(f.sessions))
	for _, name := range slices.Sorted(maps.Keys(f.sessions)) {
		s := f.sessions[name]
		if !s.Answered {
			s = backend.Session{Name: name}
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}

// Exists reports a name no session can have as not held, as the driver does.
// Exists, as every call here, settles what needs no session before the
// context: a name not held is false even once the context has ended.
func (f *Fake) Exists(ctx context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpExists, Name: name}); err != nil {
		return false, err
	}
	s, ok := f.sessions[name]
	switch {
	case !ok:
		return false, nil
	case ctx.Err() != nil:
		return false, context.Cause(ctx)
	case !s.Answered:
		return false, notAnswering(OpExists, name)
	}
	return true, nil
}

// Create reports the session as zmx does: its Dir with symlinks resolved, as
// the session's own working directory reads, and its Command rendered by
// zmx.DisplayCommand.
func (f *Fake) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	return f.create(ctx, Call{Name: name, Dir: dir, Command: slices.Clone(command), Env: slices.Clone(env)})
}

// keepingEnv is a Fake whose Create calls record what they keep.
type keepingEnv struct {
	*Fake
	keeps func(name string) bool
}

func (f *Fake) KeepingEnv(keep func(name string) bool) backend.Backend { return keepingEnv{f, keep} }

func (k keepingEnv) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	return k.create(ctx, Call{Name: name, Dir: dir, Command: slices.Clone(command), Env: slices.Clone(env), Keeps: k.keeps})
}

func (f *Fake) create(ctx context.Context, call Call) (backend.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call.Op = OpCreate
	name, dir, command := call.Name, call.Dir, call.Command
	if err := f.record(call); err != nil {
		return backend.Session{}, err
	}
	if err := f.validate(name); err != nil {
		return backend.Session{}, err
	}
	if ctx.Err() != nil {
		return backend.Session{}, context.Cause(ctx)
	}
	if held, ok := f.heldUnder(name); ok {
		return backend.Session{}, &backend.SessionExistsError{Name: name, Held: held}
	}
	if f.unsupported {
		return backend.Session{}, fmt.Errorf("create session %q: it speaks a protocol Portal doesn't: %w; it was ended", name, backend.ErrUnsupportedProtocol)
	}
	f.lastPID++
	s := backend.Session{
		Name:     name,
		Answered: true,
		Dir:      resolved(dir),
		PID:      f.lastPID,
		Created:  f.now().Truncate(time.Second),
		Command:  zmx.DisplayCommand(command),
	}
	f.sessions[name] = s
	f.bind(name)
	return s, nil
}

// AttachCommand switches, as the driver's does, when the current session is
// one the Fake holds that answers, and fails when it holds one that doesn't.
func (f *Fake) AttachCommand(ctx context.Context, name string) (backend.Command, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpAttachCommand, Name: name}, zmx.CheckAttach); err != nil {
		return backend.Command{}, err
	}
	current, held := f.sessions[f.current]
	if held && !current.Answered {
		return backend.Command{}, fmt.Errorf("attach session %q: session %s, which this runs in, is not answering; nothing was opened", name, f.current)
	}
	return backend.Command{Argv: []string{AttachProgram, name}, Switches: held}, nil
}

// UnseenAttach refuses the current session, as the driver's does.
func (f *Fake) UnseenAttach(ctx context.Context, name string) (backend.Command, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpUnseenAttach, Name: name}, zmx.CheckAttach); err != nil {
		return backend.Command{}, err
	}
	if name == f.current {
		return backend.Command{}, fmt.Errorf("attach session %q unseen: this runs in it", name)
	}
	return backend.Command{Argv: []string{AttachProgram, name}}, nil
}

// Session returns the session as List lists it.
func (f *Fake) Session(ctx context.Context, name string) (backend.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpSession, Name: name}, zmx.CheckLookup); err != nil {
		return backend.Session{}, err
	}
	return f.sessions[name], nil
}

// Kill never sends itself to a session that turns connections away, nor once
// its context has ended.
func (f *Fake) Kill(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpKill, Name: name}, zmx.CheckLookup); err != nil {
		if _, held := f.sessions[name]; held && (f.refusing[name] || ctx.Err() != nil) {
			return fmt.Errorf("%w: %w", backend.ErrKillUnsent, err)
		}
		return err
	}
	f.forget(name)
	return nil
}

// Detach leaves the session with no client, a listener's connection included,
// and so none leading it. The processes SetAttachClients gave it stay, as a zmx
// attach takes a moment to exit once detached.
func (f *Fake) Detach(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpDetach, Name: name}, zmx.CheckLookup); err != nil {
		return err
	}
	delete(f.attached, name)
	delete(f.leaders, name)
	f.hangUp(name, errDropped)
	return nil
}

// History returns what SetHistory gave the session, whatever rows asks for;
// a session given none, or an empty one, is ErrHistoryUnavailable, as the
// driver never returns an empty history.
func (f *Fake) History(ctx context.Context, name string, rows int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpHistory, Name: name, Rows: rows}, zmx.CheckLookup); err != nil {
		return nil, err
	}
	vt := f.history[name]
	if len(vt) == 0 {
		return nil, fmt.Errorf("history %q: %w", name, backend.ErrHistoryUnavailable)
	}
	return slices.Clone(vt), nil
}

// Track sets name to value in the command's environment. The Fake runs no
// client, so tracks nothing: SetLeaderEnv says who leads.
func (f *Fake) Track(command backend.Command, name, value string) backend.Command {
	command.Env = append(slices.DeleteFunc(slices.Clone(command.Env), func(kv string) bool {
		return strings.HasPrefix(kv, name+"=")
	}), name+"="+value)
	return command
}

// LeaderEnv returns what SetLeaderEnv gave the session, none when it gave
// nothing.
func (f *Fake) LeaderEnv(ctx context.Context, name string) (backend.ClientEnv, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpLeaderEnv, Name: name}, zmx.CheckLookup); err != nil {
		return nil, err
	}
	return slices.Clone(f.leaders[name]), nil
}

// AttachClients returns what SetAttachClients gave the session, none when it
// gave nothing. As the driver's process-table search does, it asks no
// session, so it finds none for a session the Fake doesn't hold.
func (f *Fake) AttachClients(name string) ([]backend.ClientProcess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpAttachClients, Name: name}); err != nil {
		return nil, err
	}
	return slices.Clone(f.clients[name]), nil
}

// Attached returns what SetAttached gave the sessions the Fake holds, one for a
// session SetLeaderEnv alone gave a client. It asks no session, as the driver's
// search of the processes asks none.
func (f *Fake) Attached() (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpAttached}); err != nil {
		return nil, err
	}
	attached := map[string]int{}
	for name := range f.sessions {
		terminals := f.attached[name]
		if len(f.leaders[name]) > 0 {
			terminals = max(terminals, 1)
		}
		if terminals > 0 {
			attached[name] = terminals
		}
	}
	return attached, nil
}

// Sockets is the file of every session the Fake holds, and of each that Crash
// dropped.
func (f *Fake) Sockets() (map[string]backend.SocketFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpSockets}); err != nil {
		return nil, err
	}
	return maps.Clone(f.files), nil
}

// Foreground returns what SetForeground gave each session.
func (f *Fake) Foreground(sessions []backend.Session) (map[string][]backend.Process, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpForeground}); err != nil {
		return nil, err
	}
	programs := map[string][]backend.Process{}
	for _, s := range sessions {
		if p := f.programs[s.Name]; len(p) > 0 {
			programs[s.Name] = slices.Clone(p)
		}
	}
	return programs, nil
}

// Jobs returns what SetJobs gave the session, or that nothing says for one the
// Fake doesn't hold.
func (f *Fake) Jobs(_ context.Context, s backend.Session) (foreground.Jobs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpJobs, Name: s.Name}); err != nil {
		return foreground.Jobs{}, err
	}
	if held, ok := f.sessions[s.Name]; !ok || held.PID != s.PID {
		return foreground.Jobs{Untold: true}, nil
	}
	return f.jobs[s.Name], nil
}

// WorkDir returns the Dir of a session just made that has one, as the driver
// judges one (zmx.JustMade). Of any other it returns what SetWorkDir gave it,
// as its Dir spells it when that is the same directory, as the driver does
// (zmx.PreferRecorded); its Dir when SetWorkDir gave nothing.
func (f *Fake) WorkDir(ctx context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.beginHeld(ctx, Call{Op: OpWorkDir, Name: name}, zmx.CheckLookup); err != nil {
		return "", err
	}
	return f.workDir(ctx, f.sessions[name]), nil
}

// FindWork returns what SetHasTerminal and SetForeground gave each of works, but
// for a session just made, and a directory for each, leaving out one with none:
//   - the Dir of a session just made;
//   - of any other whose Program is known, what SetProgramDir gave that, as
//     the session's Dir spells it when that is the same directory;
//   - of any other the Fake holds, answering, what WorkDir returns.
//
// It records one call, naming no session.
func (f *Fake) FindWork(ctx context.Context, works []backend.Work) (backend.Found, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(Call{Op: OpFindWork}); err != nil {
		return backend.Found{}, err
	}
	found := backend.Found{Dirs: map[string]string{}, Foregrounds: map[string]foreground.State{}, OwnPrompts: map[string]bool{}, Programs: map[string][]backend.Process{}}
	for _, w := range works {
		var dir string
		held, ok := f.sessions[w.Session.Name]
		switch {
		case zmx.JustMade(w.Session, f.now()):
			dir = w.Session.Dir
		case w.Program > 0:
			if own := f.programDirs[w.Program]; own != "" {
				dir = zmx.PreferRecorded(ctx, w.Session.Dir, own)
			}
		case ok && held.Answered:
			dir = f.workDir(ctx, held)
		}
		if dir != "" {
			found.Dirs[w.Session.Name] = dir
		}
		if zmx.JustMade(w.Session, f.now()) {
			continue
		}
		if has, told := f.foregrounds[w.Session.Name]; told {
			found.Foregrounds[w.Session.Name] = has
			if has.Prompt && !f.nested[w.Session.Name] {
				found.OwnPrompts[w.Session.Name] = true
			}
		}
		if programs := f.programs[w.Session.Name]; len(programs) > 0 {
			found.Programs[w.Session.Name] = slices.Clone(programs)
		}
	}
	return found, nil
}

// workDir is the directory the work of the session held runs in. The caller
// holds mu.
func (f *Fake) workDir(ctx context.Context, held backend.Session) string {
	dir, set := f.workDirs[held.Name]
	if !set || held.Dir != "" && zmx.JustMade(held, f.now()) {
		return held.Dir
	}
	return zmx.PreferRecorded(ctx, held.Dir, dir)
}

// ReportDir records dir as the session's Dir, as zmx records the directory
// a session reports, and among what Reported returns, whatever Dir was: as
// the driver does, it tells the session every time.
func (f *Fake) ReportDir(ctx context.Context, name, dir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	check := func(name string) error {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("report the directory of session %q: %q is not absolute", name, dir)
		}
		return zmx.CheckLookup(name)
	}
	if err := f.beginHeld(ctx, Call{Op: OpReportDir, Name: name, Dir: dir}, check); err != nil {
		return err
	}
	s := f.sessions[name]
	s.Dir = dir
	f.sessions[name] = s
	f.reported[name] = append(f.reported[name], dir)
	return nil
}

// ReachEnv returns what SetReachEnv gave it, nothing until then.
func (f *Fake) ReachEnv() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reach)
}

func (f *Fake) Current() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

func (f *Fake) ValidateName(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validate(name)
}

// CommandBegins judges shown as the driver does.
func (f *Fake) CommandBegins(shown string, start []string) bool {
	return zmx.CommandBegins(shown, start)
}

// forget drops all the Fake keeps for a session that has ended. The caller
// holds mu.
func (f *Fake) forget(name string) {
	delete(f.sessions, name)
	delete(f.files, name)
	delete(f.history, name)
	delete(f.leaders, name)
	delete(f.clients, name)
	delete(f.attached, name)
	delete(f.programs, name)
	delete(f.workDirs, name)
	delete(f.reported, name)
	delete(f.refusing, name)
	f.hangUp(name, backend.ErrNoSuchSession)
}

// record records the call and returns the failure injected for its op. The
// caller holds mu.
func (f *Fake) record(c Call) error {
	f.calls = append(f.calls, c)
	return f.failures[c.Op]
}

// beginHeld begins a call on a session the Fake must hold, answering, under
// exactly the call's name, which check must accept. As the driver does, it
// settles the name and whether it is held before the context, which only a
// call that must reach the session needs. The caller holds mu.
func (f *Fake) beginHeld(ctx context.Context, c Call, check func(string) error) error {
	if err := f.record(c); err != nil {
		return err
	}
	if err := check(c.Name); err != nil {
		return err
	}
	s, ok := f.sessions[c.Name]
	switch {
	case !ok:
		if held, folded := f.heldUnder(c.Name); folded {
			return fmt.Errorf("%s session %q: %w", strings.ToLower(string(c.Op)), c.Name, &backend.HeldAsError{Held: held})
		}
		return fmt.Errorf("%s session %q: %w", strings.ToLower(string(c.Op)), c.Name, backend.ErrNoSuchSession)
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case !s.Answered:
		return notAnswering(c.Op, c.Name)
	}
	return nil
}

func notAnswering(op Op, name string) error {
	return fmt.Errorf("%s session %q: not answering: %w", strings.ToLower(string(op)), name, backend.ErrTimeout)
}

func (f *Fake) validate(name string) error {
	if f.Validate != nil {
		return f.Validate(name)
	}
	return zmx.CheckName(name)
}

// heldUnder finds the session name answers to, as zmx finds it on a
// case-insensitive filesystem: the exact name first. The caller holds mu.
func (f *Fake) heldUnder(name string) (string, bool) {
	if _, ok := f.sessions[name]; ok {
		return name, true
	}
	for _, held := range slices.Sorted(maps.Keys(f.sessions)) {
		if strings.EqualFold(held, name) {
			return held, true
		}
	}
	return "", false
}

// resolved is dir with its symlinks resolved where it exists, as a process
// working there reads it.
func resolved(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return filepath.Clean(dir)
}

func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}
