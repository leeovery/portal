//go:build integration

package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/xdg"
)

// themesPicked names the config.json of somebody who has picked their themes, as a portal's
// environment does. With none picked, the first list of a portal has the themes over it,
// which take the keys.
func themesPicked(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.json")
	picked := `{"theme_dark": "` + theme.StarterDarkSlug + `", "theme_light": "` + theme.StarterLightSlug + `"}`
	if err := os.WriteFile(file, []byte(picked), 0o600); err != nil {
		t.Fatal(err)
	}
	return xdg.ConfigFile.EnvVar + "=" + file
}

// A new user's first picker has the themes over its list, and only the first: Return takes
// the one highlighted, with Portal's own for the other mode, and the picker a detach comes
// back to asks for none.
func TestTheFirstPickerAsksForAThemeAgainstZmx(t *testing.T) {
	const asks, name = "Pick your theme", "api-x7Kd9a"
	w := newPortalWorld(t, buildPortalBinary(t))
	settings := filepath.Join(t.TempDir(), "config.json")
	w.env = append(w.env, xdg.ConfigFile.EnvVar+"="+settings)
	w.create(t, name)

	p := w.portal(t, "open")
	p.awaitAfter(t, 0, asks)
	time.Sleep(pickerRest)
	p.typeIn(t, "\r")
	p.awaitAfter(t, 0, "● light")
	want := config.ThemeKeys{Dark: theme.StarterDarkSlug, Light: theme.StarterLightSlug}
	if got, err := config.NewStore(settings).LoadThemeKeys(); err != nil || got != want {
		t.Fatalf("config.json has the themes %+v, %v; want %+v", got, err, want)
	}

	p.typeIn(t, "\x1b")
	time.Sleep(pickerRest)
	p.typeIn(t, "\r")
	w.awaitClients(t, name, 1)

	at := p.mark()
	p.typeIn(t, altD)
	w.awaitClients(t, name, 0)
	p.awaitAfter(t, at, name)
	time.Sleep(pickerRest)
	p.typeIn(t, "\r")
	w.awaitClients(t, name, 1)
	if shown := p.shownSince(at); strings.Contains(shown, asks) {
		t.Errorf("the picker the detach came back to asked again:\n%s", shown)
	}
}
