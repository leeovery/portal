package project

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// volumesDir is where macOS mounts a disk or a share it is given.
const volumesDir = "/Volumes"

// VolumeThere reports whether the volume dir is on is mounted, so that a dir
// not there has gone rather than is out of reach for now, as VolumeAway tells.
func VolumeThere(dir string) bool { return VolumeAway(dir) == "" }

// VolumeAway is the name of the volume dir is on while that isn't mounted, and
// empty while it is. It tells a folder out of reach from one that has gone in
// /Volumes alone: a volume mounted by hand elsewhere leaves nothing to say it
// was one, so while it is away its folders read as gone. It reads the disk, as
// CanonicalDirKey does.
func VolumeAway(dir string) string { return awayUnder(volumesDir, CanonicalDirKey(dir)) }

// VolumeSpelled is the name of the volume in /Volumes that dir's spelling puts
// it on, mounted or not, and empty when it puts it on none. It reads no disk.
func VolumeSpelled(dir string) string { return volumeUnder(volumesDir, SpelledDirKey(dir)) }

// awayUnder is the name of the volume path is on while that isn't mounted,
// volumes being mounted in root, each in a folder of its own or deeper; a path
// outside root is taken for one on a volume that always is. A volume's folder
// can outlast it, an ordinary one on root's own volume, so one is there only
// while path, or a folder it is in, is on another.
func awayUnder(root, path string) string {
	name := volumeUnder(root, path)
	var home unix.Stat_t
	if name == "" || unix.Stat(root, &home) != nil {
		return name
	}
	for dir := path; volumeUnder(root, dir) != ""; dir = filepath.Dir(dir) {
		var on unix.Stat_t
		if unix.Stat(dir, &on) == nil && on.Dev != home.Dev {
			return ""
		}
	}
	return name
}

// volumeUnder is the name of the folder of root that path is in, empty for a
// path outside root.
func volumeUnder(root, path string) string {
	rest, under := strings.CutPrefix(path, strings.TrimSuffix(root, "/")+"/")
	if !under {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}
