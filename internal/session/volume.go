package session

import (
	"path/filepath"
	"strings"

	"github.com/leeovery/portal/internal/project"
	"golang.org/x/sys/unix"
)

// volumesDir is where macOS mounts every volume but the one it runs from.
const volumesDir = "/Volumes"

// volumeThere reports whether the volume dir is on is mounted, so a dir that
// isn't there has gone rather than is out of reach for now.
func volumeThere(dir string) bool { return mountedUnder(volumesDir, project.CanonicalDirKey(dir)) }

// mountedUnder reports whether the volume path is on is mounted, volumes being
// mounted in root, one to a folder; a path outside root is on one that always
// is. A volume's folder can outlast it, an ordinary one on root's own volume.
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
