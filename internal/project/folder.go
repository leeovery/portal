package project

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// folderID tells one folder from every other there is or has been on its volume: by
// its file id, which it keeps however it is renamed or moved there, and by when it was
// made, since an id is free to be given again once its folder has gone. The zero one
// is none.
type folderID struct {
	id   uint64
	born time.Time
}

func (f folderID) known() bool { return f.id != 0 && !f.born.IsZero() }

func (f folderID) is(other folderID) bool {
	return f.known() && f.id == other.id && f.born.Equal(other.born)
}

var errNoFolder = errors.New("not a folder")

// folderAt is the folder at path, the zero one where its volume says too little to
// tell it by. A path with nothing at it is fs.ErrNotExist.
func folderAt(path string) (folderID, error) {
	info, err := os.Stat(path)
	if err != nil {
		return folderID{}, err
	}
	if !info.IsDir() {
		return folderID{}, fmt.Errorf("%s: %w", path, errNoFolder)
	}
	return folderIDOf(info), nil
}
