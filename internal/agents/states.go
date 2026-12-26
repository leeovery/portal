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
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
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
	Read func(pid int) (proctable.Process, error)
	List func() ([]proctable.Process, error)
}

// Running is the kernel's own Processes.
func Running() Processes { return Processes{Read: proctable.Read, List: proctable.List} }

// In judges by the state directory dir and the processes running now.
func In(dir string) Judge { return Judge{dir: dir, Processes: Running()} }

// Read reads the states file, to judge each session by. What can't be read
// shows no agent anywhere.
func (j Judge) Read() (Sessions, error) {
	records, err := Load(j.dir)
	return Sessions{judge: j, records: records, read: err == nil}, err
}

// Sessions is the states file as it was read. The zero Sessions, as one that
// couldn't be read, shows no agent anywhere, and can tell of no work.
type Sessions struct {
	judge   Judge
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
	for _, v := range s.judge.voices(held) {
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
	held, ok := s.records.Of(name, created, pid)
	if !ok {
		return Doing{}
	}
	var last Doing
	for _, r := range append([]Record{held}, held.Behind...) {
		last = cmp.Or(last, s.judged(name, r, func(programstatus.Record) bool { return true }))
	}
	return last
}

// judged is what held says the agent of the session name does, stands telling
// whether the program that reported a record is there still.
func (s Sessions) judged(name string, held Record, stands func(programstatus.Record) bool) Doing {
	// A look that can't be read is none.
	looked, _ := state.LookedAt(s.judge.dir, name)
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

// Work reports whether anything is at work in the session name, created at
// created and running pid: a record that says so, the root's or a part's, of the
// program with the terminal or of one suspended, whatever else the session's
// agent is at. Nothing can tell of a session of no known creation, of one made
// again since under its name, or of work said by a program that is yet to be
// looked for, can't be read, or is one of a crowd.
func (s Sessions) Work(name string, created time.Time, pid int) Work {
	if !s.read || created.IsZero() || pid <= 0 {
		return WorkUntold
	}
	held, ok := s.records.Of(name, created, pid)
	switch {
	case !ok && s.records[name].Created.After(created):
		return WorkUntold
	case !ok:
		return NotAtWork
	}
	work := NotAtWork
	for _, v := range s.judge.voices(held) {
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

// voice is what one program said, with how that program stands now.
type voice struct {
	Record
	standing standing
	// foreground reports whether it has its session's terminal.
	foreground bool
}

// voices is what each program held knows of said, the last to report first. How
// the work of one behind it ended went to the one that took its place, so with
// its program gone there is nothing of it.
func (j Judge) voices(held Record) []voice {
	last := voice{Record: held, standing: j.Processes.standingOf(held)}
	// With none behind it, nothing hangs on where it is.
	last.foreground = len(held.Behind) > 0 && j.Processes.foreground(held)
	voices := []voice{last}
	for _, behind := range held.Behind {
		v := voice{Record: behind, standing: j.Processes.standingOf(behind)}
		if v.standing == gone {
			continue
		}
		if v.foreground = j.Processes.foreground(behind); v.foreground {
			// As the daemon has it once it hears from this one again.
			v.Said = held.Said.Ending()
			v.Said.Resume(behind.Said)
		}
		voices = append(voices, v)
	}
	return voices
}

// MayRun reports whether the program that reports r may run still.
func (procs Processes) MayRun(r Record) bool { return procs.standingOf(r) != gone }

// standingOf is how the program that reports r stands. One of several stands
// while any of them has the terminal, or is stopped, as they are when suspended.
// Running on without it, they are a job in the background, as a helper is that
// outlives its script, and the one that reported may well have gone.
func (procs Processes) standingOf(r Record) standing {
	switch {
	case r.Crowd != 0:
		return procs.crowd(r.Crowd)
	case len(r.Others) == 0:
		_, of := procs.read(r.Program)
		return of
	}
	var there []proctable.Process
	unread := false
	for _, program := range r.Programs() {
		switch p, of := procs.read(program); {
		case of == running && p.Stopped:
			return running
		case of == running:
			there = append(there, p)
		case of == untold:
			unread = true
		}
	}
	switch has, err := procs.haveTerminal(there); {
	case has:
		return running
	case unread || err != nil:
		return untold
	}
	return gone
}

// crowd is how one of the programs of the process group group stands: untold
// while any has the terminal or is stopped.
func (procs Processes) crowd(group int) standing {
	listed, err := procs.List()
	if err != nil || slices.ContainsFunc(listed, func(p proctable.Process) bool {
		return p.Group == group && !p.Gone && !p.Shell() && p.Terminal && (p.Stopped || p.ForegroundGroup == group)
	}) {
		return untold
	}
	return gone
}

// foreground reports whether a program that may be the one that reports r has
// its session's terminal, as far as can be told.
func (procs Processes) foreground(r Record) bool {
	var there []proctable.Process
	for _, program := range r.Programs() {
		if p, of := procs.read(program); of == running {
			there = append(there, p)
		}
	}
	has, _ := procs.haveTerminal(there)
	return has
}

// haveTerminal reports whether any of programs, each running, has the terminal it
// is on, by proctable's rule, which takes a listing only where none is in the
// foreground group itself.
func (procs Processes) haveTerminal(programs []proctable.Process) (bool, error) {
	if slices.ContainsFunc(programs, func(p proctable.Process) bool { return p.Terminal && p.Group == p.ForegroundGroup }) {
		return true, nil
	}
	if len(programs) == 0 {
		return false, nil
	}
	listed, err := procs.List()
	if err != nil {
		return false, err
	}
	table := proctable.TableOf(listed)
	return slices.ContainsFunc(programs, func(p proctable.Process) bool { return table.HavingTerminal(p)[p.PID] }), nil
}

// read is program as it reads now, and how it stands: running while it hasn't
// exited, its pid isn't another's since, and it hasn't become a shell, as one
// that execs the user's shell on its way out does.
func (procs Processes) read(program backend.Process) (proctable.Process, standing) {
	if program.PID <= 0 {
		return proctable.Process{}, gone
	}
	p, err := procs.Read(program.PID)
	switch {
	case errors.Is(err, proctable.ErrGone):
		return p, gone
	case err != nil:
		return p, untold
	case p.Gone || !program.Same(backend.Process{PID: p.PID, Started: p.Started}) || p.Shell():
		return p, gone
	}
	return p, running
}
