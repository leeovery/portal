package agents

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/proctable"
	"github.com/leeovery/portal/internal/programstatus"
	"github.com/leeovery/portal/internal/state"
)

const (
	fileName      = "agents.json"
	schemaVersion = 1
)

// Path is the states file in the state directory dir. The daemon alone writes
// it.
func Path(dir string) string { return filepath.Join(dir, fileName) }

// MaxTogether is how many programs that had the terminal together a Record
// names. Of more, nothing can tell which of them reports.
const MaxTogether = 16

// Record is what a session's agent last said it was doing, as the daemon heard
// it. Only a Judge says what of it still holds.
type Record struct {
	// Created and PID are the session's creation, which tells it from another
	// made since under its name.
	Created time.Time `json:"created"`
	PID     int       `json:"pid"`
	// Program is the process that reports, zero when none can be told, and Others
	// those that had the terminal with it, any of which may be the one: the rest
	// of a pipeline, say, or a script's helper.
	Program backend.Process   `json:"program,omitzero"`
	Others  []backend.Process `json:"others,omitempty"`
	// Crowd is, of more than MaxTogether, none of them named, the process group
	// that had the terminal.
	Crowd int                   `json:"crowd,omitzero"`
	Said  programstatus.Records `json:"records"`
	// Untraced is when the reports whose program is yet to be looked for began,
	// zero with none. None of them is known to be Program's.
	Untraced time.Time `json:"untraced,omitzero"`
	// Behind is what each earlier program that still ran as another reported in
	// its place, as one suspended does, last said, the latest first. It stands
	// again once that has the terminal again.
	Behind []Record `json:"behind,omitempty"`
}

// Programs is every process that may be the one that reports, none when none can
// be told.
func (r Record) Programs() []backend.Process {
	if r.Program.PID <= 0 {
		return nil
	}
	return append([]backend.Process{r.Program}, r.Others...)
}

// standing is what is known of the program that said one thing.
type standing uint8

const (
	// gone is one that has gone, or that nobody can name.
	gone standing = iota
	running
	// untold is one yet to be looked for, one whose process can't be read, and one
	// of a crowd.
	untold
)

// of is the standing of the program that said said, program being Program's own.
// It is the one judgement of which records count, for Doing and Work alike. What
// Program said and a report not yet traced has said since is Program's while it
// may run.
func (r Record) of(said programstatus.Record, program standing) standing {
	traced := r.Untraced.IsZero()
	switch {
	case program != gone && !said.Left && (traced || said.Since.Before(r.Untraced)):
		return program
	case !traced && !said.At.Before(r.Untraced):
		return untold
	}
	return gone
}

// Records is each session's Record, by name.
type Records map[string]Record

// Of is name's record, false for a session with none of its own creation,
// created at created and running pid.
func (r Records) Of(name string, created time.Time, pid int) (Record, bool) {
	held, ok := r[name]
	if !ok || created.IsZero() || !held.Created.Equal(created) || held.PID != pid {
		return Record{}, false
	}
	return held, true
}

// Reporter is the program that reports for the session name, created at created
// and running pid, where it is among there, those with the session's terminal:
// the last to report that is, and zero with none.
func (r Records) Reporter(name string, created time.Time, pid int, there []backend.Process) foreground.Process {
	held, ok := r.Of(name, created, pid)
	if !ok {
		return foreground.Process{}
	}
	for _, reported := range append([]Record{held}, held.Behind...) {
		for _, program := range reported.Programs() {
			if slices.ContainsFunc(there, program.Same) {
				return foreground.ProcessOf(program.PID, program.Started)
			}
		}
	}
	return foreground.Process{}
}

type states struct {
	Version  int     `json:"version"`
	Sessions Records `json:"sessions"`
}

// Write replaces the states file in dir. Only its owner reads it.
func Write(dir string, records Records) error {
	data, err := json.Marshal(states{Version: schemaVersion, Sessions: records})
	if err != nil {
		return err
	}
	return fileutil.AtomicWrite0600(Path(dir), data)
}

// Load reads the states file in dir: no records and no error when there is
// none, and an error for one of another version or that doesn't read as one.
func Load(dir string) (Records, error) {
	data, err := os.ReadFile(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read what the agents are doing: %w", err)
	}
	var file states
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("read what the agents are doing in %s: %w", Path(dir), err)
	}
	if file.Version != schemaVersion {
		return nil, fmt.Errorf("read what the agents are doing in %s: version %d, want %d", Path(dir), file.Version, schemaVersion)
	}
	return file.Sessions, nil
}

// Judge says what each session's agent is doing in the state directory dir.
type Judge struct {
	dir       string
	Processes Processes
}

// Processes reads the processes running now, as proctable's functions of the
// same names do.
type Processes struct {
	Read     func(pid int) (proctable.Process, error)
	ReadArgs func(pid int) (proctable.Args, error)
	List     func() ([]proctable.Process, error)
}

// Running is the kernel's own Processes.
func Running() Processes {
	return Processes{Read: proctable.Read, ReadArgs: proctable.ReadArgs, List: proctable.List}
}

// In judges by the state directory dir and the processes running now.
func In(dir string) Judge { return Judge{dir: dir, Processes: Running()} }

// Reading is the processes as one reading of the sessions, or one trace of what
// they reported, judges by them. Each is read once at most, and they are listed
// once at most, only where a process read alone can't say. It is not safe for
// concurrent use.
type Reading struct {
	read  func(pid int) (proctable.Process, error)
	args  func(pid int) (proctable.Args, error)
	table func() (proctable.Table, error)
}

// Reading begins one.
func (procs Processes) Reading() *Reading {
	return &Reading{read: onceEach(procs.Read), args: onceEach(procs.ReadArgs), table: sync.OnceValues(func() (proctable.Table, error) {
		listed, err := procs.List()
		return proctable.TableOf(listed), err
	})}
}

// onceEach is read, asking for each pid the first time alone.
func onceEach[T any](read func(pid int) (T, error)) func(pid int) (T, error) {
	type answer struct {
		value T
		err   error
	}
	answers := map[int]answer{}
	return func(pid int) (T, error) {
		a, asked := answers[pid]
		if !asked {
			a.value, a.err = read(pid)
			answers[pid] = a
		}
		return a.value, a.err
	}
}

// Read reads the states file, to judge each session by. What can't be read
// shows no agent anywhere.
func (j Judge) Read() (Sessions, error) {
	records, err := Load(j.dir)
	return Sessions{dir: j.dir, now: j.Processes.Reading(), records: records, read: err == nil}, err
}

// Sessions is the states file as it was read. The zero Sessions, as one that
// couldn't be read, shows no agent anywhere, and can tell of no work.
type Sessions struct {
	dir     string
	now     *Reading
	records Records
	read    bool
}

// Doing judges the session name, created at created and running pid, as it
// stands now: by the program that has its terminal, or with none that reports
// there, by the last to report that anything still counts of. What is said
// counts while the program known to have reported it runs, since one that is
// killed says nothing more, and how work ended, done or in an error, until
// somebody looks at the session as well. A finish is idle from the look. Of what
// counts, one blocked anywhere asks, since it waits on the user whatever goes on
// around it; then the root record, the program's own, speaks for its parts; and
// with none, what presses the most.
func (s Sessions) Doing(name string, created time.Time, pid int) Doing {
	held, ok := s.records.Of(name, created, pid)
	if !ok {
		return Doing{}
	}
	var there, behind Doing
	for _, v := range s.now.voices(held) {
		doing := s.judged(name, v.Record, func(said programstatus.Record) bool { return v.of(said, v.standing) == running })
		if v.foreground {
			there = cmp.Or(there, doing)
		} else {
			behind = cmp.Or(behind, doing)
		}
	}
	return cmp.Or(there, behind)
}

// Last is Doing with every report's program taken as running: what the agent
// was last known to be doing, all that can be said once it has gone or its
// session has ended.
func (s Sessions) Last(name string, created time.Time, pid int) Doing {
	return s.last(name, created, pid, func(Record) bool { return true })
}

// last is Last with only the programs whose Record stands taken as running.
func (s Sessions) last(name string, created time.Time, pid int, stands func(Record) bool) Doing {
	held, ok := s.records.Of(name, created, pid)
	if !ok {
		return Doing{}
	}
	last := s.judged(name, held, func(programstatus.Record) bool { return stands(held) })
	for _, behind := range held.Behind {
		// How its work ended went to the one that took its place.
		if stands(behind) {
			last = cmp.Or(last, s.judged(name, behind, func(programstatus.Record) bool { return true }))
		}
	}
	return last
}

// Shows is what a live session shows as: Doing, or with no agent heard what has
// its terminal, has being what was last found there. With Showed it is the one
// rule of that, for every surface.
func (s Sessions) Shows(name string, created time.Time, pid int, has foreground.State) Doing {
	doing := s.Doing(name, created, pid)
	if doing.Mark != Shell {
		return doing
	}
	return doing.over(s.Still(pid, has))
}

// Showed is what a session showed as until it ended: what its agent was last
// known to be doing, as Last has it, or with none has, what had settled at its
// terminal, the program there having ended with it. A prompt there, or a program
// that neither reported nor had the one that did beside it, is later than what
// the agent said, all but how its work ended.
func (s Sessions) Showed(name string, created time.Time, pid int, has foreground.State) Doing {
	return s.last(name, created, pid, func(r Record) bool {
		return has == foreground.State{} || slices.ContainsFunc(r.Programs(), func(p backend.Process) bool {
			reported := foreground.ProcessOf(p.PID, p.Started)
			return reported == has.Process() || reported == has.Reporter
		})
	}).over(has)
}

// Still is has, what was last found with the terminal of a live session running
// pid, as it holds now: a shell once the program there has gone, or runs on
// without the terminal, and the session's own shell has it back at its prompt.
// Until then something else runs there, as a script's or a loop's next command
// does, or a shell started in the session is at its prompt, which the next look
// at the session is to tell. It reads those two
// processes at most, and what can't be read changes nothing.
func (s Sessions) Still(pid int, has foreground.State) foreground.State {
	if s.now == nil || has.Program == "" {
		return has
	}
	named, of := s.now.process(backend.Process(has.Process()))
	switch {
	case of == untold:
		return has
	case of == running && atTerminal(named):
		return s.now.promptOr(named, has)
	}
	own, err := s.now.read(pid)
	switch {
	case err == nil && !own.Gone && atTerminal(own):
		return s.now.promptOr(own, has)
	case of == gone && (own.Gone || errors.Is(err, proctable.ErrGone)):
		return foreground.AtPrompt()
	}
	return has
}

// promptOr is a prompt where p, which has the terminal, is a shell at one, and
// has where it is anything else, a script or a shell given a command among them.
func (now *Reading) promptOr(p proctable.Process, has foreground.State) foreground.State {
	if !p.Shell() {
		return has
	}
	args, err := now.args(p.PID)
	if role, _ := foreground.Shell(p.Command, args.Argv); err != nil || role != foreground.Prompt {
		return has
	}
	return foreground.AtPrompt()
}

// atTerminal reports whether p is itself in the foreground of its terminal.
func atTerminal(p proctable.Process) bool { return p.Terminal && p.Group == p.ForegroundGroup }

// judged is what held says the agent of the session name does, stands telling
// whether the program that reported a record is there still.
func (s Sessions) judged(name string, held Record, stands func(programstatus.Record) bool) Doing {
	// A look that can't be read is none.
	looked, _ := state.LookedAt(s.dir, name)
	var blocked, root, parts Doing
	for _, said := range held.Said {
		doing := Doing{Mark: marks[said.State], Since: said.Since}
		seen := !looked.Before(said.Since)
		if doing.Mark == Finished && seen {
			doing = Doing{Mark: Idle, Since: looked}
		}
		switch {
		case !stands(said) && (seen || !said.State.Ended()):
		case said.State == programstatus.Blocked:
			blocked = blocked.or(doing)
		case said.ID == "" && !said.Left:
			root = doing
		default:
			parts = parts.or(doing)
		}
	}
	return cmp.Or(blocked, root, parts)
}

// Work is what ending the session name, created at created and running pid, would
// cut short, runs being what it runs now. An agent's word comes first: a record
// that says it works, the root's or a part's, of the program with the terminal or
// of one suspended, whatever else the session's agent is at. Then comes any program
// that runs there but an agent that has said it is at rest: idle, finished, asking or
// stopped by an error. Nothing can tell of a session of no known creation, of
// one made again since under its name, of work said by a program that is yet to be
// looked for, can't be read, or is one of a crowd, or of one program alone that runs
// on in the background, whatever it said last: what it says there may have been
// nobody's.
func (s Sessions) Work(name string, created time.Time, pid int, runs foreground.Jobs) Work {
	if !s.read || created.IsZero() || pid <= 0 {
		return WorkUntold
	}
	held, ok := s.records.Of(name, created, pid)
	if !ok && s.records[name].Created.After(created) {
		return WorkUntold
	}
	var voices []voice
	if ok {
		voices = s.now.voices(held)
	}
	said := s.now.saidOfWork(voices)
	if said == AtWork {
		return AtWork
	}
	if beside, found := besideAgents(voices, runs); found {
		return beside
	}
	return said
}

// saidOfWork is Work by what voices said alone.
func (now *Reading) saidOfWork(voices []voice) Work {
	work := NotAtWork
	for _, v := range voices {
		if now.background(v.Record) {
			work = WorkUntold
		}
		for _, said := range v.Said {
			if said.State != programstatus.Working {
				continue
			}
			switch v.of(said, v.standing) {
			case running:
				return AtWork
			case untold:
				work = WorkUntold
			}
		}
	}
	return work
}

// besideAgents is the first of what runs that is no agent voices speak for, or
// that something can't be told of, and false for nothing of either. An agent among
// several that had the terminal together speaks for none of them, since any of them
// may be the one that did.
func besideAgents(voices []voice, runs foreground.Jobs) (Work, bool) {
	spokenFor := func(job foreground.Job) bool {
		return slices.ContainsFunc(voices, func(v voice) bool {
			return v.speaks() && len(v.Others) == 0 && v.Program.Same(backend.Process{PID: job.PID, Started: job.Started})
		})
	}
	for _, job := range runs.There {
		if !spokenFor(job) {
			return Runs(job), true
		}
	}
	return RunsUntold, runs.Untold
}

// voice is what one program said, with how that program stands now.
type voice struct {
	Record
	standing standing
	// foreground reports whether it has its session's terminal.
	foreground bool
}

// speaks reports whether v's program, running still, has said what it is at.
func (v voice) speaks() bool {
	return slices.ContainsFunc(v.Said, func(said programstatus.Record) bool { return v.of(said, v.standing) == running })
}

// voices is what each program held knows of said, the last to report first. How
// the work of one behind it ended went to the one that took its place, so with
// its program gone there is nothing of it.
func (now *Reading) voices(held Record) []voice {
	last := voice{Record: held, standing: now.standingOf(held)}
	// With none behind it, nothing hangs on where it is.
	last.foreground = len(held.Behind) > 0 && now.foreground(held)
	voices := []voice{last}
	for _, behind := range held.Behind {
		v := voice{Record: behind, standing: now.standingOf(behind)}
		if v.standing == gone {
			continue
		}
		if v.foreground = now.foreground(behind); v.foreground {
			// As the daemon has it once it hears from this one again.
			v.Said = held.Said.Ending()
			v.Said.Resume(behind.Said)
		}
		voices = append(voices, v)
	}
	return voices
}

// MayRun reports whether the program that reports r may run still.
func (now *Reading) MayRun(r Record) bool { return now.standingOf(r) != gone }

// MaySpeak reports whether the program that reports r may have made a report
// heard with no program on the terminal: it runs, and isn't stopped, since one
// that is says nothing.
func (now *Reading) MaySpeak(r Record) bool {
	return now.standingOf(r) == running && !slices.ContainsFunc(now.running(r), func(p proctable.Process) bool { return p.Stopped })
}

// standingOf is how the program that reports r stands. One of several stands
// while any of them has the terminal, or is stopped, as they are when suspended.
// Running on without it, they are a job in the background, as a helper is that
// outlives its script, and the one that reported may well have gone.
func (now *Reading) standingOf(r Record) standing {
	switch {
	case r.Crowd != 0:
		return now.crowd(r.Crowd)
	case len(r.Others) == 0:
		_, of := now.program(r.Program)
		return of
	}
	unread := false
	for _, program := range r.Programs() {
		p, of := now.program(program)
		if of == running && p.Stopped {
			return running
		}
		unread = unread || of == untold
	}
	switch has, err := now.haveTerminal(now.running(r)); {
	case has:
		return running
	case unread || err != nil:
		return untold
	}
	return gone
}

// crowd is how one of the programs of the process group group stands: untold
// while any has the terminal or is stopped.
func (now *Reading) crowd(group int) standing {
	table, err := now.table()
	if err != nil {
		return untold
	}
	for _, p := range table {
		if p.Group == group && !p.Gone && !p.Shell() && p.Terminal && (p.Stopped || p.ForegroundGroup == group) {
			return untold
		}
	}
	return gone
}

// foreground reports whether a program that may be the one that reports r has
// its session's terminal, as far as can be told.
func (now *Reading) foreground(r Record) bool {
	has, _ := now.haveTerminal(now.running(r))
	return has
}

// background reports whether one program alone reports r and runs on without the
// terminal, as far as can be told. Suspended, it doesn't run on.
func (now *Reading) background(r Record) bool {
	if len(r.Others) > 0 {
		return false
	}
	p, of := now.program(r.Program)
	return of == running && !p.Stopped && !now.foreground(r)
}

// running is each program that may be the one that reports r and runs.
func (now *Reading) running(r Record) []proctable.Process {
	var there []proctable.Process
	for _, program := range r.Programs() {
		if p, of := now.program(program); of == running {
			there = append(there, p)
		}
	}
	return there
}

// haveTerminal reports whether any of programs, each running, has the terminal it
// is on. One in the foreground group itself has, and one stopped that isn't has
// not. Any other may be an ancestor of what is there, which is proctable's rule
// to say, by the listing's own word of where the terminal is.
func (now *Reading) haveTerminal(programs []proctable.Process) (bool, error) {
	if slices.ContainsFunc(programs, atTerminal) {
		return true, nil
	}
	runOn := slices.DeleteFunc(slices.Clone(programs), func(p proctable.Process) bool { return p.Stopped })
	if len(runOn) == 0 {
		return false, nil
	}
	table, err := now.table()
	return err == nil && slices.ContainsFunc(runOn, func(p proctable.Process) bool {
		listed := table[p.PID]
		return listed.Started.Equal(p.Started) && table.HavingTerminal(listed)[p.PID]
	}), err
}

// program is a program as it reads now, and how it stands: gone too once it has
// become a shell, as one that execs the user's shell on its way out does.
func (now *Reading) program(program backend.Process) (proctable.Process, standing) {
	p, of := now.process(program)
	if of == running && p.Shell() {
		return p, gone
	}
	return p, of
}

// process is a process as it reads now, and how it stands: running while it
// hasn't exited, and its pid isn't another's since.
func (now *Reading) process(process backend.Process) (proctable.Process, standing) {
	if process.PID <= 0 {
		return proctable.Process{}, gone
	}
	p, err := now.read(process.PID)
	switch {
	case errors.Is(err, proctable.ErrGone):
		return p, gone
	case err != nil:
		return p, untold
	case p.Gone || !process.Same(backend.Process{PID: p.PID, Started: p.Started}):
		return p, gone
	}
	return p, running
}
