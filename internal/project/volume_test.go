package project_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

func TestAwayUnder(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "leftover", "media", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, root, path, want string }{
		{"a folder outside the volumes is on the one that's always there", root, "/code/api", ""},
		{"nor does a name that only starts as theirs make it one of them", root, root + "-old/api", ""},
		{"a volume not there", root, filepath.Join(root, "away", "api"), "away"},
		{"a volume whose folder outlasted it", root, filepath.Join(root, "leftover", "api"), "leftover"},
		{"the folder that outlasted one", root, filepath.Join(root, "leftover"), "leftover"},
		{"one that outlasted a volume mounted deeper", root, filepath.Join(root, "leftover", "media", "api"), "leftover"},
		{"a volume mounted, /dev being one", "/", "/dev/api", ""},
		{"its own folder", "/", "/dev", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := project.AwayUnder(tt.root, tt.path); got != tt.want {
				t.Errorf("awayUnder(%q, %q) = %q, want %q", tt.root, tt.path, got, tt.want)
			}
		})
	}
}

// A share can be mounted in a folder of an ordinary one, as /Volumes/nas/media
// is. macOS mounts a volume so at /System/Volumes/Preboot.
func TestAwayUnder_AVolumeMountedDeeperIsThere(t *testing.T) {
	const deeper = "/System/Volumes/Preboot"
	if runtime.GOOS != "darwin" {
		t.Skip("macOS alone mounts a volume there")
	}
	for name, path := range map[string]string{
		"its own folder":                 deeper,
		"a folder on it":                 filepath.Join(deeper, "Cryptexes"),
		"a folder that has gone from it": filepath.Join(deeper, "portal-test-gone", "api"),
	} {
		if got := project.AwayUnder("/", path); got != "" {
			t.Errorf("%s, %s, is on %q, which is away; want it on a volume that is there", name, path, got)
		}
	}
}

func TestVolumeAway(t *testing.T) {
	const onDisk = "/Volumes/Portal Test Disk/code/api"
	link := filepath.Join(t.TempDir(), "code")
	if err := os.Symlink(filepath.Dir(onDisk), link); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, dir, want string }{
		{"a folder on a disk that isn't connected", onDisk, "Portal Test Disk"},
		{"a folder reached by a link to one", filepath.Join(link, "api"), "Portal Test Disk"},
		{"a folder that has gone from a disk that's there", filepath.Join(t.TempDir(), "gone"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := project.VolumeAway(tt.dir); got != tt.want || project.VolumeThere(tt.dir) != (tt.want == "") {
				t.Errorf("VolumeAway(%q) = %q, there = %v; want %q", tt.dir, got, project.VolumeThere(tt.dir), tt.want)
			}
		})
	}
}

func TestVolumeSpelled_ReadsNoDisk(t *testing.T) {
	project.WatchResolvesForTest(t, func(path string) { t.Errorf("resolved %s", path) })
	for dir, want := range map[string]string{
		"/Volumes/Backup/code/api": "Backup",
		"/Volumes/Backup":          "Backup",
		"/Volumes":                 "",
		"/srv/api":                 "",
	} {
		if got := project.VolumeSpelled(dir); got != want {
			t.Errorf("VolumeSpelled(%q) = %q, want %q", dir, got, want)
		}
	}
}
