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

// Relocate has each folder an entry records, the one its session was made in, its
// project's and the one it last worked in, recorded where now says it is, for one that
// has moved. Its caller is what follows the folders that move, alone: a guard holds to
// it.
func (idx *Index) Relocate(now func(dir string) (to string, moved bool)) {
	for i := range idx.sessions {
		e := &idx.sessions[i]
		for _, field := range []struct {
			op  string
			dir *string
		}{{"move-dir", &e.Dir}, {"move-project", &e.Project}, {"move-cwd", &e.Cwd}} {
			to, moved := now(*field.dir)
			if !moved || to == *field.dir {
				continue
			}
			idx.changes = append(idx.changes, change{op: field.op, session: e.Name, value: to, detail: "was " + *field.dir})
			*field.dir = to
		}
	}
}
