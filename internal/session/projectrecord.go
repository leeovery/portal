package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/sessionindex"
)

var logger = log.For("sessions")

// ProjectRecorder records, in sessions.json, the project of each saved session
// that has none: one an older Portal made, or one git gave no answer for as it
// was made. It asks git before it takes the commit lock, never under it.
type ProjectRecorder struct {
	// StateDir is the directory sessions.json is in.
	StateDir string
	// Project is the project of a directory, as a mint finds it: one that has
	// gone is resolver.ErrDirGone.
	Project func(dir string) (string, error)
}

// RecordAll records each saved session's, until ctx is done.
func (r ProjectRecorder) RecordAll(ctx context.Context) {
	r.record(ctx, func(sessionindex.Entry) bool { return true })
}

// Record records the project of the session named name, reading only the index
// when it has one.
func (r ProjectRecorder) Record(ctx context.Context, name string) {
	r.record(ctx, func(e sessionindex.Entry) bool { return e.Name == name })
}

func (r ProjectRecorder) record(ctx context.Context, asked func(sessionindex.Entry) bool) {
	idx, err := sessionindex.Read(r.StateDir)
	if err != nil {
		logger.Warn("record-project", "op", "record-project", "error", err, "via", "internal")
		return
	}
	for _, e := range idx.Entries() {
		if ctx.Err() != nil {
			return
		}
		if e.Project != "" || e.Dir == "" || !asked(e) {
			continue
		}
		// One that fails is tried again when the session is next opened, or the
		// daemon next starts. The index logs a write of its own that fails, and
		// one cut short as Portal ends says nothing of the session.
		if err := r.recordOne(e); err != nil && ctx.Err() == nil && !fileutil.IsWriteFailure(err) {
			logger.Warn("record-project", "op", "record-project", "session", e.Name, "error", err, "via", "internal")
		}
	}
}

// recordOne finds and records e's project: a folder gone from disk stands for
// itself, there being nothing left to ask, once the volume it is on is there to
// say so.
func (r ProjectRecorder) recordOne(e sessionindex.Entry) error {
	found, err := r.Project(e.Dir)
	if errors.Is(err, resolver.ErrDirGone) && project.VolumeThere(e.Dir) {
		found, err = e.Dir, nil
	}
	if err != nil {
		return fmt.Errorf("find the project of %s: %w", e.Dir, err)
	}
	_, err = sessionindex.Update(r.StateDir, "internal", func(idx *sessionindex.Index) error {
		idx.RecordProject(e.Name, e.Dir, found)
		return nil
	})
	return err
}
