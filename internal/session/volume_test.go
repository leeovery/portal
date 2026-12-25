package session_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/session"
)

func TestMountedUnder(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "leftover"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, root, path string
		want             bool
	}{
		{"a folder outside the volumes is on the one that's always there", root, "/code/api", true},
		{"nor does a name that only starts as theirs make it one of them", root, root + "-old/api", true},
		{"a volume not there", root, filepath.Join(root, "away", "api"), false},
		{"a volume whose folder outlasted it", root, filepath.Join(root, "leftover", "api"), false},
		{"a volume mounted, /dev being one", "/", "/dev/api", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := session.MountedUnder(tt.root, tt.path); got != tt.want {
				t.Errorf("mountedUnder(%q, %q) = %v, want %v", tt.root, tt.path, got, tt.want)
			}
		})
	}
}
