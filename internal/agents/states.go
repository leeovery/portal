package agents

import (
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
// it. Only a Judge says whether it still holds. It keeps none of the agent's
// words.
type Record struct {
	// Created and PID are the session's creation, which tells it from another
	// made since under its name.
	Created time.Time `json:"created"`
	PID     int       `json:"pid"`
	Mark    Mark      `json:"state"`
	// Since is when Mark came to be so.
	Since time.Time `json:"since"`
	// Program is the process that said so, zero when none could be told.
	Program backend.Process `json:"program,omitzero"`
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

// Encode is records as the states file holds them, the same for the same
// records.
func Encode(records Records) ([]byte, error) {
	return json.Marshal(states{Version: schemaVersion, Sessions: records})
}

// Write replaces the states file in dir with data, which Encode gave. Only its
// owner reads it.
func Write(dir string, data []byte) error { return fileutil.AtomicWrite0600(Path(dir), data) }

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

// Doing is what a session's agent is doing, and since when, zero with no agent.
type Doing struct {
	Mark  Mark
	Since time.Time
}

// Judge says what each session's agent is doing in the state directory dir.
type Judge struct {
	dir string
	// read reads one process, as proctable's Read does.
	read func(pid int) (proctable.Process, error)
}

// In judges by the state directory dir and the processes running now.
func In(dir string) Judge { return Judge{dir: dir, read: proctable.Read} }

// Read reads the states file, to judge each session by. What can't be read
// shows no agent anywhere.
func (j Judge) Read() (Sessions, error) {
	records, err := Load(j.dir)
	return Sessions{judge: j, records: records}, err
}

// Sessions is the states file as it was read. The zero Sessions shows no agent
// anywhere.
type Sessions struct {
	judge   Judge
	records Records
}

// Doing judges the session name, created at created and running pid, as it
// stands now:
//   - An agent asking, working or idle counts only while the program that said
//     so runs, since one that is killed says nothing more.
//   - One that finished counts whether it runs or not, until somebody looks at
//     the session. From then it is idle, or gone.
func (s Sessions) Doing(name string, created time.Time, pid int) Doing {
	last := s.Last(name, created, pid)
	if last.Mark == Shell || last.Mark == Finished || Runs(s.judge.read, s.records[name].Program) {
		return last
	}
	return Doing{}
}

// Last is what the agent of the session name, created at created and running
// pid, was last known to be doing, whether or not the program that said so
// still runs: all that can be said of a session that has ended.
func (s Sessions) Last(name string, created time.Time, pid int) Doing {
	held, ok := s.records.Of(name, created, pid)
	if !ok || held.Mark == Shell {
		return Doing{}
	}
	if held.Mark == Finished {
		if at, err := state.LookedAt(s.judge.dir, name); err == nil && !at.Before(held.Since) {
			return Doing{Mark: Idle, Since: at}
		}
	}
	return Doing{Mark: held.Mark, Since: held.Since}
}

// Runs reports whether the program that reported still runs, as read reads its
// process: not exited, its pid not another's since, and not become a shell, as
// one that execs the user's shell on its way out does. One that can't be read
// can't be told from one that has gone.
func Runs(read func(pid int) (proctable.Process, error), program backend.Process) bool {
	if program.PID <= 0 {
		return false
	}
	p, err := read(program.PID)
	return err == nil && !p.Gone && program.Same(backend.Process{PID: p.PID, Started: p.Started}) && !p.Shell()
}
