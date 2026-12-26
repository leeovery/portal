package tui

// FolderReader reads the disk for the cards that offer folders, always off the update
// loop: a mount that has gone can hold either read for good.
type FolderReader interface {
	// Look is what is at path.
	Look(path string) FolderLook
	// Folders names the folders in dir, those among the first entries read of it.
	// A symlink isn't one of them, since where it leads is a read of its own.
	Folders(dir string) []string
}

// FolderLook is what is at a path.
type FolderLook string

const (
	FolderThere FolderLook = "there"
	// FolderGone is that nothing is there, or no folder.
	FolderGone FolderLook = "gone"
	// FolderUntold is that nothing can be told, for want of permission say.
	FolderUntold FolderLook = "untold"
)

// WithFolderReader reads the disk through r. Without it, the new-session card offers only
// the folders Portal knows of, and says of none that it has gone.
func WithFolderReader(r FolderReader) Option {
	return func(m *Model) { m.folders = r }
}
