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
