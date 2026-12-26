package cmd

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/leeovery/portal/internal/tui"
)

// pickerFolders reads the disk for the picker's new-session card.
type pickerFolders struct{}

func (pickerFolders) Look(path string) tui.FolderLook {
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return tui.FolderThere
	case err == nil, errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return tui.FolderGone
	}
	return tui.FolderUntold
}

// The most entries read of one folder, and how many are read at a time.
const (
	mostEntries  = 10_000
	entriesAtime = 512
)

func (pickerFolders) Folders(dir string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var folders []string
	for read := 0; read < mostEntries; {
		entries, err := f.ReadDir(entriesAtime)
		for _, e := range entries {
			if e.IsDir() {
				folders = append(folders, filepath.Join(dir, e.Name()))
			}
		}
		read += len(entries)
		if err != nil && !errors.Is(err, io.EOF) || len(entries) == 0 {
			break
		}
	}
	return folders
}
