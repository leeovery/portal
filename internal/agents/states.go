package agents

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// Record is what a session's agent last said it was doing, as the daemon heard
// it. Only a Judge says what of it still holds.
type Record struct {
	// Created and PID are the session's creation, which tells it from another
	// made since under its name.
	Created time.Time `json:"created"`
	PID     int       `json:"pid"`
	// Program is the process that reports, zero when none can be told.
	Program backend.Process       `json:"program,omitzero"`
	Said    programstatus.Records `json:"records"`
	// Untraced is when the reports whose program is yet to be looked for began,
	// zero with none. None of them is known to be Program's.
	Untraced time.Time `json:"untraced,omitzero"`
}

// standing is what is known of the program that said one thing.
type standing uint8

const (
	// gone is one that has gone, or that nobody can name.
	gone standing = iota
	running
	// untold is one yet to be looked for, or whose process can't be read.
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
	dir string
	// Process reads one process, as proctable's Read does.
	Process func(pid int) (proctable.Process, error)
}

// In judges by the state directory dir and the processes running now.
func In(dir string) Judge { return Judge{dir: dir, Process: proctable.Read} }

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
// stands now. What is said counts while the program known to have reported it
// runs, since one that is killed says nothing more, and how work ended, done or
// in an error, until somebody looks at the session as well. A finish is idle
// from the look. Of what counts, one blocked anywhere asks, since it waits on
// the user whatever goes on around it; then the root record, the program's own,
// speaks for its parts; and with none, what presses the most.
func (s Sessions) Doing(name string, created time.Time, pid int) Doing {
	held, ok := s.records.Of(name, created, pid)
	if !ok {
		return Doing{}
	}
	program := standingOf(s.judge.Process, held.Program)
	return s.judged(name, held, func(said programstatus.Record) bool { return held.of(said, program) == running })
}

// Last is Doing with every report's program taken as running: what the agent
// was last known to be doing, all that can be said once it has gone or its
// session has ended.
func (s Sessions) Last(name string, created time.Time, pid int) Doing {
	held, ok := s.records.Of(name, created, pid)
	if !ok {
		return Doing{}
	}
	return s.judged(name, held, func(programstatus.Record) bool { return true })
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
// created and running pid: a record that says so, the root's or a part's,
// whatever else the session's agent is at. Nothing can tell of a session of no
// known creation, of one made again since under its name, or of work said by a
// program that is yet to be looked for or can't be read.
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
	program := standingOf(s.judge.Process, held.Program)
	work := NotAtWork
	for _, said := range held.Said {
		if said.State != programstatus.Working {
			continue
		}
		switch held.of(said, program) {
		case running:
			return AtWork
		case untold:
			work = WorkUntold
		}
	}
	return work
}

// Runs reports whether the program that reported still runs. One that can't be
// read can't be told from one that has gone.
func Runs(read func(pid int) (proctable.Process, error), program backend.Process) bool {
	return standingOf(read, program) == running
}

// standingOf is the standing of program, as read reads its process: running
// while it hasn't exited, its pid isn't another's since, and it hasn't become a
// shell, as one that execs the user's shell on its way out does.
func standingOf(read func(pid int) (proctable.Process, error), program backend.Process) standing {
	if program.PID <= 0 {
		return gone
	}
	p, err := read(program.PID)
	switch {
	case errors.Is(err, proctable.ErrGone):
		return gone
	case err != nil:
		return untold
	case p.Gone || !program.Same(backend.Process{PID: p.PID, Started: p.Started}) || p.Shell():
		return gone
	}
	return running
}
