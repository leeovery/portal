package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// saverSeen is a file whose time is when the saver last saw the sessions
// running. Once the saver has ended with them, nothing else says when they
// stopped.
const saverSeen Flag = "saver-seen"

// SaverSaw records that the saver, running, saw the sessions at at.
func SaverSaw(dir string, at time.Time) error {
	path := saverSeen.Path(dir)
	err := os.Chtimes(path, at, at)
	if errors.Is(err, fs.ErrNotExist) {
		if err = saverSeen.Set(dir); err == nil {
			err = os.Chtimes(path, at, at)
		}
	}
	if err != nil {
		return fmt.Errorf("record when the saver last saw the sessions: %w", err)
	}
	return nil
}

// SaverSawAt is when a saver last saw the sessions running, zero when nothing
// says.
func SaverSawAt(dir string) time.Time {
	info, err := os.Lstat(saverSeen.Path(dir))
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}
	}
	return info.ModTime()
}
