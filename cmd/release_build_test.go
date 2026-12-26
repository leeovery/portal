//go:build !integration

package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
)

// A release that isn't taken for one refuses to start on everybody's machine.
// So the line press builds releases with has to give this package's version,
// under no build tag.
func TestReleased_HoldsForTheBuildPressMakes(t *testing.T) {
	root, err := portalbintest.ProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(root, ".press.toml"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^build = '(.*)'$`).FindSubmatch(config)
	if line == nil {
		t.Fatal(".press.toml has no build line")
	}
	build := string(line[1])
	if want := "-X github.com/leeovery/portal/cmd.version={version}"; !strings.Contains(build, want) {
		t.Errorf("press builds with %q, want %q in it", build, want)
	}
	if strings.Contains(build, "-tags") {
		t.Errorf("press builds with %q, want no build tag", build)
	}

	unversioned := version
	t.Cleanup(func() { version = unversioned })
	version = "0.14.0"
	if !Released() {
		t.Errorf("Released() = false with %s injected, want true", version)
	}
}
