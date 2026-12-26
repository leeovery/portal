package project

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/storelog"
)

// The op verb is both the slog message and a required "op" attr, so the
// `projects: <verb>` grep idiom and `grep op=set` filtering both work.
var logger = log.For("projects")

// ErrMalformed reports a projects.json that exists but does not decode: broken
// JSON, JSON of another shape, or a newer Portal's. It wraps the reason. Every
// read reports it, so no write replaces a file Portal couldn't read.
var ErrMalformed = errors.New("can't make sense of projects.json")

// ErrProjectNotFound reports that no project matches the given path: an unknown
// path is an addressing error rather than a no-op, and nothing is written.
var ErrProjectNotFound = errors.New("project not found")

// Store is projects.json. Its reads take no lock, since each write replaces
// the file whole; each mutation reads, changes and writes it under one, so none
// is lost to another process's.
type Store struct {
	path string
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

// Load reads the catalog, an empty one when the file is missing, and
// ErrMalformed when it does not decode.
func (s *Store) Load() (Catalog, error) {
	c, _, err := s.read()
	return c, err
}

func (s *Store) read() (Catalog, []retiredTags, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Catalog{}, nil, nil
	}
	if err != nil {
		return Catalog{}, nil, err
	}
	return decode(data)
}

// write atomically replaces the file with c.
func (s *Store) write(c Catalog) error {
	data, err := encode(c)
	if err != nil {
		return fmt.Errorf("failed to marshal projects: %w", err)
	}
	return fileutil.AtomicWrite(s.path, data, fileutil.ReportUnsynced(warnUnsynced))
}

// warnUnsynced logs a write that landed though the directory sync after its
// rename failed: the mutation stands, and logs as written.
func warnUnsynced(err error) {
	logger.Warn("unsynced", "op", "unsynced", "error", err, "error_class", fileutil.ClassifyWriteError(err))
}

// update runs fn on the catalog as read under the lock and, when fn says it
// changed it, writes that back. It returns the catalog as read and as left.
func (s *Store) update(fn func(*Catalog) (bool, error)) (before, after Catalog, err error) {
	lock, err := s.acquireLock()
	if err != nil {
		return Catalog{}, Catalog{}, err
	}
	defer func() { _ = lock.Close() }()

	before, retired, err := s.read()
	if err != nil {
		return Catalog{}, Catalog{}, fmt.Errorf("failed to load projects: %w", err)
	}
	after = before.clone()
	if changed, err := fn(&after); err != nil || !changed {
		return before, before, err
	}
	after.sort()
	if err := s.write(after); err != nil {
		return before, after, err
	}
	logRetiredTags(retired)
	return before, after, nil
}

// change is a mutation as its log record says it: its op, the path it is of,
// and the op's own attrs.
type change struct {
	op    string
	path  string
	attrs []any
}

// mutate is update, logging what it did. fn returns the change it made, none
// when it made none; one it refuses is its error alone, logged by nobody. asked
// is the mutation as its record names it when the file was never read, with no
// error_class: nothing reached the write phases that classifies.
func (s *Store) mutate(asked change, via string, fn func(*Catalog) (*change, error)) (before, after Catalog, err error) {
	var made *change
	reached := false
	before, after, err = s.update(func(c *Catalog) (bool, error) {
		reached = true
		var err error
		made, err = fn(c)
		return made != nil, err
	})
	switch {
	case !reached:
		asked.warn(via, "error", err)
	case made != nil && err != nil:
		made.warn(via, "error", err, "error_class", fileutil.ClassifyWriteError(err))
	case made != nil:
		logger.Info(made.op, made.record(via)...)
	}
	return before, after, err
}

func (c change) record(via string) []any {
	attrs := []any{"op", c.op}
	if c.path != "" {
		attrs = append(attrs, "path", c.path)
	}
	return append(append(attrs, c.attrs...), "via", via)
}

func (c change) warn(via string, failure ...any) {
	logger.Warn(c.op, append(c.record(via), failure...)...)
}

// logRetiredTags records, once the write that dropped them has landed, each
// project's tags beyond the one that became its group.
func logRetiredTags(retired []retiredTags) {
	for _, r := range retired {
		attrs := []any{"op", "migrate", "project", r.Project.Name, "path", r.Project.Path, "value", r.Project.Group}
		if len(r.Others) > 0 {
			attrs = append(attrs, "detail", "its other tags are groups it isn't in: "+strings.Join(r.Others, ", "))
		}
		logger.Info("migrate", append(attrs, "via", "migrate")...)
	}
}

// Upsert adds the project at path under name, or, for one stored already, bumps
// its LastUsed and leaves its name as it is. Load orders on that timestamp, so
// the bump must not be skipped. It returns the name the project goes by, which
// holds even when err is not nil: name itself when the store could not say.
// via records the mutation origin for the audit breadcrumb: cli, internal or
// migrate.
func (s *Store) Upsert(path, name, via string) (string, error) {
	goesBy := name
	_, _, err := s.mutate(change{op: "set", path: path}, via, func(c *Catalog) (*change, error) {
		op, i := "modify", c.projectAt(path)
		if i < 0 {
			op, i = "set", len(c.Projects)
			c.Projects = append(c.Projects, Project{Path: path})
		}
		p := &c.Projects[i]
		p.Name = cmp.Or(p.Name, name)
		p.LastUsed = time.Now().UTC()
		goesBy = p.Name
		return &change{op: op, path: path, attrs: []any{"project", p.Name, "value", p.Name}}, nil
	})
	if err != nil {
		goesBy = cmp.Or(s.storedName(path), name)
	}
	return goesBy, err
}

// storedName is the name of the project stored at path, empty when it has none
// or the file can't be read.
func (s *Store) storedName(path string) string {
	c, err := s.Load()
	if err != nil {
		return ""
	}
	if i := c.projectAt(path); i >= 0 {
		return c.Projects[i].Name
	}
	return ""
}

// StaleEntries returns the records whose directory has gone from disk, as gone
// tells it. It is read-only.
func (s *Store) StaleEntries() ([]Project, error) {
	c, err := s.Load()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(c.Projects, func(p Project) bool { return !gone(p.Path) }), nil
}

// gone reports whether the directory at path has gone. One that can't be read,
// for want of permission say, is no evidence that it has, nor is one missing
// with the whole of its volume, which comes back when that does.
func gone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist) && VolumeThere(path)
}

// CleanStale removes and returns the projects StaleEntries does. No group
// goes, nor any folder linked to one, there or not. A clean that removes
// nothing takes no lock, writes no file and emits no summary.
//
// The directories are looked for before the lock is taken, since a disk that
// has gone away can hold the look without limit, so a project used since is
// kept.
func (s *Store) CleanStale() ([]Project, error) {
	start := time.Now()
	stale, err := s.StaleEntries()
	if err != nil {
		return nil, fmt.Errorf("failed to load projects: %w", err)
	}
	if len(stale) == 0 {
		return nil, nil
	}
	removed, err := s.removeUnused(stale)
	if err != nil {
		storelog.EmitCleanStaleSummary(logger, len(stale), start, err)
		return nil, fmt.Errorf("failed to save after cleaning stale projects: %w", err)
	}
	if len(removed) > 0 {
		storelog.EmitCleanStaleSummary(logger, len(removed), start, nil)
	}
	return removed, nil
}

// removeUnused removes those of stale still stored and not used since they were
// read.
func (s *Store) removeUnused(stale []Project) ([]Project, error) {
	var removed []Project
	_, _, err := s.update(func(c *Catalog) (bool, error) {
		c.Projects = slices.DeleteFunc(c.Projects, func(p Project) bool {
			unused := slices.ContainsFunc(stale, func(was Project) bool {
				return was.Path == p.Path && was.LastUsed.Equal(p.LastUsed)
			})
			if unused {
				removed = append(removed, p)
				logger.Debug("clean-stale", "op", "clean-stale", "project", p.Name, "path", p.Path, "via", "internal")
			}
			return unused
		})
		return len(removed) > 0, nil
	})
	return removed, err
}

// Rename updates the display name of the project matched by path, leaving
// LastUsed untouched. One for an absent path is ErrProjectNotFound: no write, no
// breadcrumb.
func (s *Store) Rename(path, newName, via string) error {
	_, _, err := s.mutate(change{op: "modify", path: path}, via, func(c *Catalog) (*change, error) {
		i := c.projectAt(path)
		if i < 0 {
			return nil, ErrProjectNotFound
		}
		c.Projects[i].Name = newName
		return &change{op: "modify", path: path, attrs: []any{"project", newName, "value", newName}}, nil
	})
	return err
}

// Remove deletes the project with the given path. It rewrites the file even when
// the path is absent, so the breadcrumb is emitted either way.
func (s *Store) Remove(path, via string) error {
	_, _, err := s.mutate(change{op: "rm", path: path}, via, func(c *Catalog) (*change, error) {
		var name string
		if i := c.projectAt(path); i >= 0 {
			name = c.Projects[i].Name
			c.Projects = slices.Delete(c.Projects, i, i+1)
		}
		return &change{op: "rm", path: path, attrs: []any{"project", name}}, nil
	})
	return err
}
