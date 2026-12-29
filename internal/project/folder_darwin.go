package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func folderIDOf(info fs.FileInfo) folderID {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Birthtimespec.Sec <= 0 {
		return folderID{}
	}
	return folderID{id: st.Ino, born: time.Unix(st.Birthtimespec.Unix()).UTC()}
}

// errMoving is a folder no longer where the disk has just said it is.
var errMoving = errors.New("the folder is moving")

// whereNow is where the folder last seen at key, a CanonicalDirKey with nothing at it
// now, is on the volume it was on. One that is nowhere there, or in a Trash, is
// fs.ErrNotExist, and any other error says nothing of it. It asks macOS for the folder
// by its volume and its file id, as /.vol/<device>/<id>, and opens nothing, as
// spelledPath doesn't. The device is asked for each time, since a boot can give the
// volume another.
func whereNow(last folderID, key string) (string, error) {
	if !last.known() {
		return "", fs.ErrNotExist
	}
	device, err := deviceOf(key)
	if err != nil {
		return "", err
	}
	byID := fmt.Sprintf("/.vol/%d/%d", device, last.id)
	found, err := folderAt(byID)
	if errors.Is(err, errNoFolder) || err == nil && !found.is(last) {
		return "", fs.ErrNotExist
	}
	if err != nil {
		return "", err
	}
	path, err := spelledPath(byID)
	if err != nil {
		return "", err
	}
	if there, err := folderAt(path); err != nil || !there.is(last) {
		return "", errMoving
	}
	if trashed(path) {
		return "", fs.ErrNotExist
	}
	return path, nil
}

// deviceOf is the device of the volume path is on, told by the nearest folder above it
// that is there.
func deviceOf(path string) (int32, error) {
	for {
		path = filepath.Dir(path)
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) && path != "/" {
			continue
		}
		if err != nil {
			return 0, err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, errors.ErrUnsupported
		}
		return st.Dev, nil
	}
}

// trashed reports whether path is in a Trash: somebody's own, a disk's, or iCloud
// Drive's.
func trashed(path string) bool {
	return slices.ContainsFunc(strings.Split(path, "/"), func(name string) bool { return name == ".Trash" || name == ".Trashes" })
}

// pcCaseSensitive is _PC_CASE_SENSITIVE, which x/sys doesn't name.
const pcCaseSensitive = 11

// ignoresCase reports whether the volume dir is on finds a name typed in any case.
func ignoresCase(dir string) bool {
	sensitive, err := unix.Pathconf(dir, pcCaseSensitive)
	return err == nil && sensitive == 0
}
