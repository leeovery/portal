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

// ErrUnlooked is a session whose folder no look ahead of bootstrap.lock looked
// at: the look couldn't read what to look for, or the session's entry names
// another since. The next look may find it.
var ErrUnlooked = errors.New("its folder couldn't be checked")

// errFolderChanged is an entry whose folders aren't those a look found.
var errFolderChanged = errors.New("it has just changed")

// folders are the ones a session has of its own: where it last worked, and
// where Portal made it.
type folders struct{ cwd, dir string }

func foldersOf(e sessionindex.Entry) folders { return folders{cwd: e.Cwd, dir: e.Dir} }

// startPoint is where a session starts, as a look at its folders found.
type startPoint struct {
	dir string
	// away is why the session can't start yet, its folder out of reach rather
	// than gone.
	away error
	// gone is that a folder of its own, one it would sooner start in, has gone.
	gone bool
}

// wanted picks the entries whose folders are to be looked at.
type wanted func(sessionindex.Index) ([]sessionindex.Entry, error)

// LookFor looks at the folders of the saved session named name, ahead of a
// BringBack of it: call it before taking the bootstrap.lock BringBack runs
// under. A folder gone may only have been moved, so once what is saved has followed
// it, it looks again.
func (r *Restorer) LookFor(ctx context.Context, name string) {
	named := func(idx sessionindex.Index) ([]sessionindex.Entry, error) {
		if e, ok := idx.Lookup(name); ok {
			return []sessionindex.Entry{e}, nil
		}
		return nil, nil
	}
	if gone := r.look(ctx, named); gone {
		r.follow(ctx)
		r.look(ctx, named)
	}
}

// LookAhead looks at the folders of every session a Restore may make, as LookFor
// does for a BringBack, all of them within the one LookWait. What is saved follows the
// folders that have moved first, whether or not one of these has: the daemon the
// bootstrap starts looks for them as well, and an entry it changed after this look
// would be one no look had looked at.
func (r *Restorer) LookAhead(ctx context.Context) {
	if entries, _ := r.pick(r.restorable); len(entries) > 0 {
		r.follow(ctx)
	}
	r.look(ctx, r.restorable)
}

// restorable are the entries a Restore may make: those of an eager session, but for one
// a snooze put to sleep.
func (r *Restorer) restorable(idx sessionindex.Index) ([]sessionindex.Entry, error) {
	if idx.Len() == 0 || r.eager == nil {
		return nil, nil
	}
	eager, err := r.eager()
	if err != nil {
		return nil, err
	}
	var entries []sessionindex.Entry
	for _, e := range idx.Entries() {
		if !e.Snoozed() && eager(e.Name) {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

func (r *Restorer) pick(those wanted) ([]sessionindex.Entry, error) {
	idx, err := sessionindex.Read(r.dir)
	if err != nil {
		return nil, err
	}
	return those(idx)
}

// look finds where each of those entries starts, each asked about on its own, so one
// whose disk doesn't answer costs the others nothing but the wait, and reports whether a
// folder of any has gone. One that can't read what to look for looks at none, and
// startOf says why.
func (r *Restorer) look(ctx context.Context, those wanted) (gone bool) {
	r.starts = map[folders]startPoint{}
	entries, err := r.pick(those)
	r.lookErr = err
	asked := map[folders]bool{}
	for _, e := range entries {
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
			gone = gone || at.gone
		})
	}
	looks.Wait()
	return gone
}

// startIn is where a session with folders f starts: the last it worked in, else
// the one Portal made it in, else HOME, each only while it is a directory the
// session can start in, else the root. The saver records the directory a
// session's work runs in at each poll, so the last may be a worktree its program
// made, not only where the session was made. It starts nowhere while a folder of
// its own is out of reach: sent elsewhere, its command would run there.
func (r *Restorer) startIn(ctx context.Context, f folders) startPoint {
	gone := false
	for _, dir := range []string{f.cwd, f.dir} {
		switch err := r.lookAt(ctx, dir); {
		case err == nil:
			return startPoint{dir: dir, gone: gone}
		case !errors.Is(err, errFolderGone):
			return startPoint{away: err, gone: gone}
		}
		gone = gone || dir != ""
	}
	home, _ := os.UserHomeDir()
	if r.lookAt(ctx, home) == nil {
		return startPoint{dir: home, gone: gone}
	}
	return startPoint{dir: "/", gone: gone}
}

// errFolderGone is a folder no session can start in, that no wait brings back.
var errFolderGone = errors.New("the folder has gone")

// lookAt is why no session can start in dir, nil while one can: errFolderGone,
// or that its disk isn't connected, or that nothing answered while ctx lasted.
func (r *Restorer) lookAt(ctx context.Context, dir string) error {
	if !filepath.IsAbs(dir) {
		return errFolderGone
	}
	_, err := fileutil.Within(ctx, func() (struct{}, error) { return struct{}{}, r.readFolder(dir) })
	if ctx.Err() == nil || !errors.Is(err, ctx.Err()) {
		return err
	}
	if volume := project.VolumeSpelled(dir); volume != "" {
		return fmt.Errorf("its disk, %s, isn't answering", volume)
	}
	return fmt.Errorf("its folder, %s, isn't answering", dir)
}

// readFolder is lookAt's own reading of the disk, which a dead mount can hold
// without limit, away being project.VolumeAway but in tests. That is asked
// first: an ordinary folder can be left where a disk was mounted, as enterable
// as the disk's own.
func readFolder(dir string, away func(dir string) string) error {
	if volume := away(dir); volume != "" {
		return fmt.Errorf("its disk, %s, isn't connected", volume)
	}
	if !enterable(dir) {
		return errFolderGone
	}
	return nil
}

// enterable reports whether dir is a directory this process may search.
func enterable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && unix.Access(dir, unix.X_OK) == nil
}

// startOf is where e's session starts, as the look ahead of the lock found, and
// why it can't when it can't: nothing looks again under the lock. One no look
// looked at is ErrUnlooked.
func (r *Restorer) startOf(e sessionindex.Entry) (string, error) {
	at, looked := r.starts[foldersOf(e)]
	if !looked {
		return "", fmt.Errorf("%w: %w", ErrUnlooked, cmp.Or(r.lookErr, errFolderChanged))
	}
	return at.dir, at.away
}

// startable reports whether e's session has somewhere to start. One that hasn't
// is left asleep, warned of; one no look looked at leaves the restore
// unfinished besides.
func (r *run) startable(e sessionindex.Entry) bool {
	_, err := r.startOf(e)
	if err == nil {
		return true
	}
	if errors.Is(err, ErrUnlooked) {
		r.res.Unlooked = err
	}
	r.warn("session left asleep", e.Name, "error", err)
	return false
}
