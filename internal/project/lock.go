package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/leeovery/portal/internal/fileutil"
	"golang.org/x/sys/unix"
)

// errLockHeld is a projects.json another Portal kept locked for the whole of
// LockWait. Its text is the user's to read.
var errLockHeld = errors.New("another Portal is changing projects.json; try again")

// LockWait bounds a mutation's wait for the others': far above the few
// milliseconds each holds the lock, about 30 on a loaded machine, so a run of
// commands at once all land, and short enough that a stuck holder delays a mint
// rather than hangs it.
const LockWait = 5 * time.Second

var lockTimeout = LockWait

const lockPoll = 5 * time.Millisecond

// acquireLock takes the lock a mutation holds from its read to its write. It
// is on a file beside projects.json, never on projects.json itself, which each
// write replaces. Nothing else is locked under it, no path is read under it but
// the file's own, and it is taken under no other lock.
func (s *Store) acquireLock() (*os.File, error) {
	// The lock file can't be made in a directory that isn't there. One that
	// can't be made fails the open below, which says why.
	_ = os.MkdirAll(filepath.Dir(s.path), 0o755)
	f, err := fileutil.LockWithin(context.Background(), s.path+".lock", fileutil.LockSpec{
		Flag: os.O_RDWR | os.O_CREATE, How: unix.LOCK_EX, Wait: lockTimeout, Poll: lockPoll,
	})
	if errors.Is(err, fileutil.ErrLockTimedOut) {
		return nil, errLockHeld
	}
	if err != nil {
		return nil, fmt.Errorf("lock projects.json: %w", err)
	}
	return f, nil
}
