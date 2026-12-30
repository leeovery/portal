//go:build integration

package cmd_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/xdg"
)

// offers has every picker of w's from here on offer the project at dir, by name, and
// agents to start in it.
func (w *bootWorld) offers(t *testing.T, name, dir string, agents ...config.Agent) {
	t.Helper()
	var listed []map[string]string
	for _, a := range agents {
		listed = append(listed, map[string]string{"name": a.Name, "run": a.Run})
	}
	data, err := json.Marshal(map[string]any{
		"agents": listed, "theme_dark": theme.StarterDarkSlug, "theme_light": theme.StarterLightSlug,
	})
	if err != nil {
		t.Fatal(err)
	}
	files := t.TempDir()
	settings, projects := filepath.Join(files, "config.json"), filepath.Join(files, "projects.json")
	if err := os.WriteFile(settings, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := project.NewStore(projects).Upsert(dir, name, "internal"); err != nil {
		t.Fatal(err)
	}
	w.env = append(w.env, xdg.ConfigFile.EnvVar+"="+settings, xdg.ProjectsFile.EnvVar+"="+projects)
}

// An agent picked on the new-session card runs in a session of the folder's, read by the
// user's own shell, asks its question of the terminal that opened it, and leaves a shell
// once it ends.
func TestAnAgentPickedOnTheCardRunsAndLeavesAShellAgainstZmx(t *testing.T) {
	w := newBootWorld(t)
	w.portal(t, "list")
	a := w.standIn(t, "")
	a.tell(t, "support")
	w.offers(t, "proj", a.work, config.Agent{Name: "mason", Run: "exit 3"}, config.Agent{Name: "scribe", Run: `true "$(printf %s here)" && ` + a.line})

	p := w.terminal(t, "open")
	p.awaitAfter(t, 0, "No sessions yet")
	at := p.mark()
	p.typeIn(t, "nproj")
	p.awaitAfter(t, at, "start an agent")
	// Control and Return, as a terminal that tells it apart sends it, then the second.
	p.typeIn(t, "\x1b[13;5u"+"\x1b[B"+"\r")

	p.awaitRaw(t, asksTerminal)
	p.typeIn(t, "\x1b[?62;22c")
	if _, dir := a.conversation(t); dir != a.work {
		t.Errorf("the agent works in %q, want %q", dir, a.work)
	}
	if got := a.hear(t); got != toldItsReportsAreRead {
		t.Errorf("the agent was told %s, want %s", got, toldItsReportsAreRead)
	}
	sessions := w.userSessions(t)
	if len(sessions) != 1 {
		t.Fatalf("the sessions are %q, want the agent's alone", sessions)
	}
	a.session = sessions[0]

	a.ask(t, "exit")
	p.echoes(t, 20, 22)
	w.assertRunning(t, a.session)
}
