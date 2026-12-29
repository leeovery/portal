package sessionindex

import "log/slog"

// RecordProject records the directory of the project the session named name
// belongs to: the repository dir, the entry's own Dir, is in. It is decided
// once, while git can still be asked, and kept, so an entry recording one
// already is left as it is, as is one no longer of a session made in dir. It
// reports whether it recorded it.
func (idx *Index) RecordProject(name, dir, project string) bool {
	e, ok := idx.Lookup(name)
	if !ok || project == "" || e.Project != "" || e.Dir != dir {
		return false
	}
	idx.setField(name, "record-project", project, slog.LevelInfo, func(e *Entry) *string { return &e.Project })
	return true
}

// Folders are those an entry records: the one its session was made in, its project's
// and the one it last worked in.
type Folders struct {
	Dir     string `json:"dir,omitempty"`
	Project string `json:"project,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
}

func (e Entry) Folders() Folders { return Folders{Dir: e.Dir, Project: e.Project, Cwd: e.Cwd} }

// Moved is f with each folder that is as was has it as now has it instead, so one moved
// already, or recorded anew since, stays as it is.
func (f Folders) Moved(was, now Folders) Folders {
	for _, field := range []struct {
		held     *string
		was, now string
	}{{&f.Dir, was.Dir, now.Dir}, {&f.Project, was.Project, now.Project}, {&f.Cwd, was.Cwd, now.Cwd}} {
		if *field.held == field.was {
			*field.held = field.now
		}
	}
	return f
}

// Relocate has each entry record the folders now has for it, given its session's name
// and those it records. Its caller is what follows the folders that move, alone: a guard
// holds to it.
func (idx *Index) Relocate(now func(name string, was Folders) Folders) {
	for i := range idx.sessions {
		e := &idx.sessions[i]
		to := now(e.Name, e.Folders())
		for _, field := range []struct {
			op   string
			held *string
			to   string
		}{{"move-dir", &e.Dir, to.Dir}, {"move-project", &e.Project, to.Project}, {"move-cwd", &e.Cwd, to.Cwd}} {
			if *field.held == field.to {
				continue
			}
			idx.changes = append(idx.changes, change{op: field.op, session: e.Name, value: field.to, detail: "was " + *field.held})
			*field.held = field.to
		}
	}
}
