package project

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// volumesDir is where macOS mounts a disk or a share it is given.
const volumesDir = "/Volumes"

// VolumeThere reports whether the volume dir is on is mounted, so that a dir
// not there has gone rather than is out of reach for now. It tells the two
// apart in /Volumes alone: one mounted by hand elsewhere leaves nothing to say
// it was a volume, so while it is away its folders read as gone.
func VolumeThere(dir string) bool { return mountedUnder(volumesDir, CanonicalDirKey(dir)) }

// mountedUnder reports whether the volume path is on is mounted, volumes being
// mounted in root, one to a folder; a path outside root is taken for one on a
// volume that always is. A volume's folder can outlast it, an ordinary one on
// root's own volume.
func mountedUnder(root, path string) bool {
	rest, under := strings.CutPrefix(path, strings.TrimSuffix(root, "/")+"/")
	if !under {
		return true
	}
	name, _, _ := strings.Cut(rest, "/")
	var home, volume unix.Stat_t
	if unix.Stat(root, &home) != nil || unix.Stat(filepath.Join(root, name), &volume) != nil {
		return false
	}
	return volume.Dev != home.Dev
}
