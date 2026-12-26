package restore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
)

// LookWait bounds one look at the folders sessions are to start in, however many
// sessions it looks for. A mount that has died holds a look at it without limit,
// which is why every look comes before bootstrap.lock is taken: under it, the
// one session there would hold up every Portal.
const LookWait = 2 * time.Second

// ErrFolderMoved is a session whose folders aren't those looked at ahead of
// bootstrap.lock, its entry having changed since.
var ErrFolderMoved = errors.New("the folder it works in has just changed")

// folders are the ones a session has of its own: where it last worked, and
// where Portal made it.
type folders struct{ cwd, dir string }

func foldersOf(e sessionindex.Entry) folders { return folders{cwd: e.Cwd, dir: e.Dir} }

// startPoint is where a session starts, as a look at its folders found.
type startPoint struct {
	dir string
	// standIn is dir as the kernel spells it, when it is where the session is
	// sent for want of the folder it last worked in, and empty when it isn't.
	standIn string
	// away is why the session can't start yet, its folder out of reach rather
	// than gone.
	away error
}

// LookFor looks at the folders of the saved session named name, ahead of a
// BringBack of it: call it before taking the bootstrap.lock BringBack runs
// under.
func (r *Restorer) LookFor(ctx context.Context, name string) {
	r.look(ctx, func(idx sessionindex.Index) []sessionindex.Entry {
		if e, ok := idx.Lookup(name); ok {
			return []sessionindex.Entry{e}
		}
		return nil
	})
}

// LookAhead looks at the folders of every session a Restore may make, as LookFor
// does for a BringBack, all of them within the one LookWait.
func (r *Restorer) LookAhead(ctx context.Context) {
	r.look(ctx, func(idx sessionindex.Index) []sessionindex.Entry {
		if idx.Len() == 0 || r.eager == nil {
			return nil
		}
		eager, err := r.eager()
		if err != nil {
			return nil
		}
		var wanted []sessionindex.Entry
		for _, e := range idx.Entries() {
			if !e.Snoozed() && eager(e.Name) {
				wanted = append(wanted, e)
			}
		}
		return wanted
	})
}

// look finds where each entry wanted picks starts, each asked about on its own,
// so one whose disk doesn't answer costs the others nothing but the wait. An
// index it can't read is the restore's to tell of.
func (r *Restorer) look(ctx context.Context, wanted func(sessionindex.Index) []sessionindex.Entry) {
	r.starts = map[folders]startPoint{}
	idx, err := sessionindex.Read(r.dir)
	if err != nil {
		return
	}
	asked := map[folders]bool{}
	for _, e := range wanted(idx) {
		asked[foldersOf(e)] = true
	}
	ctx, cancel := context.WithTimeout(ctx, r.lookWait)
	defer cancel()
	var found sync.Mutex
	var looks sync.WaitGroup
	for f := range asked {
		looks.Go(func() {
			at := r.startIn(ctx, f)
			found.Lock()
			defer found.Unlock()
			r.starts[f] = at
		})
	}
	looks.Wait()
}

// startIn is where a session with folders f starts: the last it worked in, else
// the one Portal made it in, else HOME, each only while it is a directory the
// session can start in, else the root. The saver records the directory a
// session's work runs in at each poll, so the last may be a worktree its program
// made, not only where the session was made. It starts nowhere while a folder of
// its own is out of reach: sent elsewhere, its command would run there.
func (r *Restorer) startIn(ctx context.Context, f folders) startPoint {
	own := cmp.Or(f.cwd, f.dir)
	sent := func(dir, seen string) startPoint {
		if own == "" || dir == own {
			return startPoint{dir: dir}
		}
		return startPoint{dir: dir, standIn: seen}
	}
	for _, dir := range []string{f.cwd, f.dir} {
		seen, err := r.lookAt(ctx, dir)
		switch {
		case err == nil:
			return sent(dir, seen)
		case !errors.Is(err, errFolderGone):
			return startPoint{away: err}
		}
	}
	home, _ := os.UserHomeDir()
	if seen, err := r.lookAt(ctx, home); err == nil {
		return sent(home, seen)
	}
	return sent("/", "/")
}

// errFolderGone is a folder no session can start in, that no wait brings back.
var errFolderGone = errors.New("the folder has gone")

// lookAt is dir as the kernel spells it, while a session can start in it, or why
// none can: errFolderGone, or that its disk isn't connected, or that nothing
// answered while ctx lasted.
func (r *Restorer) lookAt(ctx context.Context, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errFolderGone
	}
	seen, err := fileutil.Within(ctx, func() (string, error) { return r.readFolder(dir) })
	if ctx.Err() == nil || !errors.Is(err, ctx.Err()) {
		return seen, err
	}
	if volume := project.VolumeSpelled(dir); volume != "" {
		return "", fmt.Errorf("its disk, %s, isn't answering", volume)
	}
	return "", fmt.Errorf("its folder, %s, isn't answering", dir)
}

// readFolder is lookAt's own reading of the disk, which a dead mount can hold
// without limit.
func readFolder(dir string) (string, error) {
	if enterable(dir) {
		return project.CanonicalDirKey(dir), nil
	}
	if volume := project.VolumeAway(dir); volume != "" {
		return "", fmt.Errorf("its disk, %s, isn't connected", volume)
	}
	return "", errFolderGone
}

// enterable reports whether dir is a directory this process may search.
func enterable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && unix.Access(dir, unix.X_OK) == nil
}

// startOf is where e's session starts, as the look ahead of the lock found, and
// why it can't when it can't: a failure for good, since nothing looks again
// under the lock.
func (r *Restorer) startOf(e sessionindex.Entry) (startPoint, error) {
	at, looked := r.starts[foldersOf(e)]
	switch {
	case !looked:
		return startPoint{}, forGood(ErrFolderMoved)
	case at.away != nil:
		return startPoint{}, forGood(at.away)
	}
	return at, nil
}

// recordStandIn records where e's session is sent for want of its own folder,
// before it is made, so no poll of the saver's takes that for where it works.
func (r *run) recordStandIn(e sessionindex.Entry, at startPoint) {
	if e.StandIn == at.standIn {
		return
	}
	if _, err := sessionindex.Update(r.dir, via, func(idx *sessionindex.Index) error {
		idx.RecordStandIn(e, at.standIn)
		return nil
	}); err != nil {
		r.warn("record session folder failed", e.Name, "path", at.dir, "error", err)
	}
}
