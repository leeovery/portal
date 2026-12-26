package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// looked is a file for each session a terminal has opened, whose time is when
// one last looked at it.
const looked SessionFlag = "looked"

// Look records that somebody looked at the session just now: a terminal opened
// it, or left it. A preview of it is no look.
func Look(dir, name string) error { return looked.stamp(dir, name, time.Now()) }

// LookedAt is when somebody last looked at the session, zero when nobody has.
func LookedAt(dir, name string) (time.Time, error) {
	path, err := looked.Path(dir, name)
	if err != nil {
		return time.Time{}, err
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return time.Time{}, nil
	case err != nil:
		return time.Time{}, fmt.Errorf("read when session %q was looked at: %w", name, err)
	case !info.Mode().IsRegular():
		return time.Time{}, nil
	}
	return info.ModTime(), nil
}

// ForgetLooks removes the record of when each session kept refuses was looked
// at: one Look made after Forget removed what its session owned, as an attach
// whose session is killed under it does on its way out.
func ForgetLooks(dir string, kept func(name string) bool) error {
	names, err := looked.List(dir)
	for _, name := range names {
		if !kept(name) {
			_, failed := looked.Clear(dir, name)
			err = errors.Join(err, failed)
		}
	}
	return err
}
